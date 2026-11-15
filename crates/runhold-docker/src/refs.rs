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

//! References from one Docker object to another, identity only (`internal/dockerclient/refs.go`).

/// A sanitized reference to another object: identity, never content (`ObjectRef`). Exactly one
/// shape per reference: an `id` (with its `name` when known), a `name` alone, or a `target` that is
/// an ID or a name with no way to tell which at collection (a Swarm service's network), which the
/// controller resolves against its inventory.
#[derive(Clone, Debug, Default, PartialEq, Eq, PartialOrd, Ord)]
pub struct ObjectRef {
    /// The referent's ID, when known.
    pub id: String,
    /// The referent's name, when known.
    pub name: String,
    /// An ID or a name, not known which.
    pub target: String,
}

/// One container mount, reduced to what the volume-consumer projection needs (`MountRef`): the
/// host-side source is deliberately absent.
#[derive(Clone, Debug, Default, PartialEq, Eq)]
pub struct MountRef {
    /// Docker's mount type: `volume`, `bind`, `tmpfs`, `npipe`, `image` or `cluster`.
    pub mount_type: String,
    /// The volume's name for a `volume` mount, empty otherwise.
    pub name: String,
    /// The path inside the container.
    pub destination: String,
    /// The volume driver for a `volume` mount, empty otherwise.
    pub driver: String,
}
