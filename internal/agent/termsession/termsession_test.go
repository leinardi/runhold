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

package termsession_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/leinardi/runhold/internal/agent/termsession"
	"github.com/leinardi/runhold/internal/dockerclient"
	"github.com/leinardi/runhold/internal/testsync"
	"github.com/leinardi/runhold/internal/transport/wire"
)

const testWaitTimeout = 2 * time.Second

var (
	errFakeAshNotFound = errors.New(
		`OCI runtime exec failed: exec: "/bin/ash": executable file not found in $PATH`,
	)
	errFakeNoSuchFile = errors.New("no such file or directory")
	errDaemon         = errors.New("daemon: something unexpected")
)

// fakeStream is an in-memory io.ReadWriteCloser. Read is backed by an io.Pipe, so a push()
// larger than the reader's buffer is split across multiple Read calls exactly like a real
// hijacked exec connection (io.Pipe guarantees a Write only returns once fully consumed,
// possibly by several partial Reads). Close unblocks any pending Read with io.EOF, the same
// way closing a real hijacked connection unblocks a pending Read.
type fakeStream struct {
	pr *io.PipeReader
	pw *io.PipeWriter

	mu     sync.Mutex
	closed bool
	writes [][]byte

	// onWrite, when set, sees every write after it is recorded: the fake shell's reaction to it.
	onWrite func(p []byte)
}

func newFakeStream() *fakeStream {
	pr, pw := io.Pipe()

	return &fakeStream{pr: pr, pw: pw}
}

func (fs *fakeStream) Read(p []byte) (int, error) {
	return fs.pr.Read(p) //nolint:wrapcheck // test fake mirrors the production passthrough contract
}

func (fs *fakeStream) Write(p []byte) (int, error) {
	fs.mu.Lock()
	cp := make([]byte, len(p))
	copy(cp, p)
	fs.writes = append(fs.writes, cp)
	onWrite := fs.onWrite
	fs.mu.Unlock()

	if onWrite != nil {
		onWrite(cp)
	}

	return len(p), nil
}

func (fs *fakeStream) Close() error {
	fs.mu.Lock()
	defer fs.mu.Unlock()

	if !fs.closed {
		fs.closed = true

		// Closing only the writer delivers a clean io.EOF to any pending Read, matching a
		// natural process exit; closing the reader too would race and sometimes surface
		// "closed pipe" instead of io.EOF.
		_ = fs.pw.Close()
	}

	return nil
}

func (fs *fakeStream) wrote(data []byte) bool {
	fs.mu.Lock()
	defer fs.mu.Unlock()

	for _, write := range fs.writes {
		if bytes.Equal(write, data) {
			return true
		}
	}

	return false
}

// push writes data to the pipe, blocking until the manager's pump loop has fully consumed it
// (possibly across multiple Read calls) — the same backpressure a real connection would apply.
func (fs *fakeStream) push(data []byte) {
	_, _ = fs.pw.Write(data)
}

func (fs *fakeStream) writeCount() int {
	fs.mu.Lock()
	defer fs.mu.Unlock()

	return len(fs.writes)
}

type inspectResult struct {
	running  bool
	exitCode int
}

type resizeCall struct {
	execID     string
	cols, rows uint
}

// fakeRunner is a test double for the execRunner interface Manager depends on.
//
// Its shell behaves like a real one at a prompt by default: end-of-transmission makes it exit 0
// and closes its stream. ignoreEOT makes it the shell a teardown has to signal.
type fakeRunner struct {
	mu sync.Mutex

	startErr     map[string]error         // argv (space-joined) -> error to return from ContainerExecStart
	inspectAfter map[string]inspectResult // execID -> result once the candidate is probed
	startCalls   []string                 // argv (space-joined) tried, in order
	startArgvs   [][]string               // raw argv slices tried, in order — element count matters
	startEnvs    [][]string               // the Env of each start, in order
	resizeCalls  []resizeCall
	streams      map[string]*fakeStream // execID -> stream
	execSeq      int

	ignoreEOT bool
	// honorCtx makes an inspect fail on a spent context, as the real client's request does.
	honorCtx bool
	// beforeStart, when set, runs before ContainerExecStart answers: a gate a test holds the
	// negotiation at.
	beforeStart func(argv string)
	// inspectHook, when set, answers ContainerExecInspect for every call after the probe.
	inspectHook func(ctx context.Context, execID string) (bool, int, error)
	// runHook answers ContainerExecRun; nil means the hangup works and every exec exits 0.
	runHook func(ctx context.Context, cmd []string) (int, error)
	runs    [][]string

	// events orders what the manager asked of Docker against the frames it sent.
	events *eventLog
}

// eventLog is one ordered record shared by the runner and the frame recorder.
type eventLog struct {
	mu     sync.Mutex
	events []string
}

func (log *eventLog) add(event string) {
	if log == nil {
		return
	}

	log.mu.Lock()
	defer log.mu.Unlock()

	log.events = append(log.events, event)
}

