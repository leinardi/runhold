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
type flapTracker struct {
	mu      sync.Mutex
	window  time.Duration
	timers  map[string]*time.Timer
	afterFn func(time.Duration, func()) *time.Timer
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

	existing, ok := tracker.timers[agentID]
	if ok {
		existing.Stop()
	}

	tracker.timers[agentID] = tracker.afterFn(tracker.window, fire)
}

// cancel stops a pending offline timer for agentID (called on reconnect).
func (tracker *flapTracker) cancel(agentID string) {
	tracker.mu.Lock()
	defer tracker.mu.Unlock()

	existing, ok := tracker.timers[agentID]
	if !ok {
		return
	}

	existing.Stop()
	delete(tracker.timers, agentID)
}
