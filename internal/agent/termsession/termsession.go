/*
 * This file is part of Runhold.
 *
 * Copyright (c) 2026 Roberto Leinardi
 *
 * Runhold is free software: you can redistribute it and/or modify
 * it under the terms of the GNU General Public License as published by
 * the Free Software Foundation, either version 3 of the License, or
 * (at your option) any later version.
 *
 * Runhold is distributed in the hope that it will be useful,
 * but WITHOUT ANY WARRANTY; without even the implied warranty of
 * MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
 * GNU General Public License for more details.
 *
 * You should have received a copy of the GNU General Public License
 * along with Runhold.  If not, see <http://www.gnu.org/licenses/>.
 */

// Package termsession manages active container terminal (exec) sessions on the agent side.
package termsession

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/leinardi/runhold/internal/dockerclient"
	"github.com/leinardi/runhold/internal/logger"
	"github.com/leinardi/runhold/internal/transport/wire"
)

const (
	// reasonStopped is the terminal.end reason for a session the controller asked to stop.
	reasonStopped = "stopped"
	// reasonEOF is the terminal.end reason for a session whose stream ended on its own.
	reasonEOF = "eof"
	// reasonShellNotFound ends a session whose every candidate is missing from the image.
	reasonShellNotFound = "shell_not_found"
	// reasonNotRunning ends a session into a container that is not running: no shell could start
	// there, so nothing about the image is claimed.
	reasonNotRunning = "not_running"
	// reasonError ends a session whose exec failed for a reason the agent could not classify.
	reasonError = "error"

	// outputChunkSize is the maximum size of a single terminal.output frame, well under
	// wire.MaxMessageBytes.
	outputChunkSize = 32 * 1024

	// execProbeDelay gives a freshly created exec process a brief moment to fail fast
	// (missing binary, exec permission denied) before it is treated as successfully started.
	// Docker does not validate the binary path at ContainerExecCreate time.
	execProbeDelay = 150 * time.Millisecond

	shellNotFoundExitLow = 126
	shellNotFoundExitHi  = 127

	// sessionMarkerEnv names the variable every session exec carries, set to the session ID. It is
	// how a teardown finds the session's processes from inside the container: the PID ExecInspect
	// reports is the host's, which means nothing in the container's own PID namespace.
	sessionMarkerEnv = "RUNHOLD_TERM_SESSION"

	// endOfTransmission is what a teardown writes first. A shell at its prompt reads it as the end
	// of its input and exits by itself, as it would for an operator typing Ctrl-D.
	endOfTransmission = 0x04
)

// timing holds the waits a session's end is made of. One set ships; tests shorten them.
type timing struct {
	// teardown bounds a session's end, from end-of-transmission to the last wait's inspect. With
	// finalInspect it is wire.TerminalEndBudget, which the controller's own wait for terminal.end
	// is derived from, so the end the agent reports is the one the audit records.
	teardown time.Duration
	// finalInspect bounds the one inspect made after the teardown ran out without an answer.
	finalInspect time.Duration
	// eotGrace is how long a shell is given to exit on end-of-transmission before it is signaled.
	eotGrace time.Duration
	// hangupGrace is how long it is given to exit on the hangup before the final answer.
	hangupGrace time.Duration
	// exitSettle is how long an exec whose stream ended on its own is given for the daemon to
	// record the exit: the stream closing and the exec reading as exited are not one event.
	exitSettle time.Duration
	// poll is how often a wait re-inspects the exec.
	poll time.Duration
	// negotiate bounds shell negotiation. It does not run on the connection's context — see run.
	negotiate time.Duration
}

var defaultTiming = timing{
	teardown:     wire.TerminalTeardownBudget,
	finalInspect: wire.TerminalFinalInspectBudget,
	eotGrace:     time.Second,
	hangupGrace:  time.Second,
	exitSettle:   time.Second,
	poll:         50 * time.Millisecond,
	negotiate:    30 * time.Second,
}

var (
	errShellNotFound = errors.New("shell not found")
	// errStartFailed marks a negotiation in which some exec failed for a reason that is not a
	// missing shell, so the end must not blame the image.
	errStartFailed = errors.New("exec failed to start")
	// errStopRequested ends a negotiation the controller asked to stop before any exec started.
	errStopRequested = errors.New("stop requested")
	// errNoShell means the image has no sh to run the hangup in — a distroless image, typically.
	errNoShell = errors.New("the image has no sh to signal the session's processes from")
	// errUnmarkableSession refuses a hangup for a session ID that is not a UUID.
	errUnmarkableSession = errors.New("session ID is not a UUID, so its marker is not unambiguous")
)

