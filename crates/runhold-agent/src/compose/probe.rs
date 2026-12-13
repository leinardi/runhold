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

//! Whether an agent can run Compose against a project at all (`internal/composeprobe`): is the
//! CLI there, can the agent read the project's files, and is the file the agent reads the file the
//! daemon reads.
//!
//! The third is proven, never assumed. An agent in a container reads paths through its own mount
//! namespace while the daemon resolves them on the host, so one path can name two files at once.
//! The proof is a bind whose source and destination are the same path; an agent that cannot
//! establish that, because it is containerized and cannot identify its own container, is refused
//! with that reason.

mod environment;
mod error;
pub(crate) mod go_bytes;
pub(crate) mod go_os;
mod go_path;
mod identity;
mod plugin;
pub(crate) mod runner;
#[cfg(test)]
mod tests;

pub use environment::{
    Detection, EnvironmentError, LookupFailure, MountLookup, detect_container_id,
    detect_containerized, detect_environment, detect_self_identity,
};
pub use error::ProbeError;
pub use identity::{
    Environment, Mount, probe_daemon_endpoint, probe_readable, prove_path_identity,
};
pub use plugin::{DEFAULT_PLUGIN_PATH, probe_cli, probe_cli_at, require_plugin};
pub use runner::{ExecRunner, MAX_OUTPUT_BYTES, Runner};
