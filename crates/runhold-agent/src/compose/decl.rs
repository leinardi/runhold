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

//! The contract for what an agent's Compose projects declare (`internal/composedecl`).
//!
//! It holds the bounds both sides keep to and the sanitizing the controller applies before any of
//! it is stored. A set that does not fit is reported as incomplete, never truncated into something
//! that reads as authoritative: these declarations keep a network or volume from being called safe
//! to remove while a project still declares it, and a set that silently lost entries would do
//! exactly that.
//!
//! The caps matter because both ends of the agent WebSocket read-limit at
//! [`MAX_MESSAGE_BYTES`](runhold_protocol::wire::MAX_MESSAGE_BYTES): an oversized envelope does
//! not arrive truncated, it kills the connection, and a snapshot that always exceeds the limit
//! becomes a permanent reconnect loop.

use std::collections::HashSet;

use runhold_protocol::go_json::{self, GoTime};
use runhold_protocol::wire::{COMPOSE_PROJECTS_SNAPSHOT_VERSION, ComposeProjectsSnapshot};

/// The number of projects one envelope may carry.
pub const MAX_PROJECTS: usize = 64;
/// The number of services one project may declare.
pub const MAX_SERVICES: usize = 256;
/// The number of networks one project may declare.
pub const MAX_NETWORK_KEYS: usize = 128;
/// The number of volumes one project may declare.
pub const MAX_VOLUME_KEYS: usize = 128;
/// The longest project, service, network or volume name, in bytes.
pub const MAX_NAME_BYTES: usize = 256;
/// The longest incompleteness reason, in bytes.
pub const MAX_REASON_BYTES: usize = 512;
/// The largest encoded envelope that may be sent: a quarter of the 4 MiB wire limit, leaving room
/// for framing and for fields this schema does not have yet.
pub const MAX_ENCODED_BYTES: usize = 1024 * 1024;

/// What [`Snapshot::incomplete`] appends once a second problem follows the first.
const AND_MORE: &str = " (and more)";

/// A sanitized project set, as the controller stores and reads it back (`composedecl.Snapshot`).
///
/// It carries no agent or session identity: the caller holds those, taken from the authenticated
/// connection rather than from anything the agent said.
#[derive(Clone, Debug, Default, PartialEq, Eq)]
pub struct Snapshot {
    /// The agent's generation, monotonic within one connection.
    pub generation: i64,
    /// When the agent gathered the set.
    pub collected_at: GoTime,
    /// Whether `projects` is the agent's whole set.
    pub complete: bool,
    /// Why it is not; the agent's reason first, then this side's.
    pub incomplete_reason: String,
    /// The projects, sorted by name, each name once.
    pub projects: Vec<Project>,
}

/// One project's declarations, sanitized (`composedecl.Project`).
#[derive(Clone, Debug, Default, PartialEq, Eq)]
pub struct Project {
    /// The project name, trimmed.
    pub project: String,
    /// Its services, sorted and deduplicated.
    pub services: Vec<String>,
    /// Its network keys, sorted and deduplicated.
    pub network_keys: Vec<String>,
    /// Its volume keys, sorted and deduplicated.
    pub volume_keys: Vec<String>,
}

/// How a snapshot encodes against [`MAX_ENCODED_BYTES`] (`composedecl.FitsWire`'s two results).
#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub struct WireFit {
    /// Whether the encoding is within the budget; false when it cannot be encoded at all.
    pub fits: bool,
    /// The encoded size; 0 when it cannot be encoded.
    pub encoded_bytes: usize,
}