// sessionIDPattern is the shape the controller gives every session ID. The hangup matches the
// marker as a substring of an environment with its separators stripped, which is unambiguous only
// for IDs of one fixed length that cannot run into one another.
var sessionIDPattern = regexp.MustCompile(
	`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`,
)

// execRunner is the exec subset of dockerclient.Client used by Manager.
type execRunner interface {
	ContainerExecStart(
		ctx context.Context,
		containerID string,
		opts dockerclient.ExecOptions,
	) (io.ReadWriteCloser, string, error)
	ContainerExecResize(ctx context.Context, execID string, cols, rows uint) error
	ContainerExecInspect(ctx context.Context, execID string) (running bool, exitCode int, err error)
	ContainerExecRun(ctx context.Context, containerID string, cmd []string) (int, error)
}

// SendFn sends a wire message to the controller.
type SendFn = func(msgType wire.MessageType, payload any) error

type session struct {
	// stop is closed when the session is asked to end; stopOnce makes asking again harmless.
	stop     chan struct{}
	stopOnce sync.Once

	mu     sync.Mutex
	stream io.ReadWriteCloser
	execID string

	// sizeMu guards the requested size and serializes the calls that apply it. Sizing has two
	// writers — the browser's resize frames and the apply done once the exec is ready — and
	// without a lock spanning "read the size, send it to the engine" they can reach the daemon in
	// the opposite order to the one they were requested in, leaving the shell at a size nobody
	// asked for.
	sizeMu sync.Mutex
	// cols and rows are the most recently requested size: the one terminal.start carried, or the
	// last resize frame since. A resize that arrives before the exec exists is remembered here
	// rather than dropped — negotiation can take a couple of hundred milliseconds, which is long
	// enough for a browser to have sized its terminal — and applied when the session is ready.
	cols uint
	rows uint
}

func (sess *session) requestStop() {
	sess.stopOnce.Do(func() { close(sess.stop) })
}

func (sess *session) stopRequested() bool {
	select {
	case <-sess.stop:
		return true
	default:
		return false
	}
}

// processState is what a wait established about the exec process.
type processState struct {
	outcome  wire.ProcessOutcome
	exitCode *int
}

// Manager tracks active terminal exec sessions and routes input/resize/stop to them.
type Manager struct {
	runner execRunner
	timing timing

	mu       sync.Mutex
	sessions map[string]*session

	// running counts the sessions' goroutines, so a shutting-down agent can let their teardowns
	// finish before the process exits under them.
	running sync.WaitGroup
}

// New creates a Manager backed by the given Docker client.
func New(dockerCli execRunner) *Manager {
	return newWithTiming(dockerCli, defaultTiming)
}

func newWithTiming(dockerCli execRunner, waits timing) *Manager {
	return &Manager{
		runner:   dockerCli,
		timing:   waits,
		sessions: make(map[string]*session),
	}
}

// Start begins a container exec session for sessionID. It runs params.Cmd directly when set,
// otherwise probes params.Candidates in order (D4). A terminal.started frame is sent once a
// shell is running, terminal.output chunks as it produces data, and exactly one terminal.end frame
// when the session ends for any reason. Calling Stop(sessionID) or canceling ctx ends the session
// early, and ends its process with it.
func (mgr *Manager) Start(
	ctx context.Context,
	sessionID, containerID string,
	params wire.TerminalStartParams,
	sendFn SendFn,
) {
	sess := &session{
		stop: make(chan struct{}),
		cols: uint(params.Cols),
		rows: uint(params.Rows),
	}

	mgr.mu.Lock()
	mgr.sessions[sessionID] = sess
	mgr.mu.Unlock()

	mgr.running.Go(func() { mgr.run(ctx, sess, sessionID, containerID, params, sendFn) })
}

// Stop asks the session to end, and returns at once. It is a no-op when the session does not
// exist, and when it is already ending.
//
// The teardown itself is the session's own goroutine's, for two reasons. Only that goroutine knows
// how far the exec got: a stop can arrive before the exec exists, while it is being created, or
// once a shell runs, and each needs a different end. And this is called from the agent's inbound
// message dispatch, where a wait on Docker would hold up every other message from the controller.
func (mgr *Manager) Stop(sessionID string) {
	sess := mgr.getSession(sessionID)
	if sess == nil {
		return
	}

	sess.requestStop()
}

