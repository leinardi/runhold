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
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/leinardi/runhold/internal/agent/termsession"
	"github.com/leinardi/runhold/internal/testsync"
	"github.com/leinardi/runhold/internal/transport/wire"
)

// teardownSessionID is a UUID, as the controller issues: the hangup refuses anything else.
const teardownSessionID = "0f8fad5b-d9cb-469f-a165-70867728950e"

var errFakeInspect = errors.New("exec inspect: daemon unavailable")

// shortTiming keeps every teardown well inside testWaitTimeout, with each wait still long enough
// to hold several polls.
var shortTiming = termsession.Timing{
	Teardown:     500 * time.Millisecond,
	FinalInspect: 50 * time.Millisecond,
	EOTGrace:     50 * time.Millisecond,
	HangupGrace:  50 * time.Millisecond,
	ExitSettle:   50 * time.Millisecond,
	Poll:         5 * time.Millisecond,
}

func (fr *fakeRunner) setInspectHook(
	hook func(ctx context.Context, execID string) (bool, int, error),
) {
	fr.mu.Lock()
	defer fr.mu.Unlock()

	fr.inspectHook = hook
}

func (fr *fakeRunner) setRunHook(hook func(ctx context.Context, cmd []string) (int, error)) {
	fr.mu.Lock()
	defer fr.mu.Unlock()

	fr.runHook = hook
}

func (fr *fakeRunner) envs() [][]string {
	fr.mu.Lock()
	defer fr.mu.Unlock()

	return append([][]string(nil), fr.startEnvs...)
}

// teardownFixture starts one session and waits for its shell.
func teardownFixture(t *testing.T, runner *fakeRunner) (*termsession.Manager, *frameRecorder) {
	t.Helper()

	mgr := termsession.NewWithTiming(runner, shortTiming)
	rec := newFrameRecorder()
	rec.events = runner.events

	mgr.Start(context.Background(), teardownSessionID, "container-td", wire.TerminalStartParams{
		Candidates: []string{"/bin/bash"},
		Cols:       80,
		Rows:       24,
	}, rec.sendFn)

	testsync.WaitFor(t, testWaitTimeout, "the session to start", func() bool {
		return rec.startedCount() > 0
	})

	return mgr, rec
}

func awaitEnd(t *testing.T, rec *frameRecorder) wire.TerminalEndPayload {
	t.Helper()

	testsync.WaitFor(t, testWaitTimeout, "the session to end", func() bool {
		_, ok := rec.lastEnd()

		return ok
	})

	end, _ := rec.lastEnd()

	return end
}

func newTeardownRunner() *fakeRunner {
	runner := newFakeRunner()
	runner.events = &eventLog{}

	return runner
}

// TestManager_Stop_ShellExitsOnEndOfTransmission: a shell at its prompt ends on Ctrl-D, so that is
// all a stop needs — no signal is sent.
func TestManager_Stop_ShellExitsOnEndOfTransmission(t *testing.T) {
	t.Parallel()

	runner := newTeardownRunner()
	mgr, rec := teardownFixture(t, runner)

	mgr.Stop(teardownSessionID)

	end := awaitEnd(t, rec)

	if end.Reason != "stopped" || end.ProcessOutcome != wire.ProcessExited {
		t.Errorf("end = %q/%q, want stopped/exited", end.Reason, end.ProcessOutcome)
	}

	if end.ExitCode == nil || *end.ExitCode != 0 {
		t.Errorf("exit code = %v, want 0", end.ExitCode)
	}

	if !runner.streamFor("exec-1-/bin/bash").wrote([]byte{0x04}) {
		t.Error("the stop did not write end-of-transmission to the shell")
	}

	if hangups := runner.hangups(); len(hangups) != 0 {
		t.Errorf("hangups = %v, want none for a shell that exited on its own", hangups)
	}
}

