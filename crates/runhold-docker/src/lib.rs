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

//! The Docker SDK boundary (`internal/dockerclient`): the only product crate that talks to the
//! Docker Engine, on rust-common's `docker-client`.
//!
//! Reads go out as raw `GET`s and are decoded into this crate's own types, as moby's Go client
//! decodes them (open strings where bollard's models close an enum, so a value a newer engine adds
//! never fails a whole answer). No bollard type appears in the public API, and every mutation is
//! reviewed against the IaC-safety invariant (`clippy.toml` bans bollard's mutating calls outside
//! an `#[expect]` with that review). Every call takes a [`CallContext`], Go's `ctx`.

mod client;
mod configs;
mod containers;
mod context;
mod diskusage;
mod engine;
mod error;
mod events;
mod exec;
pub mod ids;
mod inspect;
mod logs;
mod logstream;
mod netip;
mod networks;
mod nodes;
mod ops;
#[cfg(test)]
mod ops_tests;
mod prune;
mod refs;
mod secrets;
mod servicelogs;
mod services;
mod stats;
mod tasks;
#[cfg(test)]
mod test_support;
mod volumes;

pub use client::{Client, MAX_API_VERSION, MIN_API_VERSION};
pub use configs::ConfigInfo;
pub use containers::{BindMount, ContainerInfo};
pub use context::{CallContext, ContextError};
pub use diskusage::{DiskUsageOptions, ReclaimableUsage};
pub use engine::{
    ACCOUNTING_CGROUP_DRIVER_NONE, ACCOUNTING_CGROUP_DRIVER_UNKNOWN, ACCOUNTING_CONFIRMED,
    ACCOUNTING_ENGINE_INFO_FAILED, EngineInfo, cgroup_accounting,
};
pub use error::{Error, ErrorKind, Landed};
pub use events::{Event, Events};
pub use exec::{ExecOptions, ExecState, ExecStream};
pub use inspect::ContainerHealth;
pub use logs::{LogDriver, ServiceLogInfo};
pub use logstream::{LogStreamError, LogStreamOptions};
pub use networks::NetworkInfo;
pub use nodes::NodeInfo;
pub use ops::{ExpectedImage, RolloutKind, Written};
pub use prune::{PruneCategoryResult, PrunePolicy, PruneResult};
pub use refs::{MountRef, ObjectRef};
/// The removal verdicts the removals re-check, shared with the controller's answers.
pub use runhold_protocol::removal;
pub use secrets::SecretInfo;
pub use servicelogs::ServiceLogOptions;
pub use services::ServiceInfo;
pub use stats::ContainerStats;
pub use tasks::TaskInfo;
pub use volumes::VolumeInfo;