func (log *eventLog) all() []string {
	log.mu.Lock()
	defer log.mu.Unlock()

	return append([]string(nil), log.events...)
}

func newFakeRunner() *fakeRunner {
	return &fakeRunner{
		startErr:     make(map[string]error),
		inspectAfter: make(map[string]inspectResult),
		streams:      make(map[string]*fakeStream),
	}
}

// ContainerExecStart keys start calls by the full space-joined argv, since a candidate probe
// runs a single-element argv (e.g. "/bin/bash") while a custom command runs as its own
// multi-element argv (e.g. "echo hello" -> ["echo", "hello"]) — both must be distinguishable
// in tests.
func (fr *fakeRunner) ContainerExecStart(
	_ context.Context,
	_ string,
	opts dockerclient.ExecOptions,
) (io.ReadWriteCloser, string, error) {
	key := strings.Join(opts.Cmd, " ")

	fr.mu.Lock()
	beforeStart := fr.beforeStart
	fr.mu.Unlock()

	if beforeStart != nil {
		beforeStart(key)
	}

	fr.mu.Lock()
	defer fr.mu.Unlock()

	fr.startCalls = append(fr.startCalls, key)

	argvCopy := make([]string, len(opts.Cmd))
	copy(argvCopy, opts.Cmd)
	fr.startArgvs = append(fr.startArgvs, argvCopy)
	fr.startEnvs = append(fr.startEnvs, append([]string(nil), opts.Env...))

	if err, ok := fr.startErr[key]; ok {
		return nil, "", err
	}

	fr.execSeq++
	execID := fmt.Sprintf("exec-%d-%s", fr.execSeq, key)
	stream := newFakeStream()
	stream.onWrite = func(data []byte) { fr.shellRead(execID, stream, data) }
	fr.streams[execID] = stream

	return stream, execID, nil
}

func (fr *fakeRunner) ContainerExecRun(ctx context.Context, _ string, cmd []string) (int, error) {
	fr.mu.Lock()
	fr.runs = append(fr.runs, append([]string(nil), cmd...))
	hook := fr.runHook
	fr.mu.Unlock()

	fr.events.add("hangup")

	if hook != nil {
		return hook(ctx, cmd)
	}

	fr.exitAll(0)

	return 0, nil
}

func (fr *fakeRunner) ContainerExecResize(_ context.Context, execID string, cols, rows uint) error {
	fr.mu.Lock()
	defer fr.mu.Unlock()

	fr.resizeCalls = append(fr.resizeCalls, resizeCall{execID: execID, cols: cols, rows: rows})

	return nil
}

func (fr *fakeRunner) ContainerExecInspect(
	ctx context.Context,
	execID string,
) (running bool, exitCode int, err error) {
	fr.events.add("inspect")

	fr.mu.Lock()
	hook := fr.inspectHook
	honorCtx := fr.honorCtx
	fr.mu.Unlock()

	if honorCtx && ctx.Err() != nil {
		return false, 0, fmt.Errorf("exec inspect: %w", ctx.Err())
	}

	if hook != nil {
		return hook(ctx, execID)
	}

	fr.mu.Lock()
	defer fr.mu.Unlock()

	res, ok := fr.inspectAfter[execID]
	if !ok {
		return true, 0, nil
	}

	return res.running, res.exitCode, nil
}

// shellRead is the fake shell reading its input: end-of-transmission ends it, unless it is the
// kind that ignores it.
func (fr *fakeRunner) shellRead(execID string, stream *fakeStream, data []byte) {
	if !bytes.Equal(data, []byte{0x04}) {
		return
	}

	fr.events.add("eot")

	fr.mu.Lock()
	ignore := fr.ignoreEOT
	fr.mu.Unlock()

	if ignore {
		return
	}

	fr.setExited(execID, 0)

	_ = stream.Close()
}

// exitAll marks every exec as finished with exitCode: a hangup that reached them all.
func (fr *fakeRunner) exitAll(exitCode int) {
	fr.mu.Lock()
	defer fr.mu.Unlock()

	for execID := range fr.streams {
		fr.inspectAfter[execID] = inspectResult{running: false, exitCode: exitCode}
	}
}

func (fr *fakeRunner) hangups() [][]string {
	fr.mu.Lock()
	defer fr.mu.Unlock()

	return append([][]string(nil), fr.runs...)
}

func (fr *fakeRunner) resizeCallCount() int {
	fr.mu.Lock()
	defer fr.mu.Unlock()

	return len(fr.resizeCalls)
}

func (fr *fakeRunner) lastResize() resizeCall {
	fr.mu.Lock()
	defer fr.mu.Unlock()

	return fr.resizeCalls[len(fr.resizeCalls)-1]
}

func (fr *fakeRunner) streamFor(execID string) *fakeStream {
	fr.mu.Lock()
	defer fr.mu.Unlock()

	return fr.streams[execID]
}