/// Turns what an agent sent into what the controller is willing to store (`composedecl.Sanitize`).
///
/// A schema version this build does not understand is refused (`None`) rather than
/// reinterpreted: guessing at a newer agent's meaning would silently change which resources are
/// reported as in use. Everything else is bounded, deduplicated and sorted, and any bound that had
/// to be applied clears `complete`, so a partial set is never read as the whole truth.
#[must_use]
pub fn sanitize(snapshot: &ComposeProjectsSnapshot) -> Option<Snapshot> {
    if snapshot.version <= 0 || snapshot.version > COMPOSE_PROJECTS_SNAPSHOT_VERSION {
        return None;
    }

    let mut result = Snapshot {
        generation: snapshot.generation,
        collected_at: snapshot.collected_at,
        complete: snapshot.complete,
        incomplete_reason: truncate(&snapshot.incomplete_reason, MAX_REASON_BYTES).to_owned(),
        projects: Vec::new(),
    };

    let mut projects = snapshot.projects.as_slice();
    if projects.len() > MAX_PROJECTS {
        projects = &projects[..MAX_PROJECTS];
        result.incomplete("the agent reported more Compose projects than one snapshot may carry");
    }

    let mut seen: HashSet<&str> = HashSet::with_capacity(projects.len());
    for declared in projects {
        let name = declared.project.trim();

        // A nameless project matches no workload, and a repeated one leaves two answers to the
        // same question with nothing to choose between them.
        if name.is_empty() || name.len() > MAX_NAME_BYTES || !seen.insert(name) {
            result.incomplete(
                "the agent reported a project with no usable name, or the same project twice",
            );
            continue;
        }

        let project = Project {
            project: name.to_owned(),
            services: result.names(&declared.services, MAX_SERVICES, "services"),
            network_keys: result.names(&declared.network_keys, MAX_NETWORK_KEYS, "networks"),
            volume_keys: result.names(&declared.volume_keys, MAX_VOLUME_KEYS, "volumes"),
        };
        result.projects.push(project);
    }

    // Names are unique here, so the order is total and Go's unstable sort agrees.
    result
        .projects
        .sort_by(|left, right| left.project.cmp(&right.project));

    Some(result)
}

impl Snapshot {
    /// Bounds, deduplicates and sorts one declared name list.
    ///
    /// A name that does not fit is dropped and the snapshot stops being complete, rather than
    /// stored in a form nothing can match: these are Compose model keys, and half of one names
    /// nothing.
    fn names(&mut self, values: &[String], limit: usize, kind: &str) -> Vec<String> {
        let mut values = values;
        if values.len() > limit {
            values = &values[..limit];
            self.incomplete(&format!(
                "the agent reported more {kind} than one project may declare"
            ));
        }

        let mut result: Vec<String> = Vec::with_capacity(values.len());
        let mut seen: HashSet<&str> = HashSet::with_capacity(values.len());
        for value in values {
            let name = value.trim();
            if name.is_empty() || name.len() > MAX_NAME_BYTES {
                self.incomplete(&format!(
                    "the agent reported a {kind} entry with no usable name"
                ));
                continue;
            }
            if seen.insert(name) {
                result.push(name.to_owned());
            }
        }

        result.sort_unstable();
        result
    }

    /// Records that this snapshot no longer describes everything, keeping the first reason and
    /// noting that others followed rather than growing one string per problem.
    fn incomplete(&mut self, reason: &str) {
        self.complete = false;

        if self.incomplete_reason.is_empty() {
            reason.clone_into(&mut self.incomplete_reason);
        } else if !self.incomplete_reason.ends_with(AND_MORE) {
            self.incomplete_reason.push_str(AND_MORE);
        }
    }
}

/// Whether `snapshot` encodes within [`MAX_ENCODED_BYTES`] (`composedecl.FitsWire`).
///
/// The producer checks before sending, because the failure on the other side is not a rejected
/// message: an oversized envelope drops the connection, and one that is always oversized
/// reconnects forever. The size is that of Go's `json.Marshal` of the payload, the bytes the
/// controller receives.
#[must_use]
pub fn fits_wire(snapshot: &ComposeProjectsSnapshot) -> WireFit {
    match go_json::to_vec(snapshot) {
        Ok(encoded) => WireFit {
            fits: encoded.len() <= MAX_ENCODED_BYTES,
            encoded_bytes: encoded.len(),
        },
        Err(_) => WireFit {
            fits: false,
            encoded_bytes: 0,
        },
    }
}

/// Cuts `value` to a byte budget without splitting a character.
///
/// Go walks back to a rune start the same way; a Rust `String` is valid UTF-8, so a character
/// boundary is a rune start.
fn truncate(value: &str, limit: usize) -> &str {
    &value[..value.floor_char_boundary(limit)]
}

#[cfg(test)]
mod tests;
