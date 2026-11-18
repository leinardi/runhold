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

package hub

// RegisterPendingForTest registers an entry owned by agentID's current session without sending
// anything, for tests whose fake agent writes the result itself. It returns nil when the agent has
// no session. The caller releases it with ReleasePending.
func (hub *Hub) RegisterPendingForTest(agentID, envelopeID string) *PendingEntry {
	sess := hub.currentSession(agentID)
	if sess == nil {
		return nil
	}

	entry := newPendingEntry(envelopeID, sess)

	hub.pendingMu.Lock()
	hub.pending[envelopeID] = entry
	hub.pendingMu.Unlock()

	return entry
}

// RegisterBarrierForTest registers an entry any current session may finish, for the sync barrier,
// which only needs to know that a session's read loop has handled everything written before it.
func (hub *Hub) RegisterBarrierForTest(envelopeID string) *PendingEntry {
	entry := newPendingEntry(envelopeID, nil)
	entry.anyOwner = true

	hub.pendingMu.Lock()
	hub.pending[envelopeID] = entry
	hub.pendingMu.Unlock()

	return entry
}

// SetBeforeEnqueueForTest installs the hook RegisterAndSend runs between registering an entry and
// enqueueing its frame. Set it before any send.
func (hub *Hub) SetBeforeEnqueueForTest(hook func()) {
	hub.beforeEnqueue = hook
}

// OwnerSessionIDForTest returns the session ID of the session the entry is bound to.
func (entry *PendingEntry) OwnerSessionIDForTest() string {
	return entry.owner.sessionID
}