// setExited records execID as having finished with exitCode, so a subsequent
// ContainerExecInspect reports running=false.
func (fr *fakeRunner) setExited(execID string, exitCode int) {
	fr.mu.Lock()
	defer fr.mu.Unlock()

	fr.inspectAfter[execID] = inspectResult{running: false, exitCode: exitCode}
}

func (fr *fakeRunner) calls() []string {
	fr.mu.Lock()
	defer fr.mu.Unlock()

	out := make([]string, len(fr.startCalls))
	copy(out, fr.startCalls)

	return out
}

// lastArgv returns the raw argv slice of the most recent ContainerExecStart call — unlike
// calls(), this distinguishes a single-element argv (e.g. ["echo hello"], the original bug)
// from a correctly split multi-element argv (e.g. ["echo", "hello"]), since both join to the
// same space-separated string.
func (fr *fakeRunner) lastArgv() []string {
	fr.mu.Lock()
	defer fr.mu.Unlock()

	return fr.startArgvs[len(fr.startArgvs)-1]
}

// frameRecorder captures wire frames sent by Manager via SendFn.
type frameRecorder struct {
	mu      sync.Mutex
	started []wire.TerminalStartedPayload
	output  []wire.TerminalOutputPayload
	ends    []wire.TerminalEndPayload

	events *eventLog
}

func newFrameRecorder() *frameRecorder {
	return &frameRecorder{}
}

func (rec *frameRecorder) sendFn(msgType wire.MessageType, payload any) error {
	rec.mu.Lock()
	defer rec.mu.Unlock()

	//nolint:exhaustive // test recorder only cares about terminal.* frames
	switch msgType {
	case wire.TypeTerminalStarted:
		val, ok := payload.(wire.TerminalStartedPayload)
		if ok {
			rec.started = append(rec.started, val)
		}
	case wire.TypeTerminalOutput:
		val, ok := payload.(wire.TerminalOutputPayload)
		if ok {
			rec.output = append(rec.output, val)
		}
	case wire.TypeTerminalEnd:
		val, ok := payload.(wire.TerminalEndPayload)
		if ok {
			rec.ends = append(rec.ends, val)
			rec.events.add("end")
		}
	}

	return nil
}

func (rec *frameRecorder) lastEnd() (wire.TerminalEndPayload, bool) {
	rec.mu.Lock()
	defer rec.mu.Unlock()

	if len(rec.ends) == 0 {
		return wire.TerminalEndPayload{}, false
	}

	return rec.ends[len(rec.ends)-1], true
}

func (rec *frameRecorder) startedCount() int {
	rec.mu.Lock()
	defer rec.mu.Unlock()

	return len(rec.started)
}

func (rec *frameRecorder) outputCount() int {
	rec.mu.Lock()
	defer rec.mu.Unlock()

	return len(rec.output)
}

func TestManager_ProbesCandidatesInOrder_PicksFirstWorking(t *testing.T) {
	t.Parallel()

	runner := newFakeRunner()
	runner.startErr["/bin/ash"] = errFakeAshNotFound

	mgr := termsession.New(runner)
	rec := newFrameRecorder()

	mgr.Start(context.Background(), "sess-1", "container-1", wire.TerminalStartParams{
		Candidates: []string{"/bin/ash", "/bin/bash"},
		Cols:       80,
		Rows:       24,
	}, rec.sendFn)

	testsync.WaitFor(
		t,
		testWaitTimeout,
		"the session to start",
		func() bool { return rec.startedCount() > 0 },
	)

	if got := runner.calls(); len(got) != 2 || got[0] != "/bin/ash" || got[1] != "/bin/bash" {
		t.Fatalf("start calls: got %v, want [/bin/ash /bin/bash]", got)
	}

	rec.mu.Lock()
	shell := rec.started[0].Shell
	rec.mu.Unlock()

	if shell != "/bin/bash" {
		t.Errorf("shell: got %q, want %q", shell, "/bin/bash")
	}

	mgr.Stop("sess-1")
}

func TestManager_ExitCodeClassification_TriesNextCandidate(t *testing.T) {
	t.Parallel()

	runner := newFakeRunner()
	mgr := termsession.New(runner)
	rec := newFrameRecorder()

	mgr.Start(context.Background(), "sess-2", "container-2", wire.TerminalStartParams{
		Candidates: []string{"/bin/sh", "/bin/bash"},
		Cols:       80,
		Rows:       24,
	}, rec.sendFn)

	// Give the first candidate time to be created, then mark it as having exited 127
	// (command not found) before Manager's probe-delay inspect fires.
	testsync.WaitFor(
		t,
		testWaitTimeout,
		"the runner to be called",
		func() bool { return len(runner.calls()) >= 1 },
	)
	runner.setExited("exec-1-/bin/sh", 127)

	testsync.WaitFor(
		t,
		testWaitTimeout,
		"the session to start",
		func() bool { return rec.startedCount() > 0 },
	)

	rec.mu.Lock()
	shell := rec.started[0].Shell
	rec.mu.Unlock()

	if shell != "/bin/bash" {
		t.Errorf("shell: got %q, want %q", shell, "/bin/bash")
	}

	mgr.Stop("sess-2")
}

