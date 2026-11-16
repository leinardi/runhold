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

//! Whether the agent can reach a project's files, whether a child can be pinned to the agent's
//! daemon, and whether a path names the same file to the agent and to the daemon.

use std::fs::File;

use super::ProbeError;
use super::go_bytes::{text, truncate};
use super::go_os::path_error;
use super::go_path::{clean, is_abs};

/// The only Docker endpoint form a Compose refresh supports.
const UNIX_SCHEME: &str = "unix://";

/// Checks that every path the project depends on can be opened (`ProbeReadable`).
///
/// Opened, not read: the point is to fail here rather than mid-refresh, and the contents of a
/// project's env files are none of Runhold's business. A directory opens, as a bind source is one.
///
/// # Errors
///
/// A refusal naming the first path that cannot be opened, with Go's `open` error.
pub fn probe_readable<S: AsRef<str>>(paths: &[S]) -> Result<(), ProbeError> {
    for path in paths {
        let path = path.as_ref();
        if let Err(error) = File::open(path) {
            return Err(ProbeError::refused(format!(
                "{path} cannot be read: {}",
                path_error("open", path, &error)
            )));
        }
    }
    Ok(())
}

/// Whether a Compose child process can be pinned to the daemon this agent talks to
/// (`ProbeDaemonEndpoint`).
///
/// The child is pinned rather than left to its defaults: the agent's own client may be on a
/// non-default socket, and a child that fell back to the standard one would mutate another engine
/// than the one Runhold inspected. No allowlisted Compose subcommand reports a daemon identity to
/// compare afterwards, so the two are made the same daemon by construction, and an endpoint a
/// child cannot reproduce is refused. Only `unix://` for now; it is probed where capability is
/// decided, so an agent on TCP reports its projects ineligible rather than failing a dispatch.
///
/// # Errors
///
/// A refusal for an unknown endpoint or one that is not `unix://<path>`.
pub fn probe_daemon_endpoint(host: &str) -> Result<(), ProbeError> {
    let trimmed = host.trim();
    if trimmed.is_empty() {
        return Err(ProbeError::refused(
            "the agent's Docker endpoint is not known, so a child cannot be pinned to it",
        ));
    }
    if !trimmed.starts_with(UNIX_SCHEME) || trimmed == UNIX_SCHEME {
        return Err(ProbeError::refused(format!(
            "Compose refresh supports a unix:// Docker endpoint only, not {}",
            text(&truncate(trimmed.as_bytes()))
        )));
    }
    Ok(())
}

/// One mount of the agent's own container, from its inspect.
#[derive(Debug, Clone, Default, PartialEq, Eq)]
pub struct Mount {
    /// The mount type: `bind`, `volume`, ...
    pub mount_type: String,
    /// The source on the host.
    pub source: String,
    /// The path inside the container.
    pub destination: String,
}

impl From<runhold_docker::BindMount> for Mount {
    fn from(mount: runhold_docker::BindMount) -> Self {
        Self {
            mount_type: mount.mount_type,
            source: mount.source,
            destination: mount.destination,
        }
    }
}

/// Where the agent runs, as far as it could establish.
#[derive(Debug, Clone, Default, PartialEq, Eq)]
pub struct Environment {
    /// Whether the agent process runs inside a container.
    pub containerized: bool,
    /// The agent's own container; empty when it runs containerized but could not identify
    /// itself, which is refused rather than assumed safe.
    pub container_id: String,
    /// The agent container's mounts; meaningless when not containerized.
    pub mounts: Vec<Mount>,
    /// Why the agent could not establish whether it runs in a container; empty when it could.
    /// "Native" needs positive evidence (no `/.dockerenv`, and both proc files read and naming no
    /// container), so evidence that could not be read is recorded here rather than read as
    /// native, the direction that would skip the proof.
    pub undetermined: String,
}

/// Proves that each path names the same file to the agent and to the daemon
/// (`ProvePathIdentity`).
///
/// A native agent shares the daemon's filesystem view, so a path is a path. A containerized one
/// must show, for each path on its own, a bind whose source and destination are identical and
/// which contains the path: identical, because a bind that relocates a directory makes the
/// agent's `/app/x/compose.yaml` and the daemon's two different files; per path, because
/// `working_dir` being covered says nothing about an env file that resolved elsewhere.
///
/// # Errors
///
/// A refusal for an undetermined environment, a container that cannot identify itself, a relative
/// path, or a path no identity bind covers.
pub fn prove_path_identity<S: AsRef<str>>(
    environment: &Environment,
    paths: &[S],
) -> Result<(), ProbeError> {
    // First, because the native return below is only as safe as detection is honest.
    if !environment.undetermined.is_empty() {
        return Err(ProbeError::refused(format!(
            "the agent could not establish whether it runs in a container: {}",
            environment.undetermined
        )));
    }
    if !environment.containerized {
        return Ok(());
    }
    if environment.container_id.is_empty() {
        return Err(ProbeError::refused(
            "the agent runs in a container but cannot identify its own container, so it cannot \
             prove the files it reads are the files the daemon reads",
        ));
    }
    for path in paths {
        let path = path.as_ref();
        if !is_abs(path.as_bytes()) {
            return Err(ProbeError::refused(format!(
                "{path} is not absolute, so no mount can be shown to cover it"
            )));
        }
        if !covered_by_identity_bind(&environment.mounts, path) {
            return Err(ProbeError::refused(format!(
                "{path} is not covered by a bind mounted at its own path in container {}; the \
                 agent and the daemon would resolve it to different files",
                environment.container_id
            )));
        }
    }
    Ok(())
}

fn covered_by_identity_bind(mounts: &[Mount], path: &str) -> bool {
    mounts.iter().any(|mount| {
        mount.mount_type == "bind"
            && mount.source == mount.destination
            && path_within(&mount.destination, path)
    })
}

/// Whether `path` is `dir` or lies beneath it, by path element: both cleaned first, so a trailing
/// separator or a `.` cannot decide the answer, and `/srv/comp` does not cover `/srv/compose`.
fn path_within(dir: &str, path: &str) -> bool {
    let dir = clean(dir.as_bytes());
    let path = clean(path.as_bytes());
    if dir == path {
        return true;
    }
    if dir == b"/" {
        return path.starts_with(b"/");
    }
    path.strip_prefix(dir.as_slice())
        .is_some_and(|rest| rest.starts_with(b"/"))
}
