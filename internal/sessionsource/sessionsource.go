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

// Package sessionsource names the one question consumers of agent presence ask of the hub: which
// connection an agent has up right now. It is a leaf so those consumers can depend on the question
// without depending on the hub that answers it.
package sessionsource

// CurrentSessionSource reports an agent's live hub session. Satisfied by *hub.Hub.
//
// A stored per-agent report is current only when it belongs to the connection that is up now, so
// this is what turns a present report into an authoritative one.
type CurrentSessionSource interface {
	// CurrentSessionID returns the controller-assigned session identity of the agent's live
	// connection, and false when it has none.
	CurrentSessionID(agentID string) (string, bool)
}