func TestManager_AllCandidatesFail_SendsShellNotFound(t *testing.T) {
	t.Parallel()

	runner := newFakeRunner()
	runner.startErr["/bin/ash"] = errFakeNoSuchFile
	runner.startErr["/bin/sh"] = errFakeNoSuchFile

	mgr := termsession.New(runner)
	rec := newFrameRecorder()

	mgr.Start(context.Background(), "sess-3", "container-3", wire.TerminalStartParams{
		Candidates: []string{"/bin/ash", "/bin/sh"},
		Cols:       80,
		Rows:       24,
	}, rec.sendFn)

	testsync.WaitFor(t, testWaitTimeout, "the session to end", func() bool {
		end, ok := rec.lastEnd()

		return ok && end.Reason != ""
	})

	end, _ := rec.lastEnd()

	if end.Reason != "shell_not_found" {
		t.Errorf("reason: got %q, want %q", end.Reason, "shell_not_found")
	}

	if end.Code != wire.ErrorCodeShellNotFound {
		t.Errorf("code: got %q, want %q", end.Code, wire.ErrorCodeShellNotFound)
	}

	if end.ProcessOutcome != wire.ProcessNotStarted {
		t.Errorf("process outcome: got %q, want %q", end.ProcessOutcome, wire.ProcessNotStarted)
	}

	if rec.startedCount() != 0 {
		t.Error("terminal.started must not be sent when all candidates fail")
	}
}

// An exec into a stopped container, and one that failed for a reason the agent cannot classify,
// say nothing about the image: neither ends as shell_not_found, and neither carries a probe trace
// claiming the candidates were missing. A stopped container also ends the negotiation at once,
// since every candidate would meet the same refusal.
func TestManager_StartFailuresThatAreNotAMissingShell(t *testing.T) {
	t.Parallel()

	errNotRunning := fmt.Errorf("%w: exec create %q: container is not running",
		dockerclient.ErrContainerNotRunning, "container-4")

	cases := []struct {
		name      string
		startErr  map[string]error
		reason    string
		code      wire.ErrorCode
		wantCalls int
	}{
		{
			name:      "a stopped container",
			startErr:  map[string]error{"/bin/ash": errNotRunning, "/bin/sh": errNotRunning},
			reason:    "not_running",
			code:      wire.ErrorCodeConflict,
			wantCalls: 1,
		},
		{
			name:      "an unclassified error beside a missing shell",
			startErr:  map[string]error{"/bin/ash": errFakeNoSuchFile, "/bin/sh": errDaemon},
			reason:    "error",
			code:      wire.ErrorCodeInternal,
			wantCalls: 2,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			runner := newFakeRunner()
			maps.Copy(runner.startErr, tc.startErr)

			mgr := termsession.New(runner)
			rec := newFrameRecorder()

			mgr.Start(context.Background(), "sess-4", "container-4", wire.TerminalStartParams{
				Candidates: []string{"/bin/ash", "/bin/sh"},
				Cols:       80,
				Rows:       24,
			}, rec.sendFn)

			testsync.WaitFor(t, testWaitTimeout, "the session to end", func() bool {
				end, ok := rec.lastEnd()

				return ok && end.Reason != ""
			})

			end, _ := rec.lastEnd()

			if end.Reason != tc.reason || end.Code != tc.code {
				t.Errorf("end = %s/%s, want %s/%s", end.Reason, end.Code, tc.reason, tc.code)
			}

			if len(end.Tried) != 0 {
				t.Errorf("tried = %+v, want no probe trace", end.Tried)
			}

			if end.ProcessOutcome != wire.ProcessNotStarted {
				t.Errorf(
					"process outcome: got %q, want %q",
					end.ProcessOutcome,
					wire.ProcessNotStarted,
				)
			}

			if calls := len(runner.calls()); calls != tc.wantCalls {
				t.Errorf("exec attempts = %d (%v), want %d", calls, runner.calls(), tc.wantCalls)
			}
		})
	}
}

