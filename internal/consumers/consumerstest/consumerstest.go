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

// Package consumerstest stands in for the hub's live connection state in tests of code that reads
// it through consumers.SessionSource or the narrower sessionsource.CurrentSessionSource.
package consumerstest

// FakeSessions is a fixed, test-controlled view of which session each agent is connected on and
// which agent holds confirmed cluster-wide authority. Fields may be changed between calls; it is not
// safe for concurrent mutation.
type FakeSessions struct {
	// Current maps an agent ID to its live session ID. An agent absent from it has no session.
	Current map[string]string
	// Authority is the agent holding cluster-wide authority, empty when nobody does.
	Authority string
}

// CurrentSessionID returns the agent's session from Current, and false when it has none.
func (fake *FakeSessions) CurrentSessionID(agentID string) (string, bool) {
	sessionID, ok := fake.Current[agentID]

	return sessionID, ok
}

// ClusterAuthorityAgentID returns Authority, and false when it is empty.
func (fake *FakeSessions) ClusterAuthorityAgentID() (string, bool) {
	return fake.Authority, fake.Authority != ""
}