// TestManager_Stop_AfterTheSessionOutlivedTheBudget: the teardown budget is the end's, counted
// from the stop. A session open for longer than it must still get the whole teardown — here a
// shell that ignores end-of-transmission and has to be signaled — and read as exited.
func TestManager_Stop_AfterTheSessionOutlivedTheBudget(t *testing.T) {
	t.Parallel()

	runner := newTeardownRunner()
	runner.ignoreEOT = true
	runner.honorCtx = true
	opened := time.Now()
	mgr, rec := teardownFixture(t, runner)

	// The session must have been open for longer than the teardown budget when the stop arrives.
	testsync.WaitFor(t, testWaitTimeout, "the session to outlive the teardown budget", func() bool {
		return time.Since(opened) > shortTiming.Teardown+100*time.Millisecond
	})

	mgr.Stop(teardownSessionID)

	end := awaitEnd(t, rec)

	if end.Reason != "stopped" || end.ProcessOutcome != wire.ProcessExited {
		t.Errorf("end = %q/%q, want stopped/exited", end.Reason, end.ProcessOutcome)
	}

	if hangups := runner.hangups(); len(hangups) != 1 {
		t.Errorf("hangups = %v, want the one a shell ignoring end-of-transmission needs", hangups)
	}
}

// TestManager_Stop_FinalInspectAfterTheDeadline: a teardown that ran out of budget before an
// inspect answered still looks once more, and an exec that has exited by then is reported exited
// rather than unknown.
func TestManager_Stop_FinalInspectAfterTheDeadline(t *testing.T) {
	t.Parallel()

	runner := newTeardownRunner()
	runner.ignoreEOT = true
	mgr, rec := teardownFixture(t, runner)

	var calls int

	runner.setInspectHook(func(ctx context.Context, _ string) (bool, int, error) {
		calls++
		if calls == 1 {
			// The daemon is slow until the teardown's budget is gone.
			<-ctx.Done()

			return false, 0, ctx.Err()
		}

		return false, 129, nil
	})

	mgr.Stop(teardownSessionID)

	end := awaitEnd(t, rec)

	if end.ProcessOutcome != wire.ProcessExited || end.ExitCode == nil || *end.ExitCode != 129 {
		t.Errorf("end = %q/%v, want exited with 129", end.ProcessOutcome, end.ExitCode)
	}
}

// TestManager_Stop_SignalsAShellThatIgnoresEndOfTransmission: the hangup runs in its own exec and
// finds the session by the marker its exec carries.
func TestManager_Stop_SignalsAShellThatIgnoresEndOfTransmission(t *testing.T) {
	t.Parallel()

	runner := newTeardownRunner()
	runner.ignoreEOT = true
	mgr, rec := teardownFixture(t, runner)

	mgr.Stop(teardownSessionID)

	end := awaitEnd(t, rec)

	if end.ProcessOutcome != wire.ProcessExited {
		t.Errorf("process outcome = %q, want exited after the hangup", end.ProcessOutcome)
	}

	marker := termsession.SessionMarkerEnv + "=" + teardownSessionID

	if envs := runner.envs(); len(envs) != 1 || !slices.Contains(envs[0], marker) {
		t.Errorf("session exec env = %v, want it to carry %q", envs, marker)
	}

	hangups := runner.hangups()
	if len(hangups) != 1 {
		t.Fatalf("hangups = %v, want exactly one", hangups)
	}

	if len(hangups[0]) != 3 || hangups[0][0] != "sh" || hangups[0][1] != "-c" ||
		!strings.Contains(hangups[0][2], marker) || !strings.Contains(hangups[0][2], "kill -HUP") {
		t.Errorf("hangup = %q, want sh -c finding %q and sending SIGHUP", hangups[0], marker)
	}
}

// TestManager_Stop_ImageWithNoSh: a distroless image has no sh to run the hangup in. The teardown
// does not pretend: the process is still running, and the end says so.
func TestManager_Stop_ImageWithNoSh(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name     string
		exitCode int
		err      error
	}{
		{"exec start refused", 0, errFakeNoSuchFile},
		{"exec exited 127", 127, nil},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			runner := newTeardownRunner()
			runner.ignoreEOT = true
			runner.runHook = func(context.Context, []string) (int, error) { return tc.exitCode, tc.err }
			mgr, rec := teardownFixture(t, runner)

			mgr.Stop(teardownSessionID)

			end := awaitEnd(t, rec)

			if end.ProcessOutcome != wire.ProcessRunning {
				t.Errorf("process outcome = %q, want running", end.ProcessOutcome)
			}

			if end.ExitCode != nil {
				t.Errorf("exit code = %d, want none for a process still running", *end.ExitCode)
			}
		})
	}
}