// StopAll asks every active session to end. Used on agent disconnect.
func (mgr *Manager) StopAll() {
	mgr.mu.Lock()
	sessions := make([]*session, 0, len(mgr.sessions))

	for _, sess := range mgr.sessions {
		sessions = append(sessions, sess)
	}

	mgr.mu.Unlock()

	for _, sess := range sessions {
		sess.requestStop()
	}
}

// Wait waits for every session's goroutine to finish, teardown included, or for ctx to end. An agent
// that is shutting down calls it after StopAll: a teardown cut off by the process exiting leaves the
// shell it was ending behind.
func (mgr *Manager) Wait(ctx context.Context) error {
	done := make(chan struct{})

	go func() {
		mgr.running.Wait()
		close(done)
	}()

	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return fmt.Errorf("wait for terminal sessions to end: %w", ctx.Err())
	}
}

// Input writes raw bytes to the session's exec stdin.
// It is a no-op when the session does not exist or has not started yet.
func (mgr *Manager) Input(sessionID string, data []byte) {
	sess := mgr.getSession(sessionID)
	if sess == nil {
		return
	}

	sess.mu.Lock()
	stream := sess.stream
	sess.mu.Unlock()

	if stream == nil {
		return
	}

	_, writeErr := stream.Write(data)
	if writeErr != nil {
		logger.L().Warn("termsession: write stdin",
			slog.String("session_id", sessionID),
			slog.String("err", writeErr.Error()),
		)
	}
}

// Resize changes the exec TTY size. It is a no-op when the session does not exist.
//
// A resize for a session whose exec is still being negotiated is remembered rather than dropped:
// the shell is chosen by probing candidates, which takes long enough for a browser to have resized
// its terminal, and a dropped frame left the shell at the size terminal.start happened to carry
// until the operator resized the window again.
func (mgr *Manager) Resize(ctx context.Context, sessionID string, cols, rows uint) {
	sess := mgr.getSession(sessionID)
	if sess == nil {
		return
	}

	sess.sizeMu.Lock()
	defer sess.sizeMu.Unlock()

	sess.cols, sess.rows = cols, rows

	sess.mu.Lock()
	execID := sess.execID
	sess.mu.Unlock()

	if execID == "" {
		// Remembered above; run applies the latest size as soon as the exec exists.
		return
	}

	resizeErr := mgr.runner.ContainerExecResize(ctx, execID, cols, rows)
	if resizeErr != nil {
		logger.L().Warn("termsession: resize",
			slog.String("session_id", sessionID),
			slog.String("err", resizeErr.Error()),
		)
	}
}

func (mgr *Manager) getSession(sessionID string) *session {
	mgr.mu.Lock()
	defer mgr.mu.Unlock()

	return mgr.sessions[sessionID]
}

func (mgr *Manager) run(
	ctx context.Context,
	sess *session,
	sessionID, containerID string,
	params wire.TerminalStartParams,
	sendFn SendFn,
) {
	defer func() {
		mgr.mu.Lock()
		delete(mgr.sessions, sessionID)
		mgr.mu.Unlock()
	}()

	// The connection going away is a request to end like any other: the process must not outlive
	// the controller's ability to reach it.
	stopWatching := context.AfterFunc(ctx, sess.requestStop)
	defer stopWatching()

	// Negotiation does not run on ctx. Canceling an exec create or attach part-way can leave a
	// process started on the daemon with no handle left to end it; a stop is seen between
	// candidates instead, and an exec that did start is then ended properly.
	negotiateCtx, cancelNegotiate := context.WithTimeout(
		context.WithoutCancel(ctx), mgr.timing.negotiate)
	stream, execID, shell, tried, startErr := mgr.negotiateShell(
		negotiateCtx, sess, sessionID, containerID, params)

	cancelNegotiate()

	if startErr != nil {
		sendTerminalEnd(notStartedEnd(sessionID, params, tried, startErr), sendFn)

		return
	}

	sess.mu.Lock()
	sess.stream = stream
	sess.execID = execID
	sess.mu.Unlock()

	// A stop that arrived during negotiation still finds a started process, and it gets the whole
	// teardown: closing the stream alone would leave the shell running with nothing attached.
	if !sess.stopRequested() {
		mgr.applySize(ctx, sess, sessionID)

		startedErr := sendFn(wire.TypeTerminalStarted, wire.TerminalStartedPayload{
			SessionID: sessionID,
			Shell:     shell,
			Tried:     shellProbes(params, tried, true),
		})
		if startedErr != nil {
			logger.L().Warn("termsession: send started",
				slog.String("session_id", sessionID),
				slog.String("err", startedErr.Error()),
			)
		}
	}

	sendTerminalEnd(mgr.attend(ctx, sess, sessionID, containerID, execID, stream, sendFn), sendFn)
}