// TestManager_ShellProbeTrace pins the exact probe trace the agent reports: every failed
// candidate in probe order, the winner last and found, nothing after it, and no trace at all
// for a custom command.
func TestManager_ShellProbeTrace(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name       string
		params     wire.TerminalStartParams
		failing    []string
		wantTried  []wire.TerminalShellProbe
		wantsStart bool
	}{
		{
			name:       "first candidate hit",
			params:     wire.TerminalStartParams{Candidates: []string{"/bin/bash", "/bin/sh"}},
			wantTried:  []wire.TerminalShellProbe{{Path: "/bin/bash", Found: true}},
			wantsStart: true,
		},
		{
			name:    "fallback",
			params:  wire.TerminalStartParams{Candidates: []string{"/bin/bash", "/bin/sh"}},
			failing: []string{"/bin/bash"},
			wantTried: []wire.TerminalShellProbe{
				{Path: "/bin/bash", Found: false},
				{Path: "/bin/sh", Found: true},
			},
			wantsStart: true,
		},
		{
			name:    "exhaustion",
			params:  wire.TerminalStartParams{Candidates: []string{"/bin/bash", "/bin/sh"}},
			failing: []string{"/bin/bash", "/bin/sh"},
			wantTried: []wire.TerminalShellProbe{
				{Path: "/bin/bash", Found: false},
				{Path: "/bin/sh", Found: false},
			},
		},
		{
			name:       "custom command",
			params:     wire.TerminalStartParams{Cmd: "/bin/sh", Candidates: []string{"/bin/bash"}},
			wantTried:  nil,
			wantsStart: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			runner := newFakeRunner()
			for _, path := range tc.failing {
				runner.startErr[path] = errFakeNoSuchFile
			}

			mgr := termsession.New(runner)
			rec := newFrameRecorder()
			mgr.Start(context.Background(), "sess-trace", "container-trace", tc.params, rec.sendFn)

			var got []wire.TerminalShellProbe

			if tc.wantsStart {
				testsync.WaitFor(t, testWaitTimeout, "the session to start", func() bool {
					return rec.startedCount() > 0
				})

				rec.mu.Lock()
				got = rec.started[0].Tried
				rec.mu.Unlock()

				mgr.Stop("sess-trace")
			} else {
				testsync.WaitFor(t, testWaitTimeout, "the session to end", func() bool {
					end, ok := rec.lastEnd()

					return ok && end.Reason != ""
				})

				end, _ := rec.lastEnd()
				got = end.Tried
			}

			if !reflect.DeepEqual(got, tc.wantTried) {
				t.Errorf("tried: got %#v, want %#v", got, tc.wantTried)
			}
		})
	}
}

// TestManager_CustomCommand_NoFallback covers a custom command whose binary doesn't exist.
// Custom commands run as a direct argv with no shell (see
// TestManager_CustomCommand_WithArgs_Succeeds), so the failure surfaces as a fast exit (127),
// the same exit-code classification path as
// TestManager_ExitCodeClassification_TriesNextCandidate, not a ContainerExecStart-time error —
// matching the real live-Docker behavior confirmed for candidate probing.
func TestManager_CustomCommand_NoFallback(t *testing.T) {
	t.Parallel()

	runner := newFakeRunner()
	mgr := termsession.New(runner)
	rec := newFrameRecorder()

	const wantKey = "doesnotexist-cmd"

	mgr.Start(context.Background(), "sess-4", "container-4", wire.TerminalStartParams{
		Cmd:        "doesnotexist-cmd",
		Candidates: []string{"/bin/bash", "/bin/sh"}, // must be ignored when Cmd is set
		Cols:       80,
		Rows:       24,
	}, rec.sendFn)

	testsync.WaitFor(
		t,
		testWaitTimeout,
		"the runner to be called",
		func() bool { return len(runner.calls()) >= 1 },
	)
	runner.setExited("exec-1-"+wantKey, 127)

	testsync.WaitFor(t, testWaitTimeout, "the session to end", func() bool {
		end, ok := rec.lastEnd()

		return ok && end.Reason != ""
	})

	if got := runner.calls(); len(got) != 1 || got[0] != wantKey {
		t.Fatalf("start calls: got %v, want a single custom-command attempt", got)
	}

	end, _ := rec.lastEnd()
	if end.Reason != "shell_not_found" {
		t.Errorf("reason: got %q, want %q", end.Reason, "shell_not_found")
	}

	if end.Tried != nil {
		t.Errorf("tried: got %#v, want nil for a custom command", end.Tried)
	}
}

