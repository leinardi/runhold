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

use std::fs::File;
use std::io::Read as _;
use std::os::unix::ffi::OsStrExt as _;
use std::path::Path;

use futures_util::future::BoxFuture;
use runhold_docker::CallContext;

use super::go_bytes::{fields, text};
use super::go_os::{is_not_exist, path_error};
use super::go_path::{join, stat};
use super::{Environment, Mount};

/// The length of a full container ID, the only form a mount path or a cgroup line carries.
const CONTAINER_ID_LEN: usize = 64;

/// The destinations a runtime binds its generated files onto (`injectedFiles`). The destination
/// tells the two sides apart: inside the container the mount lands on `/etc/resolv.conf`, while a
/// Docker host's own table shows the same container directory mounted at
/// `/var/lib/docker/containers/<id>/mounts/shm`, so the source alone would read every Docker host
/// as a container.
const INJECTED_FILES: [&[u8]; 3] = [b"/etc/resolv.conf", b"/etc/hostname", b"/etc/hosts"];

/// The cgroup paths that say "in a container" without naming which (`cgroupContainerSlice`).
const CONTAINER_SLICES: [&[u8]; 3] = [b"/kubepods", b"/libpod", b"/lxc"];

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

/// Whether a missing `/proc/self` file leaves the answer undetermined (`requireProcEvidence`).
///
/// On Linux it does: a container can run with `/proc` unmounted and no `/.dockerenv`, and that
/// must not read as native. Elsewhere there is no procfs to read and no Linux container to be in,
/// so a developer's native agent keeps working.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub(super) enum ProcEvidence {
    /// A missing proc file is unreadable evidence.
    Required,
    /// A missing proc file is no evidence at all.
    Optional,
}

impl ProcEvidence {
    const fn platform() -> Self {
        if cfg!(target_os = "linux") {
            Self::Required
        } else {
            Self::Optional
        }
    }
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
    let evidence = Evidence::read(root, proc);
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
    Evidence::read(root, ProcEvidence::platform()).containerized()
}

/// The agent's own container ID from the mount table or the cgroup path, empty when neither
/// names one (`DetectContainerID`); the caller refuses on empty rather than guessing.
#[must_use]
pub fn detect_container_id(root: &Path) -> String {
    Evidence::read(root, ProcEvidence::platform()).container_id()
}

/// Everything containerization is judged from, read once, so every answer about one environment
/// comes from the same reads.
#[derive(Debug, Default)]
struct Evidence {
    dockerenv: bool,
    mountinfo: Vec<u8>,
    cgroup: Vec<u8>,
    unreadables: Vec<String>,
}

impl Evidence {
    /// Reads the three signals under `root`. A signal that could not be read is recorded: a
    /// `/.dockerenv` stat that failed other than by not existing, a proc file that exists and
    /// cannot be read, or, where procfs is required, a missing one.
    fn read(root: &Path, proc: ProcEvidence) -> Self {
        let root = root.as_os_str().as_bytes();
        let mut found = Self::default();
        let dockerenv = join(&[root, b".dockerenv"]);
        match stat(&dockerenv) {
            Ok(_) => found.dockerenv = true,
            Err(error) if is_not_exist(&error) => {}
            Err(error) => found.unreadables.push(format!(
                "cannot stat /.dockerenv: {}",
                path_error("stat", &text(&dockerenv), &error)
            )),
        }
        found.mountinfo = found.read_proc(root, "mountinfo", proc);
        found.cgroup = found.read_proc(root, "cgroup", proc);
        found
    }

    fn read_proc(&mut self, root: &[u8], name: &str, proc: ProcEvidence) -> Vec<u8> {
        let path = join(&[root, b"proc", b"self", name.as_bytes()]);
        let shown = text(&path);
        let failure = match File::open(std::ffi::OsStr::from_bytes(&path)) {
            Err(error) if is_not_exist(&error) && proc == ProcEvidence::Optional => {
                return Vec::new();
            }
            Err(error) => path_error("open", &shown, &error),
            Ok(mut file) => {
                let mut data = Vec::new();
                match file.read_to_end(&mut data) {
                    Ok(_) => return data,
                    Err(error) => path_error("read", &shown, &error),
                }
            }
        };
        self.unreadables
            .push(format!("read /proc/self/{name}: {failure}"));
        Vec::new()
    }

