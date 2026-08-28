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

package dockerclient

// ObjectRef is a sanitized reference from one Docker object to another: identity only, never
// content. It is what the v0.6 consumer projection is built on (docs/features/data-model.md) —
// answering "what is using this network / config / secret" needs the referent's identity and
// nothing else, so nothing else is collected, transported, or stored.
//
// Exactly one shape is used per reference, and the third exists precisely so nothing has to guess:
//
//   - ID (optionally with Name) — the referent's identity is definitely known.
//   - Name — the referent's name is definitely known and its ID is not.
//   - Target — the source supplied a single string that is an ID *or* a name, with no way to tell
//     which at the point of collection. A Swarm service declares its networks this way, and
//     Docker's resolved endpoints cannot settle it either: a service with `endpoint_mode: dnsrr`
//     has no VirtualIPs at all, so "absent from VirtualIPs" does not mean "not an ID". Asserting
//     either interpretation would produce a reference that silently matches the wrong object, or
//     nothing — and "matches nothing" reads downstream as "this network is unused".
//
// A Target is resolved by whoever holds the network inventory (the controller, against the
// `networks` table, matching either column), never by the agent that collected it.
type ObjectRef struct {
	ID     string `json:"id,omitempty"`
	Name   string `json:"name,omitempty"`
	Target string `json:"target,omitempty"`
}

// MountRef is one container mount, reduced to what the volume-consumer projection needs.
//
// The host-side `Source` path is deliberately absent. For a named volume the identity that matters
// is Name; Source is only Docker's own storage location under /var/lib/docker/volumes, and for a
// bind mount it is raw host filesystem layout. Neither answers "which volume is this container
// using", so carrying either across the wire and into the database would disclose more than the
// feature needs. Type distinguishes the cases that have a Name (`volume`) from the ones that do
// not (`bind`, `tmpfs`, `npipe`, `cluster`).
type MountRef struct {
	// Type is Docker's mount type: volume, bind, tmpfs, npipe, image, or cluster.
	Type string `json:"type,omitempty"`
	// Name is the volume name for a `volume` mount; empty for every other type.
	Name string `json:"name,omitempty"`
	// Destination is the path inside the container. Container-internal, never host layout.
	Destination string `json:"destination,omitempty"`
	// Driver is the volume driver for a `volume` mount; empty for every other type.
	Driver string `json:"driver,omitempty"`
}