// notStartedEnd is the end of a session whose negotiation started no process.
func notStartedEnd(
	sessionID string,
	params wire.TerminalStartParams,
	tried []string,
	startErr error,
) *wire.TerminalEndPayload {
	switch {
	case errors.Is(startErr, errStopRequested):
		return &wire.TerminalEndPayload{
			SessionID:      sessionID,
			Reason:         reasonStopped,
			ProcessOutcome: wire.ProcessNotStarted,
		}
	// No tried list for either: the candidates were not missing, so a probe trace would say they
	// were.
	case errors.Is(startErr, dockerclient.ErrContainerNotRunning):
		return &wire.TerminalEndPayload{
			SessionID:      sessionID,
			Reason:         reasonNotRunning,
			Code:           wire.ErrorCodeConflict,
			Message:        startErr.Error(),
			ProcessOutcome: wire.ProcessNotStarted,
		}
	case errors.Is(startErr, errStartFailed):
		return &wire.TerminalEndPayload{
			SessionID:      sessionID,
			Reason:         reasonError,
			Code:           wire.ErrorCodeInternal,
			Message:        startErr.Error(),
			ProcessOutcome: wire.ProcessNotStarted,
		}
	}

	return &wire.TerminalEndPayload{
		SessionID:      sessionID,
		Reason:         reasonShellNotFound,
		Code:           wire.ErrorCodeShellNotFound,
		Message:        fmt.Sprintf("tried %s: %s", strings.Join(tried, ", "), startErr.Error()),
		Tried:          shellProbes(params, tried, false),
		ProcessOutcome: wire.ProcessNotStarted,
	}
}

// attend pumps the session's output until the session ends — on its own, or because it was asked
// to — and returns the terminal.end describing it. The end is built after the final inspect, and
// after the pump has delivered everything the process wrote, so no output frame can follow it.
func (mgr *Manager) attend(
	ctx context.Context,
	sess *session,
	sessionID, containerID, execID string,
	stream io.ReadWriteCloser,
	sendFn SendFn,
) *wire.TerminalEndPayload {
	pumped := make(chan struct{})

	go func() {
		defer close(pumped)

		pump(sess, sessionID, stream, sendFn)
	}()

	end := &wire.TerminalEndPayload{SessionID: sessionID}

	var state processState

	select {
	case <-pumped:
		end.Reason = reasonEOF
		state = mgr.endProcess(ctx, sessionID, containerID, execID, stream, false)
	case <-sess.stop:
		end.Reason = reasonStopped
		state = mgr.endProcess(ctx, sessionID, containerID, execID, stream, true)
	}

	closeErr := stream.Close()
	if closeErr != nil {
		logger.L().Warn("termsession: close stream",
			slog.String("session_id", sessionID),
			slog.String("err", closeErr.Error()),
		)
	}

	<-pumped

	end.ProcessOutcome = state.outcome
	end.ExitCode = state.exitCode

	return end
}