// TestManager_CustomCommand_WithArgs_Succeeds guards against regressing the bug where a custom
// command with arguments (e.g. "echo hello") was passed to Docker as a single literal argv
// element (["echo hello"]), which Docker looks up as one executable named "echo hello" instead
// of running "echo" with the argument "hello". The fix splits the command into its own argv
// (["echo", "hello"]) and runs it directly with no shell — required for the custom-command
// path to work in shell-less/distroless containers, its primary use case.
func TestManager_CustomCommand_WithArgs_Succeeds(t *testing.T) {
	t.Parallel()

	runner := newFakeRunner()
	mgr := termsession.New(runner)
	rec := newFrameRecorder()

	const wantKey = "echo hello"

	mgr.Start(context.Background(), "sess-cmd", "container-cmd", wire.TerminalStartParams{
		Cmd:  "echo hello",
		Cols: 80,
		Rows: 24,
	}, rec.sendFn)

	testsync.WaitFor(
		t,
		testWaitTimeout,
		"the session to start",
		func() bool { return rec.startedCount() > 0 },
	)

	if got := runner.calls(); len(got) != 1 || got[0] != wantKey {
		t.Fatalf("start calls: got %v, want [%q]", got, wantKey)
	}

	// Guards the exact original bug: argv must be ["echo", "hello"] (two elements), not
	// ["echo hello"] (one element that joins to the same string).
	if got := runner.lastArgv(); len(got) != 2 || got[0] != "echo" || got[1] != "hello" {
		t.Fatalf("argv: got %v, want [echo hello]", got)
	}

	rec.mu.Lock()
	shell := rec.started[0].Shell
	rec.mu.Unlock()

	if shell != "echo hello" {
		t.Errorf("shell: got %q, want %q", shell, "echo hello")
	}

	execID := "exec-1-" + wantKey

	stream := runner.streamFor(execID)
	if stream == nil {
		t.Fatalf("no fake stream recorded for %q", execID)
	}

	stream.push([]byte("hello\n"))

	testsync.WaitFor(
		t,
		testWaitTimeout,
		"terminal output",
		func() bool { return rec.outputCount() >= 1 },
	)

	rec.mu.Lock()
	out := string(rec.output[0].Data)
	rec.mu.Unlock()

	if out != "hello\n" {
		t.Errorf("output: got %q, want %q", out, "hello\n")
	}

	runner.setExited(execID, 0)

	closeErr := stream.Close()
	if closeErr != nil {
		t.Fatalf("close fake stream: %v", closeErr)
	}

	testsync.WaitFor(t, testWaitTimeout, "the session to end", func() bool {
		end, ok := rec.lastEnd()

		return ok && end.Reason != ""
	})

	end, _ := rec.lastEnd()

	if end.Reason != "eof" {
		t.Errorf("reason: got %q, want %q", end.Reason, "eof")
	}

	if end.ExitCode == nil || *end.ExitCode != 0 {
		t.Errorf("exit code: got %v, want 0", end.ExitCode)
	}
}

func TestManager_NaturalEOF_SendsExitCode(t *testing.T) {
	t.Parallel()

	runner := newFakeRunner()
	mgr := termsession.New(runner)
	rec := newFrameRecorder()

	mgr.Start(context.Background(), "sess-5", "container-5", wire.TerminalStartParams{
		Candidates: []string{"/bin/bash"},
		Cols:       80,
		Rows:       24,
	}, rec.sendFn)

	testsync.WaitFor(
		t,
		testWaitTimeout,
		"the session to start",
		func() bool { return rec.startedCount() > 0 },
	)

	const execID = "exec-1-/bin/bash"

	runner.setExited(execID, 3)

	// Closing the underlying stream simulates the shell process exiting on its own,
	// unblocking the manager's blocking Read the same way a real hijacked connection would.
	stream := runner.streamFor(execID)
	if stream == nil {
		t.Fatalf("no fake stream recorded for %q", execID)
	}

	closeErr := stream.Close()
	if closeErr != nil {
		t.Fatalf("close fake stream: %v", closeErr)
	}

	testsync.WaitFor(t, testWaitTimeout, "the session to end", func() bool {
		end, ok := rec.lastEnd()

		return ok && end.Reason != ""
	})

	end, _ := rec.lastEnd()
	if end.Reason != "eof" {
		t.Errorf("reason: got %q, want %q", end.Reason, "eof")
	}

	if end.ExitCode == nil || *end.ExitCode != 3 {
		t.Errorf("exit code: got %v, want 3", end.ExitCode)
	}

	if end.ProcessOutcome != wire.ProcessExited {
		t.Errorf("process outcome: got %q, want %q", end.ProcessOutcome, wire.ProcessExited)
	}
}

func TestManager_Output_ForwardsChunksInOrder(t *testing.T) {
	t.Parallel()

	runner := newFakeRunner()
	mgr := termsession.New(runner)
	rec := newFrameRecorder()

	mgr.Start(context.Background(), "sess-out", "container-out", wire.TerminalStartParams{
		Candidates: []string{"/bin/bash"},
		Cols:       80,
		Rows:       24,
	}, rec.sendFn)

	testsync.WaitFor(
		t,
		testWaitTimeout,
		"the session to start",
		func() bool { return rec.startedCount() > 0 },
	)

	stream := runner.streamFor("exec-1-/bin/bash")
	if stream == nil {
		t.Fatal("no fake stream recorded")
	}

	stream.push([]byte("hello "))
	stream.push([]byte("world"))

	testsync.WaitFor(
		t,
		testWaitTimeout,
		"two output frames",
		func() bool { return rec.outputCount() >= 2 },
	)

	rec.mu.Lock()
	chunk0, chunk1 := string(rec.output[0].Data), string(rec.output[1].Data)
	rec.mu.Unlock()

	if chunk0 != "hello " || chunk1 != "world" {
		t.Errorf("chunks: got %q, %q", chunk0, chunk1)
	}

	mgr.Stop("sess-out")
}

