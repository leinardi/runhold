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

package maintenance

import (
	"github.com/leinardi/runhold/internal/audit"
	"github.com/leinardi/runhold/internal/db"
)

// TargetRef is what a refresh is about: a type, an ID, and the name an operator knows it by.
//
// The whole maintenance chain used to be Swarm-shaped — a service ID in the run report, in the
// history row, in the event payload, in the API. A Compose workload has no service ID, so every
// one of those places would have had to either invent one or leave the target unnamed. This is the
// same triple the audit log already identifies its subject with, which is not a coincidence: an
// operator correlating a run report with an audit event should be matching identities, not
// translating between two vocabularies for the same object.
//
// The type is deliberately audit.TargetType rather than a string: the values are a closed set the
// database enforces, and a fifth spelling of "service" is exactly the kind of drift that makes a
// history view quietly empty.
type TargetRef struct {
	Type audit.TargetType
	ID   string
	Name string
}

// ServiceTarget is the identity of a Swarm service as a refresh target.
func ServiceTarget(svc *db.Service) TargetRef {
	return TargetRef{Type: audit.TargetService, ID: svc.ServiceID, Name: svc.Name}
}

// NodeTarget is the identity of a node as a prune target.
func NodeTarget(node *db.Node) TargetRef {
	return TargetRef{Type: audit.TargetNode, ID: node.NodeID, Name: node.Hostname}
}

// ServiceID is the service ID when this target is a Swarm service, and empty otherwise.
//
// It exists so the API can keep emitting `serviceId` for the targets that have one — every
// existing client reads that field — without any caller having to guess from the ID alone whether
// it is looking at a service. A Compose target's ID is not a service ID, and answering with it
// would be worse than answering with nothing.
func (t TargetRef) ServiceID() string {
	if t.Type != audit.TargetService {
		return ""
	}

	return t.ID
}