// endProcess makes sure the session's process is gone and reports what it established: a stopped
// session's process is torn down; one whose stream ended on its own is given a moment to exit, and
// torn down only if it is still alive, since nothing can reach it once this session is gone.
//
// The budget starts here, when the end does, and not when the session began: a session open for
// longer than the budget would otherwise reach its end with the budget already spent, and report
// every process as unknown.
func (mgr *Manager) endProcess(
	ctx context.Context,
	sessionID, containerID, execID string,
	stream io.Writer,
	stopped bool,
) processState {
	// Detached: a disconnect that ended ctx is one of the reasons to tear down, so it must not also
	// cut the teardown short. The deadline is what bounds it.
	endCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), mgr.timing.teardown)
	defer cancel()

	var state processState
	if !stopped {
		state = mgr.awaitExit(endCtx, execID, mgr.timing.exitSettle)
	}

	if stopped || state.outcome == wire.ProcessRunning {
		state = mgr.teardown(endCtx, sessionID, containerID, execID, stream)
	}

	if state.outcome != wire.ProcessUnknown || endCtx.Err() == nil {
		return state
	}

	// The budget ran out before anything was established. The process may well be gone by now —
	// the hangup was sent — so one more look, on a fresh short context, is worth more than
	// reporting unknown for a process that has exited.
	finalCtx, cancelFinal := context.WithTimeout(
		context.WithoutCancel(ctx),
		mgr.timing.finalInspect,
	)
	defer cancelFinal()

	running, exitCode, inspectErr := mgr.runner.ContainerExecInspect(finalCtx, execID)

	switch {
	case inspectErr != nil:
		state = processState{outcome: wire.ProcessUnknown}
	case running:
		state = processState{outcome: wire.ProcessRunning}
	default:
		state = processState{outcome: wire.ProcessExited, exitCode: &exitCode}
	}

	logger.L().Info("termsession: teardown budget spent; final inspect",
		slog.String("session_id", sessionID),
		slog.String("process_outcome", string(state.outcome)),
	)

	return state
}

// teardown ends a session's process inside ctx's deadline, and reports what it established.
//
// End-of-transmission first: a shell at its prompt exits on it. One that does not — a program in
// the foreground, a shell set to ignore EOF — is sent SIGHUP, which is what a closing terminal
// sends. The signal cannot use the PID ExecInspect reports, which is the host's, so a second exec
// finds the session's processes from inside the container by the marker in their environment.
func (mgr *Manager) teardown(
	ctx context.Context,
	sessionID, containerID, execID string,
	stream io.Writer,
) processState {
	_, writeErr := stream.Write([]byte{endOfTransmission})
	if writeErr != nil {
		// Expected when the stream is already gone; the hangup does not need it.
		logger.L().Debug("termsession: write end-of-transmission",
			slog.String("session_id", sessionID),
			slog.String("err", writeErr.Error()),
		)
	}

	state := mgr.awaitExit(ctx, execID, mgr.timing.eotGrace)
	if state.outcome == wire.ProcessExited || ctx.Err() != nil {
		return state
	}

	// Still running, or an inspect that failed and so says nothing either way: signal it.
	hangupErr := mgr.hangup(ctx, containerID, sessionID)
	if hangupErr != nil {
		logger.L().Warn("termsession: the shell did not exit on end-of-transmission and could "+
			"not be signaled",
			slog.String("session_id", sessionID),
			slog.String("err", hangupErr.Error()),
		)
	}

	if ctx.Err() != nil {
		return processState{outcome: wire.ProcessUnknown}
	}

	return mgr.awaitExit(ctx, execID, mgr.timing.hangupGrace)
}

// awaitExit inspects the exec until it reads as exited, the grace runs out or ctx does, and
// reports the answer it ended on. A failed inspect ends the wait as unknown: it says nothing about
// the process, and asking again would spend the budget the rest of the teardown needs.
func (mgr *Manager) awaitExit(
	ctx context.Context,
	execID string,
	grace time.Duration,
) processState {
	deadline := time.Now().Add(grace)

	for {
		running, exitCode, inspectErr := mgr.runner.ContainerExecInspect(ctx, execID)

		switch {
		case inspectErr != nil:
			logger.L().Debug("termsession: exec inspect failed",
				slog.String("exec_id", execID),
				slog.String("err", inspectErr.Error()),
			)

			return processState{outcome: wire.ProcessUnknown}
		case !running:
			return processState{outcome: wire.ProcessExited, exitCode: &exitCode}
		}

		wait := min(mgr.timing.poll, time.Until(deadline))
		if wait <= 0 {
			return processState{outcome: wire.ProcessRunning}
		}

		select {
		case <-ctx.Done():
			return processState{outcome: wire.ProcessUnknown}
		case <-time.After(wait):
		}
	}
}

// hangup sends SIGHUP to every process in the container that carries the session's marker.
func (mgr *Manager) hangup(ctx context.Context, containerID, sessionID string) error {
	if !sessionIDPattern.MatchString(sessionID) {
		return errUnmarkableSession
	}

	exitCode, runErr := mgr.runner.ContainerExecRun(
		ctx, containerID, []string{"sh", "-c", hangupScript(sessionID)})

	switch {
	case runErr != nil && isShellNotFoundMessage(runErr):
		return errNoShell
	case runErr != nil:
		return fmt.Errorf("signal the session's processes: %w", runErr)
	case isShellNotFoundExit(exitCode):
		return errNoShell
	}

	return nil
}

