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

package server_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/leinardi/runhold/internal/audit"
	"github.com/leinardi/runhold/internal/config"
	"github.com/leinardi/runhold/internal/opctx"
	"github.com/leinardi/runhold/internal/server"
)

var (
	errFakeHTTP  = errors.New("fake http shutdown failed")
	errFakeDrain = errors.New("fake drain failed")
	errFakeWait  = errors.New("fake wait failed")
	errFakeAudit = errors.New("fake auditor close failed")
)

// testBudgets are short real budgets: what the tests assert is order and proportion, and a few
// hundred milliseconds keep both observable without a slow suite.
var testBudgets = server.ShutdownBudgets{
	Grace:    800 * time.Millisecond,
	Terminal: 100 * time.Millisecond,
	Reserve:  400 * time.Millisecond,
}

// fakeShutdown records each step RunShutdown takes, and what was left of its context then.
type fakeShutdown struct {
	mu    sync.Mutex
	steps []string
	// remaining is the time left on each step's context when the step started.
	remaining map[string]time.Duration

	httpHang bool
	httpErr  error
	drainErr error
	wait     func(ctx context.Context) error
}

func newFakeShutdown() *fakeShutdown {
	return &fakeShutdown{remaining: map[string]time.Duration{}}
}

func (fake *fakeShutdown) StopTerminal(ctx context.Context) { fake.record("terminal", ctx) }

func (fake *fakeShutdown) StopMaintenance(ctx context.Context) { fake.record("maintenance", ctx) }

func (fake *fakeShutdown) StopNotifications(ctx context.Context) {
	fake.record("notifications", ctx)
}

func (fake *fakeShutdown) Shutdown(ctx context.Context) error {
	fake.record("http", ctx)

	if fake.httpHang {
		<-ctx.Done()

		return fmt.Errorf("fake http shutdown: %w", ctx.Err())
	}

	return fake.httpErr
}

func (fake *fakeShutdown) CloseAdmission() { fake.record("close_admission", nil) }

func (fake *fakeShutdown) DrainAgentSessions(ctx context.Context) error {
	fake.record("drain", ctx)

	return fake.drainErr
}

func (fake *fakeShutdown) WaitOperations(ctx context.Context) error {
	fake.record("wait", ctx)

	if fake.wait != nil {
		return fake.wait(ctx)
	}

	return nil
}

func (fake *fakeShutdown) record(step string, ctx context.Context) {
	fake.mu.Lock()
	defer fake.mu.Unlock()

	fake.steps = append(fake.steps, step)

	if ctx != nil {
		if deadline, ok := ctx.Deadline(); ok {
			fake.remaining[step] = time.Until(deadline)
		}
	}
}

func (fake *fakeShutdown) closer(err error) func(context.Context) error {
	return func(ctx context.Context) error {
		fake.record("auditor", ctx)

		return err
	}
}

var wantShutdownOrder = []string{
	"terminal", "maintenance", "notifications", "http", "close_admission", "drain", "wait",
	"auditor",
}

func TestRunShutdown_Order(t *testing.T) {
	t.Parallel()

	fake := newFakeShutdown()

	err := server.RunShutdown(fake, fake.closer(nil), testBudgets)
	require.NoError(t, err)
	require.Equal(t, wantShutdownOrder, fake.steps)
}

// A failed HTTP shutdown must not skip the rest: the agents still have to be drained and the
// operations waited for, or the database closes under them. Every error is kept.
func TestRunShutdown_HTTPErrorStillDrainsAndKeepsEveryError(t *testing.T) {
	t.Parallel()

	fake := newFakeShutdown()
	fake.httpErr = errFakeHTTP
	fake.drainErr = errFakeDrain
	fake.wait = func(context.Context) error { return errFakeWait }

	err := server.RunShutdown(fake, fake.closer(errFakeAudit), testBudgets)

	require.Equal(t, wantShutdownOrder, fake.steps)

	for _, want := range []error{errFakeHTTP, errFakeDrain, errFakeWait, errFakeAudit} {
		require.ErrorIs(t, err, want)
	}
}

// A hung HTTP shutdown is cut at its sub-deadline, so the drain, the wait and the auditor close
// still get at least the reserve.
func TestRunShutdown_HungHTTPShutdownLeavesTheReserve(t *testing.T) {
	t.Parallel()

	fake := newFakeShutdown()
	fake.httpHang = true

	err := server.RunShutdown(fake, fake.closer(nil), testBudgets)
	require.ErrorIs(t, err, context.DeadlineExceeded)
	require.Equal(t, wantShutdownOrder, fake.steps)

	// The drain's context is the whole budget's, so what it has left is what the HTTP shutdown
	// left. A small allowance covers the scheduling between the two steps.
	const slack = 50 * time.Millisecond

	require.GreaterOrEqual(t, fake.remaining["drain"], testBudgets.Reserve-slack,
		"the HTTP shutdown used up the reserve")
}

// An operation still open at the deadline is named in the returned error, and RunShutdown still
// returns within its budget.
func TestRunShutdown_OperationOpenAtTheDeadlineIsNamed(t *testing.T) {
	t.Parallel()

	tracker := opctx.NewTracker()

	stuck, err := opctx.Detach(opctx.WithTracker(context.Background(), tracker), 0)
	require.NoError(t, err)

	defer stuck.Cancel()

	stuck.Label("op-stuck")

	fake := newFakeShutdown()
	fake.wait = tracker.Wait

	started := time.Now()
	err = server.RunShutdown(fake, fake.closer(nil), testBudgets)

	require.ErrorIs(t, err, opctx.ErrOperationsOpen)
	require.Contains(t, err.Error(), "op-stuck")
	require.Less(t, time.Since(started), testBudgets.Grace+time.Second)
}

// A sink whose delivery hangs is interrupted when the drain budget ends, so the whole shutdown
// returns within it rather than sinkDeliveryTimeout past it.
func TestRunShutdown_HangingSinkDeliveryIsInterrupted(t *testing.T) {
	t.Parallel()

	received := make(chan struct{}, 1)
	release := make(chan struct{})

	hook := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		select {
		case received <- struct{}{}:
		default:
		}

		<-release
	}))

	defer hook.Close()
	defer close(release)

	sinks, err := audit.SinksFromConfig(config.AuditConfig{
		Sinks: []config.AuditSinkConfig{{Type: "webhook", URL: hook.URL}},
	})
	require.NoError(t, err)

	sinkAud := audit.NewSinkAuditor(&recordingNoop{}, sinks)
	sinkAud.Fanout(&audit.Event{OperationID: "op-hanging", Action: "container.restart"})

	select {
	case <-received:
	case <-time.After(5 * time.Second):
		t.Fatal("the webhook never received the delivery")
	}

	fake := newFakeShutdown()

	started := time.Now()
	err = server.RunShutdown(fake, sinkAud.Close, testBudgets)
	elapsed := time.Since(started)

	require.Error(t, err)
	require.Contains(t, err.Error(), "interrupted", "error = %v", err)
	require.Less(t, elapsed, testBudgets.Grace+500*time.Millisecond,
		"the hanging delivery outlived the drain budget")
}

// recordingNoop is an Auditor that records nothing; the sink fan-out is what is under test.
type recordingNoop struct{}

func (*recordingNoop) Record(context.Context, *audit.Event) error { return nil }
