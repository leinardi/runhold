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

	// outputChunkSize is the maximum size of a single terminal.output frame, well under
	// wire.MaxMessageBytes.
	outputChunkSize = 32 * 1024

	// execProbeDelay gives a freshly created exec process a brief moment to fail fast
	// (missing binary, exec permission denied) before it is treated as successfully started.
	// Docker does not validate the binary path at ContainerExecCreate time.
	execProbeDelay = 150 * time.Millisecond

	shellNotFoundExitLow = 126
	shellNotFoundExitHi  = 127
)

var errShellNotFound = errors.New("shell not found")

// execRunner is the exec subset of dockerclient.Client used by Manager.
type execRunner interface {
	ContainerExecStart(
		ctx context.Context,
		containerID string,
		opts dockerclient.ExecOptions,
	) (io.ReadWriteCloser, string, error)
	ContainerExecResize(ctx context.Context, execID string, cols, rows uint) error
	ContainerExecInspect(ctx context.Context, execID string) (running bool, exitCode int, err error)
}

// SendFn sends a wire message to the controller.
type SendFn = func(msgType wire.MessageType, payload any) error

type session struct {
	cancel context.CancelFunc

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

// Manager tracks active terminal exec sessions and routes input/resize/stop to them.
type Manager struct {
	runner execRunner

	mu       sync.Mutex
	sessions map[string]*session
}

// New creates a Manager backed by the given Docker client.
func New(dockerCli execRunner) *Manager {
	return &Manager{
		runner:   dockerCli,
		sessions: make(map[string]*session),
	}
}

// Start begins a container exec session for sessionID. It runs params.Cmd directly when set,
// otherwise probes params.Candidates in order (D4). A terminal.started frame is sent once a
// shell is running, terminal.output chunks as it produces data, and a terminal.end frame when
// the session ends for any reason. Calling Stop(sessionID) or canceling ctx terminates the
// session early.
func (mgr *Manager) Start(
	ctx context.Context,
	sessionID, containerID string,
	params wire.TerminalStartParams,
	sendFn SendFn,
) {
	sessCtx, cancel := context.WithCancel(ctx)
	sess := &session{cancel: cancel, cols: uint(params.Cols), rows: uint(params.Rows)}

	mgr.mu.Lock()
	mgr.sessions[sessionID] = sess
	mgr.mu.Unlock()

	go mgr.run(sessCtx, sess, sessionID, containerID, params, sendFn)
}

// Stop cancels the session and closes its exec stream, unblocking any pending read.
// It is a no-op when the session does not exist.
func (mgr *Manager) Stop(sessionID string) {
	sess := mgr.getSession(sessionID)
	if sess == nil {
		return
	}

	sess.cancel()

	sess.mu.Lock()
	stream := sess.stream
	sess.mu.Unlock()

	if stream != nil {
		closeErr := stream.Close()
		if closeErr != nil {
			logger.L().Warn("termsession: close stream",
				slog.String("session_id", sessionID),
				slog.String("err", closeErr.Error()),
			)
		}
	}
}

// StopAll stops every active session. Used on agent disconnect.
func (mgr *Manager) StopAll() {
	mgr.mu.Lock()
	sessionIDs := make([]string, 0, len(mgr.sessions))

	for sessionID := range mgr.sessions {
		sessionIDs = append(sessionIDs, sessionID)
	}

	mgr.mu.Unlock()

	for _, sessionID := range sessionIDs {
		mgr.Stop(sessionID)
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
	defer sess.cancel()

	stream, execID, shell, tried, startErr := mgr.negotiateShell(ctx, containerID, params)
	if startErr != nil {
		if ctx.Err() != nil {
			sendTerminalEnd(
				&wire.TerminalEndPayload{SessionID: sessionID, Reason: reasonStopped},
				sendFn,
			)

			return
		}

		sendTerminalEnd(&wire.TerminalEndPayload{
			SessionID: sessionID,
			Reason:    "shell_not_found",
			Code:      wire.ErrorCodeShellNotFound,
			Message:   fmt.Sprintf("tried %s: %s", strings.Join(tried, ", "), startErr.Error()),
			Tried:     shellProbes(params, tried, false),
		}, sendFn)

		return
	}

	if ctx.Err() != nil {
		closeErr := stream.Close()
		if closeErr != nil {
			logger.L().Warn("termsession: close stream after cancel",
				slog.String("session_id", sessionID),
				slog.String("err", closeErr.Error()),
			)
		}

		sendTerminalEnd(
			&wire.TerminalEndPayload{SessionID: sessionID, Reason: reasonStopped},
			sendFn,
		)

		return
	}

	sess.mu.Lock()
	sess.stream = stream
	sess.execID = execID
	sess.mu.Unlock()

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

	mgr.pump(ctx, sessionID, execID, stream, sendFn)
}

// negotiateShell runs params.Cmd directly when set, otherwise tries params.Candidates in order
// until one starts successfully. tried lists the candidates attempted, for the error message.
func (mgr *Manager) negotiateShell(
	ctx context.Context,
	containerID string,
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

		stream, execID, err = mgr.tryExec(ctx, containerID, argv, params.Cols, params.Rows)

		return stream, execID, params.Cmd, []string{params.Cmd}, err
	}

	if len(params.Candidates) == 0 {
		return nil, "", "", nil, errShellNotFound
	}

	var errs []error

	for _, candidate := range params.Candidates {
		tried = append(tried, candidate)

		stream, execID, err = mgr.tryExec(
			ctx,
			containerID,
			[]string{candidate},
			params.Cols,
			params.Rows,
		)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", candidate, err))

			continue
		}

		return stream, execID, candidate, tried, nil
	}

	return nil, "", "", tried, errors.Join(errs...)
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
	containerID string,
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

func (mgr *Manager) pump(
	ctx context.Context,
	sessionID, execID string,
	stream io.ReadWriteCloser,
	sendFn SendFn,
) {
	buf := make([]byte, outputChunkSize)

	var readErr error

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

		if err != nil {
			readErr = err

			break
		}
	}

	closeErr := stream.Close()
	if closeErr != nil {
		logger.L().Warn("termsession: close stream",
			slog.String("session_id", sessionID),
			slog.String("err", closeErr.Error()),
		)
	}

	reason := "eof"
	if ctx.Err() != nil {
		reason = reasonStopped
	}

	if !errors.Is(readErr, io.EOF) && ctx.Err() == nil {
		logger.L().Warn("termsession: read error",
			slog.String("session_id", sessionID),
			slog.String("err", readErr.Error()),
		)
	}

	// Use a background context: the session ctx may already be canceled (Stop path), but
	// exit-code inspection is a quick call against the still-live Docker daemon.
	//nolint:contextcheck // session ctx may already be canceled; this call must still run
	running, exitCode, inspectErr := mgr.runner.ContainerExecInspect(context.Background(), execID)

	var exitCodePtr *int
	if inspectErr == nil && !running {
		exitCodePtr = &exitCode
	}

	sendTerminalEnd(
		&wire.TerminalEndPayload{SessionID: sessionID, Reason: reason, ExitCode: exitCodePtr},
		sendFn,
	)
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