// TestManager_Output_SplitsAtChunkSize verifies pump() never forwards more than
// outputChunkSize (32 KiB) bytes in a single terminal.output frame: a single push larger than
// that must arrive as multiple frames, each capped at the chunk size.
func TestManager_Output_SplitsAtChunkSize(t *testing.T) {
	t.Parallel()

	const (
		chunkSize  = 32 * 1024
		totalBytes = chunkSize + 100
	)

	runner := newFakeRunner()
	mgr := termsession.New(runner)
	rec := newFrameRecorder()

	mgr.Start(context.Background(), "sess-big", "container-big", wire.TerminalStartParams{
		Candidates: []string{"/bin/bash"},
		Cols:       80,
		Rows:       24,
	}, rec.sendFn)

	testsync.WaitFor(
		t,
		testWaitTimeout,
		"the session to start",
		func() bool { return rec.startedCount() > 0 },
	)

	stream := runner.streamFor("exec-1-/bin/bash")
	if stream == nil {
		t.Fatal("no fake stream recorded")
	}

	payload := make([]byte, totalBytes)
	for i := range payload {
		payload[i] = byte('a' + i%26)
	}

	// push blocks until pump() has fully drained it, potentially across multiple Reads —
	// safe to call synchronously since pump() is already reading in the background.
	stream.push(payload)

	testsync.WaitFor(
		t,
		testWaitTimeout,
		"two output frames",
		func() bool { return rec.outputCount() >= 2 },
	)

	rec.mu.Lock()
	frame0, frame1 := rec.output[0].Data, rec.output[1].Data
	frameCount := len(rec.output)
	rec.mu.Unlock()

	if frameCount != 2 {
		t.Fatalf("frame count: got %d, want 2", frameCount)
	}

	if len(frame0) != chunkSize {
		t.Errorf("frame[0] size: got %d, want %d", len(frame0), chunkSize)
	}

	if len(frame1) != totalBytes-chunkSize {
		t.Errorf("frame[1] size: got %d, want %d", len(frame1), totalBytes-chunkSize)
	}

	reassembled := append(append([]byte{}, frame0...), frame1...)
	if !bytes.Equal(reassembled, payload) {
		t.Error("reassembled output does not match pushed payload")
	}

	mgr.Stop("sess-big")
}

func TestManager_Input_WritesToStream(t *testing.T) {
	t.Parallel()

	runner := newFakeRunner()
	mgr := termsession.New(runner)
	rec := newFrameRecorder()

	mgr.Start(context.Background(), "sess-6", "container-6", wire.TerminalStartParams{
		Candidates: []string{"/bin/bash"},
		Cols:       80,
		Rows:       24,
	}, rec.sendFn)

	testsync.WaitFor(
		t,
		testWaitTimeout,
		"the session to start",
		func() bool { return rec.startedCount() > 0 },
	)

	mgr.Input("sess-6", []byte("ls -la\n"))
	mgr.Input("unknown-session", []byte("noop")) // must not panic

	stream := runner.streamFor("exec-1-/bin/bash")
	if stream == nil {
		t.Fatal("no fake stream recorded")
	}

	testsync.WaitFor(
		t,
		testWaitTimeout,
		"the stdin write",
		func() bool { return stream.writeCount() == 1 },
	)

	mgr.Stop("sess-6")

	testsync.WaitFor(t, testWaitTimeout, "the session to end", func() bool {
		end, ok := rec.lastEnd()

		return ok && end.Reason != ""
	})
}

// The size sent with terminal.start must reach the shell even when the sizing done at attach time
// lost its race with Docker starting the process. Without the re-apply, the session ran at Docker's
// default 80x24 until the operator resized their browser window.
func TestManager_Start_AppliesStartSizeOnceRunning(t *testing.T) {
	t.Parallel()

	runner := newFakeRunner()
	mgr := termsession.New(runner)
	rec := newFrameRecorder()

	mgr.Start(context.Background(), "sess-size", "container-size", wire.TerminalStartParams{
		Candidates: []string{"/bin/bash"},
		Cols:       132,
		Rows:       43,
	}, rec.sendFn)

	testsync.WaitFor(
		t,
		testWaitTimeout,
		"a resize call",
		func() bool { return runner.resizeCallCount() > 0 },
	)

	got := runner.lastResize()

	if got.execID != "exec-1-/bin/bash" {
		t.Errorf("resize execID: got %q, want %q", got.execID, "exec-1-/bin/bash")
	}

	if got.cols != 132 || got.rows != 43 {
		t.Errorf("resize cols/rows: got %d/%d, want 132/43", got.cols, got.rows)
	}

	mgr.Stop("sess-size")
}

