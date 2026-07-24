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

package notify

import (
	"sync"
	"time"
)

// flapTracker delays "agent offline" notifications so a brief reconnect never fires one
// (notifications.md "Throttling and Deduplication": flap_suppression_window, default 5m). One
// timer runs per agent; a reconnect before the timer fires cancels it outright.
//
// Timers run their fire callback on their own goroutine (time.AfterFunc), outside any WaitGroup
// the caller might otherwise track — wg here closes that gap so stopAll can block until every
// fire callback that is already running (i.e. raced a Stop call) has actually finished, not just
// until every timer has been told to stop.
type flapTracker struct {
	mu      sync.Mutex
	window  time.Duration
	timers  map[string]*time.Timer
	afterFn func(time.Duration, func()) *time.Timer
	wg      sync.WaitGroup
}

func newFlapTracker(window time.Duration) *flapTracker {
	return &flapTracker{
		window:  window,
		timers:  make(map[string]*time.Timer),
		afterFn: time.AfterFunc,
	}
}

// offline (re)starts the suppression timer for agentID; fire runs after window elapses unless
// cancel is called first (i.e. the agent reconnects before the window expires).
func (tracker *flapTracker) offline(agentID string, fire func()) {
	tracker.mu.Lock()
	defer tracker.mu.Unlock()

	tracker.stopLocked(agentID)

	tracker.wg.Add(1)
	tracker.timers[agentID] = tracker.afterFn(tracker.window, func() {
		defer tracker.wg.Done()

		fire()
	})
}

// cancel stops a pending offline timer for agentID (called on reconnect).
func (tracker *flapTracker) cancel(agentID string) {
	tracker.mu.Lock()
	defer tracker.mu.Unlock()

	tracker.stopLocked(agentID)
}

// stopLocked stops and forgets any pending timer for agentID. Callers must hold tracker.mu.
func (tracker *flapTracker) stopLocked(agentID string) {
	existing, ok := tracker.timers[agentID]
	if !ok {
		return
	}

	if existing.Stop() {
		// The timer had not fired yet, so its wrapped fire (and the wg.Done it defers) will
		// never run — account for that here instead, or stopAll would wait on it forever.
		tracker.wg.Done()
	}

	delete(tracker.timers, agentID)
}

// stopAll cancels every pending timer and waits (unboundedly) for any fire callback that was
// already running when its Stop lost the race (Stop returning false above) to finish. Callers
// that need a deadline should run this via a bounded-wait helper (see Notifier.Stop) rather than
// call it directly, since a stuck notification Send could otherwise block it indefinitely.
func (tracker *flapTracker) stopAll() {
	tracker.mu.Lock()

	for agentID := range tracker.timers {
		tracker.stopLocked(agentID)
	}

	tracker.mu.Unlock()

	tracker.wg.Wait()
}