// hangupScript signals every process whose environment carries this session's marker: the shell,
// and whatever it started, which inherited it. The script's own environment does not carry it —
// the marker is only in its arguments — so it never signals itself.
//
// The match is a substring of the environ file read through a command substitution, which drops
// the NUL bytes between entries. Every session ID is a UUID (hangup refuses anything else), so no
// other session's marker can contain this one. It exits 0 so that 126 and 127 mean only that the
// image has no sh.
func hangupScript(sessionID string) string {
	return `m='` + sessionMarkerEnv + `=` + sessionID + `'; ` +
		`for f in /proc/[0-9]*/environ; do ` +
		`case "$(cat "$f" 2>/dev/null)" in *"$m"*) p=${f#/proc/}; kill -HUP "${p%/environ}" 2>/dev/null;; esac; ` +
		`done; exit 0`
}

// negotiateShell runs params.Cmd directly when set, otherwise tries params.Candidates in order
// until one starts successfully. tried lists the candidates attempted, for the error message. A
// stop seen before an attempt ends the negotiation with errStopRequested.
func (mgr *Manager) negotiateShell(
	ctx context.Context,
	sess *session,
	sessionID, containerID string,
	params wire.TerminalStartParams,
) (stream io.ReadWriteCloser, execID, shell string, tried []string, err error) {
	if params.Cmd != "" {
		// A custom command is split into argv directly (no shell wrapping): the whole point
		// of the custom-command path is to recover a session in a shell-less/distroless
		// container after every candidate in params.Candidates fails, so it must not require
		// /bin/sh to exist. This means the command cannot use shell features (pipes,
		// redirects, quoting) — it is executed as a literal argv, split on whitespace.
		argv := strings.Fields(params.Cmd)
		if len(argv) == 0 {
			return nil, "", "", nil, errShellNotFound
		}

		if sess.stopRequested() {
			return nil, "", "", nil, errStopRequested
		}

		stream, execID, err = mgr.tryExec(
			ctx,
			sessionID,
			containerID,
			argv,
			params.Cols,
			params.Rows,
		)

		return stream, execID, params.Cmd, []string{params.Cmd}, classifyStartErr(err)
	}

	if len(params.Candidates) == 0 {
		return nil, "", "", nil, errShellNotFound
	}

	var errs []error

	for _, candidate := range params.Candidates {
		if sess.stopRequested() {
			return nil, "", "", tried, errStopRequested
		}

		tried = append(tried, candidate)

		stream, execID, err = mgr.tryExec(
			ctx,
			sessionID,
			containerID,
			[]string{candidate},
			params.Cols,
			params.Rows,
		)
		if errors.Is(err, dockerclient.ErrContainerNotRunning) {
			// Every candidate would meet the same refusal, and listing them as tried would read
			// as each one missing from the image.
			return nil, "", "", nil, err
		}

		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", candidate, classifyStartErr(err)))

			continue
		}

		return stream, execID, candidate, tried, nil
	}

	// One failure that is not a missing shell is enough to make the joined error an errStartFailed:
	// shell_not_found would then claim something about the image nobody observed.
	return nil, "", "", tried, errors.Join(errs...)
}

// classifyStartErr marks an exec failure that is neither a missing shell nor a container that is
// not running as errStartFailed, so the end reads as an error rather than as either of those.
func classifyStartErr(err error) error {
	if err == nil || errors.Is(err, errShellNotFound) ||
		errors.Is(err, dockerclient.ErrContainerNotRunning) || errors.Is(err, errStartFailed) {
		return err
	}

	return fmt.Errorf("%w: %w", errStartFailed, err)
}

// shellProbes turns the candidates negotiateShell attempted into the probe trace the browser
// shows. Every candidate is a failure except, when the negotiation succeeded, the last one — the
// winner. Candidates after the winner were never probed, and tried does not list them. A custom
// command is not a probe, so it has no trace.
func shellProbes(
	params wire.TerminalStartParams,
	tried []string,
	succeeded bool,
) []wire.TerminalShellProbe {
	if params.Cmd != "" || len(tried) == 0 {
		return nil
	}

	probes := make([]wire.TerminalShellProbe, len(tried))
	for idx, path := range tried {
		probes[idx] = wire.TerminalShellProbe{Path: path}
	}

	if succeeded {
		probes[len(probes)-1].Found = true
	}

	return probes
}

