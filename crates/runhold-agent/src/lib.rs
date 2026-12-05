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

//! The agent: one per Docker node, dialing the controller.
//!
//! Ported in M3 (docs/features/technical-stack/rust.md, Workspace layout): `config`, `state`,
//! `enroll`, `link` (the WebSocket client), `collector`, `executor`, `logstream`, `terminal` and
//! `health`; `compose` comes in M3 phase 6. It must not link SQLite, the HTTP server, reqwest or
//! lettre.

pub mod agent;
pub mod buildinfo;
pub mod cli;
pub mod collector;
pub mod compose;
pub mod config;
pub mod engine;
pub mod enroll;
pub mod executor;
pub mod health;
pub mod link;
pub mod logger;
pub mod logstream;
pub mod outbound;
pub mod state;
pub mod terminal;
#[cfg(test)]
mod test_support;
pub mod tls;