// TestManager_Stop_FinalInspectFails: an inspect that fails says nothing about the process, so the
// end says unknown rather than guessing.
func TestManager_Stop_FinalInspectFails(t *testing.T) {
	t.Parallel()

	runner := newTeardownRunner()
	runner.ignoreEOT = true
	mgr, rec := teardownFixture(t, runner)

	signaled := make(chan struct{})

	runner.setRunHook(func(context.Context, []string) (int, error) {
		close(signaled)

		return 0, nil
	})
	runner.setInspectHook(func(context.Context, string) (bool, int, error) {
		select {
		case <-signaled:
			return false, 0, errFakeInspect
		default:
			return true, 0, nil
		}
	})

	mgr.Stop(teardownSessionID)

	end := awaitEnd(t, rec)

	if end.ProcessOutcome != wire.ProcessUnknown || end.ExitCode != nil {
		t.Errorf("end = %q/%v, want unknown with no exit code", end.ProcessOutcome, end.ExitCode)
	}
}

// TestManager_Stop_TeardownDeadlineExpires: a daemon that never answers cannot hold the session
// open past its budget, and what it never said is unknown.
func TestManager_Stop_TeardownDeadlineExpires(t *testing.T) {
	t.Parallel()

	runner := newTeardownRunner()
	runner.ignoreEOT = true
	mgr, rec := teardownFixture(t, runner)

	runner.setInspectHook(func(ctx context.Context, _ string) (bool, int, error) {
		<-ctx.Done()

		return false, 0, ctx.Err()
	})

	mgr.Stop(teardownSessionID)

	end := awaitEnd(t, rec)

	if end.ProcessOutcome != wire.ProcessUnknown {
		t.Errorf("process outcome = %q, want unknown", end.ProcessOutcome)
	}
}

// TestManager_Stop_BeforeTheExecExists: a stop seen between candidates ends the negotiation. No
// process ever started, so there is nothing to end and the outcome says so.
func TestManager_Stop_BeforeTheExecExists(t *testing.T) {
	t.Parallel()

	runner := newTeardownRunner()
	runner.startErr["/bin/ash"] = errFakeAshNotFound

	reached := make(chan struct{})
	release := make(chan struct{})
	runner.beforeStart = func(argv string) {
		if argv == "/bin/ash" {
			close(reached)
			<-release
		}
	}

	mgr := termsession.NewWithTiming(runner, shortTiming)
	rec := newFrameRecorder()

	mgr.Start(context.Background(), teardownSessionID, "container-td", wire.TerminalStartParams{
		Candidates: []string{"/bin/ash", "/bin/bash"},
	}, rec.sendFn)

	<-reached
	mgr.Stop(teardownSessionID)
	close(release)

	end := awaitEnd(t, rec)

	if end.Reason != "stopped" || end.ProcessOutcome != wire.ProcessNotStarted {
		t.Errorf("end = %q/%q, want stopped/not_started", end.Reason, end.ProcessOutcome)
	}

	if calls := runner.calls(); !slices.Equal(calls, []string{"/bin/ash"}) {
		t.Errorf("start calls = %v, want only /bin/ash: the stop came before /bin/bash", calls)
	}

	if rec.startedCount() != 0 {
		t.Error("terminal.started sent for a session stopped before any shell started")
	}
}

// TestManager_Stop_WhileTheExecIsCreated: the stop lands while the exec is being created. The
// process that then starts gets the whole teardown, never a bare close of its stream.
func TestManager_Stop_WhileTheExecIsCreated(t *testing.T) {
	t.Parallel()

	runner := newTeardownRunner()

	reached := make(chan struct{})
	release := make(chan struct{})
	runner.beforeStart = func(string) {
		close(reached)
		<-release
	}

	mgr := termsession.NewWithTiming(runner, shortTiming)
	rec := newFrameRecorder()

	mgr.Start(context.Background(), teardownSessionID, "container-td", wire.TerminalStartParams{
		Candidates: []string{"/bin/bash"},
	}, rec.sendFn)

	<-reached
	mgr.Stop(teardownSessionID)
	close(release)

	end := awaitEnd(t, rec)

	if end.Reason != "stopped" || end.ProcessOutcome != wire.ProcessExited {
		t.Errorf("end = %q/%q, want stopped/exited", end.Reason, end.ProcessOutcome)
	}

	if !runner.streamFor("exec-1-/bin/bash").wrote([]byte{0x04}) {
		t.Error("the shell that started after the stop was not torn down")
	}

	if rec.startedCount() != 0 {
		t.Error("terminal.started sent for a session already asked to stop")
	}
}

