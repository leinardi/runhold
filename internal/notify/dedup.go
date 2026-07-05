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

// dedupKey identifies a notification for suppression purposes (notifications.md "Throttling and
// Deduplication": dedupe by (event_type, resource_id) within a configurable window).
type dedupKey struct {
	event      EventName
	resourceID string
}

// dedupTracker suppresses repeat notifications for the same (event, resource) pair within window.
// It is in-memory only — the single-controller architecture needs no durable dedup state.
type dedupTracker struct {
	mu     sync.Mutex
	window time.Duration
	seen   map[dedupKey]time.Time
	now    func() time.Time
}

func newDedupTracker(window time.Duration) *dedupTracker {
	return &dedupTracker{window: window, seen: make(map[dedupKey]time.Time), now: time.Now}
}

// allow reports whether a notification for this (event, resourceID) pair may be sent now,
// recording it if so.
func (tracker *dedupTracker) allow(event EventName, resourceID string) bool {
	tracker.mu.Lock()
	defer tracker.mu.Unlock()

	now := tracker.now()
	key := dedupKey{event: event, resourceID: resourceID}

	lastSeen, ok := tracker.seen[key]
	if ok && now.Sub(lastSeen) < tracker.window {
		return false
	}

	tracker.seen[key] = now
	tracker.evictExpired(now)

	return true
}

// evictExpired drops entries older than window so the map does not grow unbounded across the
// controller's lifetime.
func (tracker *dedupTracker) evictExpired(now time.Time) {
	for key, seenAt := range tracker.seen {
		if now.Sub(seenAt) >= tracker.window {
			delete(tracker.seen, key)
		}
	}
}
