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

//! Where the agent runs (`DetectEnvironment`): native or in a container, which container, and
//! that container's mounts, from the kernel's own bookkeeping under a root.

use std::os::unix::ffi::OsStrExt as _;
use std::path::Path;

use futures_util::future::BoxFuture;
use runhold_docker::CallContext;
pub(super) use runhold_protocol::selfid::ProcEvidence;
use runhold_protocol::selfid::{Evidence, SelfIdentity};

use super::go_bytes::text;
use super::go_os::path_error;
use super::{Environment, Mount};

/// Reads the mounts of the agent's own container (`MountLookup`).
///
/// A trait rather than a Docker client so this module needs none: the mounts come from an inspect
/// the caller has a client for, and a native agent, with no container to inspect, passes none.
pub trait MountLookup: Send + Sync {
    /// The mounts of container `container_id`.
    fn mounts<'call>(
        &'call self,
        cx: &'call CallContext,
        container_id: &'call str,
    ) -> BoxFuture<'call, Result<Vec<Mount>, LookupFailure>>;
}

/// Why a [`MountLookup`] could not answer; only its text is reported.
pub type LookupFailure = Box<dyn std::error::Error + Send + Sync>;

/// The agent's own inspect, as the Go agent wires it (`agentMounts`).
impl MountLookup for runhold_docker::Client {
    fn mounts<'call>(
        &'call self,
        cx: &'call CallContext,
        container_id: &'call str,
    ) -> BoxFuture<'call, Result<Vec<Mount>, LookupFailure>> {
        Box::pin(async move {
            let found = self
                .container_mounts(cx, container_id)
                .await
                .map_err(|error| format!("inspect own container: {error}"))?;
            Ok(found.into_iter().map(Mount::from).collect())
        })
    }
}

/// Why [`detect_environment`] gave a value no caller should keep. The value is still answered,
/// and [`prove_path_identity`](super::prove_path_identity) refuses it; this tells the caller to
/// detect again next time rather than remember it.
#[derive(Debug, thiserror::Error)]
pub enum EnvironmentError {
    /// The evidence could not be read.
    #[error("could not establish whether the agent runs in a container: {0}")]
    Undetermined(String),
    /// Containerized, and no container ID could be recovered.
    #[error("the agent runs in a container but cannot identify it")]
    NoContainerId,
    /// Containerized, and no way to inspect itself.
    #[error("the agent runs in a container but cannot inspect it")]
    NoMountLookup,
    /// Containerized and identified, and its inspect failed.
    #[error("the agent's own container mounts could not be read: {0}")]
    MountLookup(#[source] LookupFailure),
}

/// What [`detect_environment`] established, and why it should not be kept when it should not.
#[derive(Debug)]
pub struct Detection {
    /// Where the agent runs, as far as it could establish.
    pub environment: Environment,
    /// Set whenever `environment` is not one to keep.
    pub problem: Option<EnvironmentError>,
}

/// Establishes where this agent runs, judged from `root` (`/` in production)
/// (`DetectEnvironment`).
///
/// One implementation for everything that needs the answer: the capability report and the refresh
/// that acts on it must judge path identity against the same detection. A failed self-inspection
/// leaves the container ID empty on purpose, so the proof refuses with "cannot identify" rather
/// than anything assuming native.
pub async fn detect_environment(
    cx: &CallContext,
    root: &Path,
    mounts: Option<&dyn MountLookup>,
) -> Detection {
    detect_environment_with(cx, root, mounts, ProcEvidence::platform()).await
}

/// [`detect_environment`] with the platform's procfs rule given (`detectEnvironment`).
pub(super) async fn detect_environment_with(
    cx: &CallContext,
    root: &Path,
    mounts: Option<&dyn MountLookup>,
    proc: ProcEvidence,
) -> Detection {
    let evidence = read_evidence(root, proc);
    let containerized = evidence.containerized();
    // A positive container signal wins over unreadable evidence: the agent is in a container and
    // must prove every path. Only "native" needs complete evidence.
    let undetermined = if containerized {
        String::new()
    } else {
        evidence.unreadables.join("; ")
    };
    let mut environment = Environment {
        containerized,
        undetermined,
        ..Environment::default()
    };
    let problem = if !environment.undetermined.is_empty() {
        Some(EnvironmentError::Undetermined(
            environment.undetermined.clone(),
        ))
    } else if !containerized {
        None
    } else {
        environment.container_id = evidence.container_id();
        match mounts {
            _ if environment.container_id.is_empty() => Some(EnvironmentError::NoContainerId),
            None => Some(EnvironmentError::NoMountLookup),
            Some(lookup) => match lookup.mounts(cx, &environment.container_id).await {
                Ok(found) => {
                    environment.mounts = found;
                    None
                }
                Err(error) => {
                    // Nothing can be proven about any path: clearing the ID routes this into
                    // the same refusal, for the same reason.
                    environment.container_id.clear();
                    Some(EnvironmentError::MountLookup(error))
                }
            },
        }
    };
    Detection {
        environment,
        problem,
    }
}

/// Whether the agent runs inside a container, judged from `root` (`DetectContainerized`).
///
/// Three independent signals, since none is universal and reading a containerized agent as
/// native would skip the proof: `/.dockerenv` (Docker), a runtime-injected `/etc/resolv.conf`
/// (Docker and podman), a container cgroup path (containerd, CRI-O, Kubernetes). `false` is "no
/// positive signal", not "native": [`detect_environment`] also asks whether the evidence read.
#[must_use]
pub fn detect_containerized(root: &Path) -> bool {
    read_evidence(root, ProcEvidence::platform()).containerized()
}

/// The agent's own container ID from the mount table or the cgroup path, empty when neither
/// names one (`DetectContainerID`); the caller refuses on empty rather than guessing.
#[must_use]
pub fn detect_container_id(root: &Path) -> String {
    read_evidence(root, ProcEvidence::platform()).container_id()
}

/// What this agent runs as, judged from `root`, for its hello and heartbeat. The same evidence and
/// rules as [`detect_environment`], without the mount lookup: the identity names the container,
/// and proving paths is the Compose probe's business.
#[must_use]
pub fn detect_self_identity(root: &Path) -> SelfIdentity {
    read_evidence(root, ProcEvidence::platform()).identity()
}

/// The evidence under `root`, a failed read worded as Go's `*os.PathError`.
fn read_evidence(root: &Path, proc: ProcEvidence) -> Evidence {
    Evidence::read(root, proc, &|op, path, error| {
        path_error(op, &text(path.as_os_str().as_bytes()), error)
    })
}