    fn containerized(&self) -> bool {
        self.dockerenv
            || container_from_mountinfo(&self.mountinfo).is_some()
            || container_from_cgroup(&self.cgroup).is_some()
            || CONTAINER_SLICES
                .iter()
                .any(|slice| contains(&self.cgroup, slice))
    }

    fn container_id(&self) -> String {
        container_from_mountinfo(&self.mountinfo)
            .or_else(|| container_from_cgroup(&self.cgroup))
            .map(text)
            .unwrap_or_default()
    }
}

/// The ID out of a mount whose root is a container directory and whose mount point is a file a
/// runtime injects (`containerFromMountinfo`). Fields, per the kernel: id, parent, major:minor,
/// root, mount point, options, ...; only the root and the mount point are read.
fn container_from_mountinfo(data: &[u8]) -> Option<&[u8]> {
    data.split(|byte| *byte == b'\n').find_map(|line| {
        let found = fields(line);
        let (Some(root), Some(mount_point)) = (found.get(3), found.get(4)) else {
            return None;
        };
        if !INJECTED_FILES.contains(mount_point) {
            return None;
        }
        mounted_from_container_dir(root)
    })
}

/// Go's `containers/([0-9a-f]{64})/` (`mountedFromContainerDir`), leftmost match: the container
/// directory a runtime binds its files out of (`.../containers/<id>/resolv.conf` under Docker,
/// `.../overlay-containers/<id>/userdata/...` under podman). Anchored on that directory, not on
/// "64 hex characters anywhere": the table also carries `upperdir=.../overlay2/<64 hex>/diff`, a
/// storage layer, and a pod sandbox's directory, which names the pause container.
fn mounted_from_container_dir(root: &[u8]) -> Option<&[u8]> {
    const PREFIX: &[u8] = b"containers/";
    (0..root.len()).find_map(|start| {
        let id_at = start + PREFIX.len();
        let id = root.get(id_at..id_at + CONTAINER_ID_LEN)?;
        (root.get(start..id_at) == Some(PREFIX)
            && is_lower_hex(id)
            && root.get(id_at + CONTAINER_ID_LEN) == Some(&b'/'))
        .then_some(id)
    })
}

/// Go's `(?:^|[/-])([0-9a-f]{64})(?:[/.]|\s|$)` (`cgroupContainerID`), leftmost match: a full
/// ID in a bare Docker or containerd path or a systemd scope (`docker-<id>.scope`). RE2's `\s` is
/// `[\t\n\f\r ]`, without the vertical tab.
fn container_from_cgroup(data: &[u8]) -> Option<&[u8]> {
    let id_ending_at = |at: usize| {
        let id = data.get(at..at + CONTAINER_ID_LEN)?;
        let after = data.get(at + CONTAINER_ID_LEN);
        (is_lower_hex(id) && after.is_none_or(|byte| b"/.\t\n\x0c\r ".contains(byte))).then_some(id)
    };
    (0..data.len()).find_map(|start| {
        let anchored = if start == 0 { id_ending_at(0) } else { None };
        anchored.or_else(|| {
            data.get(start)
                .filter(|byte| **byte == b'/' || **byte == b'-')
                .and_then(|_| id_ending_at(start + 1))
        })
    })
}

fn is_lower_hex(id: &[u8]) -> bool {
    id.iter()
        .all(|byte| byte.is_ascii_digit() || (b'a'..=b'f').contains(byte))
}

fn contains(haystack: &[u8], needle: &[u8]) -> bool {
    haystack
        .windows(needle.len())
        .any(|window| window == needle)
}
