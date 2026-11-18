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

package opctx_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/leinardi/runhold/internal/opctx"
)

// waitBound bounds a wait the test expects to end promptly.
const waitBound = 5 * time.Second

func tracked(tracker *opctx.Tracker) context.Context {
	return opctx.WithTracker(context.Background(), tracker)
}

func TestTracker_CloseAdmissionRefusesNewOperations(t *testing.T) {
	t.Parallel()

	tracker := opctx.NewTracker()
	tracker.CloseAdmission()

	op, err := opctx.Detach(tracked(tracker), 0)
	if !errors.Is(err, opctx.ErrShuttingDown) {
		t.Fatalf("Detach after CloseAdmission = (%v, %v), want ErrShuttingDown", op, err)
	}

	if open := tracker.OpenOperations(); len(open) != 0 {
		t.Fatalf("a refused operation was registered: %v", open)
	}
}

// CloseAdmission must not wait: shutdown drains the agent sessions between closing admission and
// waiting, and only the drain can wake a dispatch still waiting for its agent.
func TestTracker_CloseAdmissionReturnsAtOnceAndWaitFollowsRelease(t *testing.T) {
	t.Parallel()

	tracker := opctx.NewTracker()
	op := mustDetach(t, tracked(tracker), 0)

	closed := make(chan struct{})

	go func() {
		tracker.CloseAdmission()
		close(closed)
	}()

	select {
	case <-closed:
	case <-time.After(waitBound):
		t.Fatal("CloseAdmission waited for an open operation")
	}

	waited := make(chan error, 1)

	go func() {
		waited <- tracker.Wait(context.Background())
	}()

	select {
	case err := <-waited:
		t.Fatalf("Wait returned %v with an operation still open", err)
	case <-time.After(50 * time.Millisecond):
		// A negative assertion over a real window: Wait must still be blocked.
	}

	op.Cancel()

	select {
	case err := <-waited:
		if err != nil {
			t.Fatalf("Wait: %v", err)
		}
	case <-time.After(waitBound):
		t.Fatal("Wait did not return after the last operation released")
	}
}

// A nested Detach reuses its parent's registration, so it succeeds after admission has closed and
// its Cancel releases nothing the parent still holds.
func TestTracker_NestedDetachAfterCloseReusesTheParentSlot(t *testing.T) {
	t.Parallel()

	tracker := opctx.NewTracker()
	outer := mustDetach(t, tracked(tracker), time.Minute)

	tracker.CloseAdmission()

	inner, err := opctx.Detach(outer.Ctx, time.Hour)
	if err != nil {
		t.Fatalf("nested Detach after CloseAdmission: %v", err)
	}

	inner.Cancel()

	if open := tracker.OpenOperations(); len(open) != 1 {
		t.Fatalf("open operations after the nested Cancel = %v, want the outer one", open)
	}

	outer.Cancel()

	err = tracker.Wait(context.Background())
	if err != nil {
		t.Fatalf("Wait: %v", err)
	}
}

func TestTracker_CancelTwiceReleasesOnce(t *testing.T) {
	t.Parallel()

	tracker := opctx.NewTracker()
	first := mustDetach(t, tracked(tracker), 0)
	second := mustDetach(t, tracked(tracker), 0)

	first.Cancel()
	first.Cancel()

	if open := tracker.OpenOperations(); len(open) != 1 {
		t.Fatalf("open operations = %v, want only the second", open)
	}

	second.Cancel()

	if open := tracker.OpenOperations(); len(open) != 0 {
		t.Fatalf("open operations = %v, want none", open)
	}
}

// An operation still open when the shutdown budget ends is named, so the log says which intent
// the startup sweep will settle.
func TestTracker_WaitNamesTheOperationsStillOpen(t *testing.T) {
	t.Parallel()

	tracker := opctx.NewTracker()
	op := mustDetach(t, tracked(tracker), 0)

	defer op.Cancel()

	nested := mustDetach(t, op.Ctx, 0)
	nested.Label("op-123")

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()

	err := tracker.Wait(ctx)
	if !errors.Is(err, opctx.ErrOperationsOpen) || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Wait = %v, want ErrOperationsOpen wrapping the deadline", err)
	}

	if !strings.Contains(err.Error(), "op-123") {
		t.Fatalf("Wait error %q does not name the open operation", err)
	}
}

// The admission hook runs before the lock, so a registration paused there and resumed after
// CloseAdmission is refused rather than slipping in.
func TestTracker_RegistrationPausedAcrossCloseIsRefused(t *testing.T) {
	t.Parallel()

	paused := make(chan struct{})
	resume := make(chan struct{})

	tracker := opctx.NewTracker(opctx.WithAdmissionHook(func() {
		close(paused)
		<-resume
	}))

	result := make(chan error, 1)

	go func() {
		_, err := opctx.Detach(tracked(tracker), 0)
		result <- err
	}()

	<-paused
	tracker.CloseAdmission()
	close(resume)

	select {
	case err := <-result:
		if !errors.Is(err, opctx.ErrShuttingDown) {
			t.Fatalf("Detach = %v, want ErrShuttingDown", err)
		}
	case <-time.After(waitBound):
		t.Fatal("the paused registration never returned")
	}
}
