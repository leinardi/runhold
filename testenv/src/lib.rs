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

//! The test environment: rust-common's `testenv-core` harness, the DinD Swarm, and what the
//! black-box integration suite needs to run the controller and agent binaries as processes (the
//! launcher, the identity check, the run mode and its manifest check, the API client with its
//! completion reads, the browser streams, a test registry, a webhook receiver and a fake agent).
//! Everything that reaches a daemon, a process or a socket sits behind the `integration` feature;
//! the names and labels a run uses ([`config`]) need neither and always compile, so their test
//! runs in a plain `cargo test`.

#[cfg(feature = "integration")]
pub mod api;
#[cfg(feature = "integration")]
mod cluster;
pub mod config;
#[cfg(feature = "integration")]
mod dind;
#[cfg(feature = "integration")]
pub mod fake_agent;
#[cfg(feature = "integration")]
pub mod http_client;
#[cfg(feature = "integration")]
pub mod http_stub;
#[cfg(feature = "integration")]
pub mod identity;
#[cfg(feature = "integration")]
pub mod launcher;
#[cfg(feature = "integration")]
pub mod manifest;
#[cfg(feature = "integration")]
pub mod registry;
#[cfg(feature = "integration")]
pub mod shard;
#[cfg(feature = "integration")]
pub mod stream;
#[cfg(feature = "integration")]
pub mod wait;
#[cfg(feature = "integration")]
pub mod webhook;

#[cfg(feature = "integration")]
pub use cluster::{
    ENV_DIND_IMAGE, ENV_KEEP_ON_FAILURE, ENV_MANAGERS, ENV_WORKERS, new_logger, spec_from_env,
};
pub use config::cleanup_command;
#[cfg(feature = "integration")]
pub use dind::{cleanup, sweep, up};
pub use testenv_core::Error;
#[cfg(feature = "integration")]
pub use testenv_core::dind::{Cluster, Node, NodeRole, OnFailure, Spec};
