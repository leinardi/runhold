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

//! The wire protocol and the shared vocabulary of both binaries.
//!
//! It holds the wire envelope `{type,id,ts,payload}`, every message and payload and
//! `PROTOCOL_VERSION` ([`wire`]), Go's JSON encoding of them ([`go_json`]), and the vocabulary both
//! binaries share: their build stamp ([`buildinfo`]), the labels ([`labels`]), image references
//! ([`image`]), platforms ([`platform`]), registry hosts ([`registry`]), the bounds and
//! sanitizing of a Compose project set ([`compose_decl`]), the Compose refresh outcome matrix
//! ([`compose_outcome`]) and argv ([`compose_argv`]), Go's path text ([`go_path`]), the redaction
//! of free text and inspect documents ([`redact`]), and whether Runhold supports removing a
//! resource ([`removal`]). It links no async runtime, no Docker SDK and no database.

pub mod buildinfo;
pub mod compose_argv;
pub mod compose_decl;
pub mod compose_outcome;
mod go_enum;
pub mod go_json;
pub mod go_path;
pub mod go_text;
pub mod image;
pub mod labels;
mod pattern;
pub mod platform;
pub mod redact;
pub mod registry;
pub mod removal;
pub mod selfid;
pub mod wire;

// Probe of the CI path filters; never merged.