// A resize that arrives while the shell is still being negotiated must win over the size
// terminal.start carried — it is the newer request. Dropping it (there is no exec to resize yet)
// and then applying the start size left the shell at dimensions the browser had already moved on
// from, with nothing to correct it until the operator resized the window again.
func TestManager_Resize_DuringNegotiationWinsOverStartSize(t *testing.T) {
	t.Parallel()

	runner := newFakeRunner()
	mgr := termsession.New(runner)
	rec := newFrameRecorder()

	mgr.Start(context.Background(), "sess-late", "container-late", wire.TerminalStartParams{
		Candidates: []string{"/bin/bash"},
		Cols:       80,
		Rows:       24,
	}, rec.sendFn)

	// Start registers the session before negotiation begins, and negotiation spends its probe
	// delay before any exec ID is published — so this lands in the window where there is nothing
	// to resize yet.
	mgr.Resize(context.Background(), "sess-late", 200, 50)

	testsync.WaitFor(
		t,
		testWaitTimeout,
		"the session to start",
		func() bool { return rec.startedCount() > 0 },
	)

	if runner.resizeCallCount() != 1 {
		t.Fatalf("resize calls: got %d, want 1", runner.resizeCallCount())
	}

	got := runner.lastResize()
	if got.cols != 200 || got.rows != 50 {
		t.Errorf("resize cols/rows: got %d/%d, want the newer 200/50", got.cols, got.rows)
	}

	mgr.Stop("sess-late")
}

// A candidate that exited as "no such shell" is not a session, and sizing its dead exec would be a
// pointless call against the engine for every shell a container does not have.
func TestManager_Start_NoStartSizeForFailedCandidate(t *testing.T) {
	t.Parallel()

	runner := newFakeRunner()
	runner.setExited("exec-1-/bin/bash", 127)

	mgr := termsession.New(runner)
	rec := newFrameRecorder()

	mgr.Start(context.Background(), "sess-nosize", "container-nosize", wire.TerminalStartParams{
		Candidates: []string{"/bin/bash", "/bin/sh"},
		Cols:       132,
		Rows:       43,
	}, rec.sendFn)

	testsync.WaitFor(
		t,
		testWaitTimeout,
		"the session to start",
		func() bool { return rec.startedCount() > 0 },
	)

	if runner.resizeCallCount() != 1 {
		t.Fatalf(
			"resize calls: got %d, want 1 (only the shell that started)",
			runner.resizeCallCount(),
		)
	}

	got := runner.lastResize()

	if got.execID != "exec-2-/bin/sh" {
		t.Errorf(
			"resize execID: got %q, want the surviving candidate %q",
			got.execID,
			"exec-2-/bin/sh",
		)
	}

	mgr.Stop("sess-nosize")
}

func TestManager_Resize_CallsRunnerWithExecID(t *testing.T) {
	t.Parallel()

	runner := newFakeRunner()
	mgr := termsession.New(runner)
	rec := newFrameRecorder()

	mgr.Start(context.Background(), "sess-resize", "container-resize", wire.TerminalStartParams{
		Candidates: []string{"/bin/bash"},
		Cols:       80,
		Rows:       24,
	}, rec.sendFn)

	testsync.WaitFor(
		t,
		testWaitTimeout,
		"the session to start",
		func() bool { return rec.startedCount() > 0 },
	)

	// Resizing before the session is known must be a silent no-op, not a panic.
	mgr.Resize(context.Background(), "unknown-session", 100, 40)

	mgr.Resize(context.Background(), "sess-resize", 120, 45)

	// The session applies the start size of its own accord, so wait for this resize rather than
	// for the first one to arrive.
	testsync.WaitFor(
		t,
		testWaitTimeout,
		"the 120-column resize",
		func() bool { return runner.resizeCallCount() > 0 && runner.lastResize().cols == 120 },
	)

	got := runner.lastResize()

	if got.execID != "exec-1-/bin/bash" {
		t.Errorf("resize execID: got %q, want %q", got.execID, "exec-1-/bin/bash")
	}

	if got.cols != 120 || got.rows != 45 {
		t.Errorf("resize cols/rows: got %d/%d, want 120/45", got.cols, got.rows)
	}

	mgr.Stop("sess-resize")
}

func TestManager_StopAll_EndsAllSessions(t *testing.T) {
	t.Parallel()

	runner := newFakeRunner()
	mgr := termsession.New(runner)
	rec := newFrameRecorder()

	mgr.Start(context.Background(), "sess-7a", "container-7", wire.TerminalStartParams{
		Candidates: []string{"/bin/bash"},
		Cols:       80,
		Rows:       24,
	}, rec.sendFn)
	mgr.Start(context.Background(), "sess-7b", "container-7", wire.TerminalStartParams{
		Candidates: []string{"/bin/bash"},
		Cols:       80,
		Rows:       24,
	}, rec.sendFn)

	testsync.WaitFor(
		t,
		testWaitTimeout,
		"both sessions to start",
		func() bool { return rec.startedCount() >= 2 },
	)

	mgr.StopAll()

	testsync.WaitFor(t, testWaitTimeout, "both sessions to end", func() bool {
		rec.mu.Lock()
		defer rec.mu.Unlock()

		return len(rec.ends) >= 2
	})
}

func TestManager_Stop_Noop_UnknownSession(t *testing.T) {
	t.Parallel()

	runner := newFakeRunner()
	mgr := termsession.New(runner)

	// Stopping a session that does not exist must not panic.
	mgr.Stop("nonexistent-session")
}
