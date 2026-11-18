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

package opctx

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
)

// ErrShuttingDown is returned by Detach once the tracker in its context has closed admission. No
// operation was started: nothing was detached, no intent was recorded, nothing reached an agent.
var ErrShuttingDown = errors.New("controller is shutting down")

// ErrOperationsOpen is returned by Tracker.Wait when its context ends with operations still open.
var ErrOperationsOpen = errors.New("operations still open")

// Tracker counts the detached operations of one controller process, so shutdown can wait for them
// before the database closes.
//
// Detaching from the request is what lets an operation outlive the client that started it; it is
// also what made shutdown blind to it. Nothing waited for a detached operation, so a shutdown
// either cut a dispatch short or raced the database close with its settle write.
//
// Admission and waiting are two calls on purpose. Shutdown closes admission, then drains the agent
// sessions — which is what wakes a dispatch still waiting for its agent — and only then waits. A
// combined close-and-wait before the drain would spend the shutdown reserve waiting for
// dispatches that only the drain can end.
//
// One mutex guards both the closed flag and the open set, so a registration after CloseAdmission
// is impossible rather than merely unlikely.
type Tracker struct {
	mu     sync.Mutex
	closed bool
	open   map[*Op]struct{}
	// zero is closed whenever the open set is empty, and replaced when the first operation opens.
	zero chan struct{}

	beforeAdmit func()
}

// TrackerOption configures a Tracker.
type TrackerOption func(*Tracker)

// WithAdmissionHook runs hook at the start of every admission, before the tracker's lock is
// taken. It is a test seam: it lets a test pause a handler just before its registration, close
// admission, and then resume it.
func WithAdmissionHook(hook func()) TrackerOption {
	return func(tracker *Tracker) {
		tracker.beforeAdmit = hook
	}
}

// NewTracker returns an open tracker with no operations.
func NewTracker(opts ...TrackerOption) *Tracker {
	zero := make(chan struct{})
	close(zero)

	tracker := &Tracker{open: map[*Op]struct{}{}, zero: zero}
	for _, opt := range opts {
		opt(tracker)
	}

	return tracker
}

// CloseAdmission refuses every later registration, and returns at once without waiting.
func (tracker *Tracker) CloseAdmission() {
	tracker.mu.Lock()
	defer tracker.mu.Unlock()

	tracker.closed = true
}

// Wait returns once no operation is open, or with ErrOperationsOpen naming the ones still open
// when ctx ends.
func (tracker *Tracker) Wait(ctx context.Context) error {
	for {
		tracker.mu.Lock()
		empty := len(tracker.open) == 0
		zero := tracker.zero
		tracker.mu.Unlock()

		if empty {
			return nil
		}

		select {
		case <-zero:
		case <-ctx.Done():
			ids := tracker.OpenOperations()
			if len(ids) == 0 {
				return nil
			}

			return fmt.Errorf("%w (%s): %w", ErrOperationsOpen, strings.Join(ids, ", "), ctx.Err())
		}
	}
}

// OpenOperations lists the operations still open, by operation ID, sorted. An operation that has
// not yet been given an ID is listed as "unlabeled".
func (tracker *Tracker) OpenOperations() []string {
	tracker.mu.Lock()

	ops := make([]*Op, 0, len(tracker.open))
	for op := range tracker.open {
		ops = append(ops, op)
	}

	tracker.mu.Unlock()

	ids := make([]string, 0, len(ops))
	for _, op := range ops {
		ids = append(ids, op.label())
	}

	slices.Sort(ids)

	return ids
}

// admit registers operation, or refuses it once admission is closed.
func (tracker *Tracker) admit(operation *Op) error {
	if tracker.beforeAdmit != nil {
		tracker.beforeAdmit()
	}

	tracker.mu.Lock()
	defer tracker.mu.Unlock()

	if tracker.closed {
		return ErrShuttingDown
	}

	if len(tracker.open) == 0 {
		tracker.zero = make(chan struct{})
	}

	tracker.open[operation] = struct{}{}

	return nil
}

// release removes operation. Called exactly once per admitted operation, through its Cancel.
func (tracker *Tracker) release(operation *Op) {
	tracker.mu.Lock()
	defer tracker.mu.Unlock()

	if _, open := tracker.open[operation]; !open {
		return
	}

	delete(tracker.open, operation)

	if len(tracker.open) == 0 {
		close(tracker.zero)
	}
}

// trackerKey carries the process's tracker on a context.
type trackerKey struct{}

// WithTracker returns ctx carrying tracker. The router puts it on every request and the server on
// the maintenance scheduler's context, so every operation a request or a scheduled run detaches
// is one shutdown waits for.
func WithTracker(ctx context.Context, tracker *Tracker) context.Context {
	return context.WithValue(ctx, trackerKey{}, tracker)
}

func trackerFrom(ctx context.Context) *Tracker {
	tracker, _ := ctx.Value(trackerKey{}).(*Tracker)

	return tracker
}