// tryExec starts a single exec attempt for argv and classifies fast failures (missing binary,
// permission denied) as errShellNotFound so the caller can move on to the next candidate.
func (mgr *Manager) tryExec(
	ctx context.Context,
	sessionID, containerID string,
	argv []string,
	cols, rows uint16,
) (io.ReadWriteCloser, string, error) {
	stream, execID, startErr := mgr.runner.ContainerExecStart(
		ctx,
		containerID,
		dockerclient.ExecOptions{
			Cmd:  argv,
			Cols: uint(cols),
			Rows: uint(rows),
			Env:  []string{sessionMarkerEnv + "=" + sessionID},
		},
	)
	if startErr != nil {
		if isShellNotFoundMessage(startErr) {
			return nil, "", errShellNotFound
		}

		return nil, "", fmt.Errorf("exec start %v: %w", argv, startErr)
	}

	time.Sleep(execProbeDelay)

	running, exitCode, inspectErr := mgr.runner.ContainerExecInspect(ctx, execID)
	if inspectErr == nil && !running && isShellNotFoundExit(exitCode) {
		closeErr := stream.Close()
		if closeErr != nil {
			logger.L().Warn("termsession: close probe stream", slog.String("err", closeErr.Error()))
		}

		return nil, "", errShellNotFound
	}

	return stream, execID, nil
}

// applySize sizes the session's TTY to whatever size was last requested, once the exec exists.
//
// Two reasons it is not enough to size the TTY at attach time, which ContainerExecStart already
// does. That sizing races Docker actually starting the process ("exec process is not started") and
// is best-effort, so a session that lost the race ran at Docker's default 80x24 until the operator
// resized their window. And the browser may have resized during negotiation, which is when the
// requested size stopped being the one terminal.start carried.
//
// Called after the exec ID is published, so a resize frame arriving from here on takes the ordinary
// path; sizeMu is what keeps the two from reaching the daemon out of order.
func (mgr *Manager) applySize(ctx context.Context, sess *session, sessionID string) {
	sess.sizeMu.Lock()
	defer sess.sizeMu.Unlock()

	if sess.cols == 0 || sess.rows == 0 {
		return
	}

	sess.mu.Lock()
	execID := sess.execID
	sess.mu.Unlock()

	resizeErr := mgr.runner.ContainerExecResize(ctx, execID, sess.cols, sess.rows)
	if resizeErr != nil {
		// Best-effort, exactly as at attach time: a shell that cannot be sized is still a usable
		// shell.
		logger.L().Debug("termsession: apply size",
			slog.String("session_id", sessionID),
			slog.String("err", resizeErr.Error()),
		)
	}
}

func isShellNotFoundExit(exitCode int) bool {
	return exitCode == shellNotFoundExitLow || exitCode == shellNotFoundExitHi
}

func isShellNotFoundMessage(err error) bool {
	msg := err.Error()

	return strings.Contains(msg, "executable file not found") ||
		strings.Contains(msg, "no such file or directory")
}

// pump forwards the process's output until its stream ends — on its own, or because attend closed
// it once the teardown finished.
func pump(
	sess *session,
	sessionID string,
	stream io.Reader,
	sendFn SendFn,
) {
	buf := make([]byte, outputChunkSize)

	for {
		numRead, err := stream.Read(buf)
		if numRead > 0 {
			chunk := make([]byte, numRead)
			copy(chunk, buf[:numRead])

			sendErr := sendFn(wire.TypeTerminalOutput, wire.TerminalOutputPayload{
				SessionID: sessionID,
				Data:      chunk,
			})
			if sendErr != nil {
				logger.L().Warn("termsession: send output",
					slog.String("session_id", sessionID),
					slog.String("err", sendErr.Error()),
				)
			}
		}

		if err == nil {
			continue
		}

		if !errors.Is(err, io.EOF) && !sess.stopRequested() {
			logger.L().Warn("termsession: read error",
				slog.String("session_id", sessionID),
				slog.String("err", err.Error()),
			)
		}

		return
	}
}

func sendTerminalEnd(endPayload *wire.TerminalEndPayload, sendFn SendFn) {
	sendErr := sendFn(wire.TypeTerminalEnd, *endPayload)
	if sendErr != nil {
		logger.L().Warn("termsession: send end frame",
			slog.String("session_id", endPayload.SessionID),
			slog.String("err", sendErr.Error()),
		)
	}
}