// TestManager_Stop_IsIdempotent: a repeated Stop, and StopAll on disconnect after it, start no
// second teardown and send no second end.
func TestManager_Stop_IsIdempotent(t *testing.T) {
	t.Parallel()

	runner := newTeardownRunner()
	runner.ignoreEOT = true
	mgr, rec := teardownFixture(t, runner)

	mgr.Stop(teardownSessionID)
	mgr.Stop(teardownSessionID)
	mgr.StopAll()

	awaitEnd(t, rec)
	waitNoSession(t, mgr)

	if eots := countOf(runner.events.all(), "eot"); eots != 1 {
		t.Errorf("end-of-transmission written %d times, want once", eots)
	}

	if hangups := runner.hangups(); len(hangups) != 1 {
		t.Errorf("hangups = %d, want one", len(hangups))
	}
}

// TestManager_Stop_ReturnsWithoutWaitingOnDocker: Stop is called from the agent's inbound
// dispatch, as handleTerminalStop does. A teardown stuck on the daemon must not hold it.
func TestManager_Stop_ReturnsWithoutWaitingOnDocker(t *testing.T) {
	t.Parallel()

	runner := newTeardownRunner()
	runner.ignoreEOT = true
	mgr, rec := teardownFixture(t, runner)

	release := make(chan struct{})

	runner.setInspectHook(func(context.Context, string) (bool, int, error) {
		<-release

		return false, 0, nil
	})

	// Reaching the next line at all is the proof: the inspect blocks until release, which only
	// this goroutine closes.
	mgr.Stop(teardownSessionID)

	if _, ended := rec.lastEnd(); ended {
		t.Error("the session ended while its teardown was still blocked on the daemon")
	}

	close(release)
	awaitEnd(t, rec)
}

// TestManager_End_IsSentOnceAfterTheFinalInspect: the end describes what the final inspect saw,
// so nothing the teardown asks of Docker may come after it, and there is exactly one.
func TestManager_End_IsSentOnceAfterTheFinalInspect(t *testing.T) {
	t.Parallel()

	runner := newTeardownRunner()
	runner.ignoreEOT = true
	mgr, rec := teardownFixture(t, runner)

	mgr.Stop(teardownSessionID)
	awaitEnd(t, rec)
	waitNoSession(t, mgr)

	events := runner.events.all()

	if countOf(events, "end") != 1 {
		t.Fatalf("events = %v, want exactly one end", events)
	}

	if events[len(events)-1] != "end" {
		t.Errorf("events = %v, want the end last", events)
	}

	hangup := slices.Index(events, "hangup")
	if hangup < 0 || !slices.Contains(events[hangup:], "inspect") {
		t.Errorf("events = %v, want an inspect after the hangup", events)
	}
}

func countOf(events []string, event string) int {
	count := 0

	for _, seen := range events {
		if seen == event {
			count++
		}
	}

	return count
}

// waitNoSession waits for the session's goroutine to finish: the manager forgets it last.
func waitNoSession(t *testing.T, mgr *termsession.Manager) {
	t.Helper()

	testsync.WaitFor(t, testWaitTimeout, "the session to be forgotten", func() bool {
		return !mgr.Has(teardownSessionID)
	})
}

// TestManager_Wait_LetsTeardownsFinish: an exiting agent waits for the teardowns StopAll started,
// and gives up when its own budget does rather than hang on a daemon that never answers.
func TestManager_Wait_LetsTeardownsFinish(t *testing.T) {
	t.Parallel()

	runner := newTeardownRunner()
	runner.ignoreEOT = true
	mgr, rec := teardownFixture(t, runner)

	release := make(chan struct{})

	runner.setInspectHook(func(context.Context, string) (bool, int, error) {
		<-release

		return false, 0, nil
	})

	mgr.StopAll()

	expired, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()

	err := mgr.Wait(expired)
	if err == nil {
		t.Error("Wait returned while a teardown was still blocked on the daemon")
	}

	close(release)

	err = mgr.Wait(context.Background())
	if err != nil {
		t.Fatalf("Wait: %v", err)
	}

	if _, ended := rec.lastEnd(); !ended {
		t.Error("Wait returned before the session sent its end")
	}
}
