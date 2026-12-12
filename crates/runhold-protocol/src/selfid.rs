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

//! What a Runhold process runs as: a process on the host, or a container, and which one. The
//! agent reports it to the controller and the controller detects its own the same way, so both
//! judge the kernel's bookkeeping (`/.dockerenv`, `/proc/self/mountinfo`, `/proc/self/cgroup`)
//! by one set of rules.

use std::fs::File;
use std::io::{self, Read as _};
use std::path::{Path, PathBuf};

use serde::{Deserialize, Serialize};

use crate::go_text::fields;

/// The length of a full container ID, the only form a mount path or a cgroup line carries.
pub const CONTAINER_ID_LEN: usize = 64;

/// `ENOENT`, the one errno Go's `fs.ErrNotExist` matches.
const ENOENT: i32 = 2;

/// The destinations a runtime binds its generated files onto (`injectedFiles`). The destination
/// tells the two sides apart: inside the container the mount lands on `/etc/resolv.conf`, while a
/// Docker host's own table shows the same container directory mounted at
/// `/var/lib/docker/containers/<id>/mounts/shm`, so the source alone would read every Docker host
/// as a container.
const INJECTED_FILES: [&[u8]; 3] = [b"/etc/resolv.conf", b"/etc/hostname", b"/etc/hosts"];

/// The cgroup paths that say "in a container" without naming which (`cgroupContainerSlice`).
const CONTAINER_SLICES: [&[u8]; 3] = [b"/kubepods", b"/libpod", b"/lxc"];

/// What a Runhold process runs as, as the wire carries it.
///
/// A process that cannot prove it is native, or that is in a container it cannot name, says
/// `Undetermined` rather than guess: a guess of "native" would let the agent refresh the
/// container it runs in.
#[derive(Clone, Debug, PartialEq, Eq, Serialize, Deserialize)]
#[serde(tag = "kind", rename_all = "camelCase")]
pub enum SelfIdentity {
    /// A process on the host, not in a container.
    Native,
    /// A container, by its full ID.
    Container {
        /// The 64-hex container ID.
        id: String,
    },
    /// In a container it could not identify, or the evidence could not be read.
    Undetermined,
    /// A kind this build does not know, from a newer peer. Read like an absent identity, so one
    /// new kind never makes a whole hello undecodable.
    #[serde(other)]
    Unrecognized,
}

impl SelfIdentity {
    /// The stored form (`agents.self_identity`): `native`, `container:<id>`, `undetermined` or
    /// `unrecognized`. A container ID that is not 64 lowercase hex characters names nothing, so
    /// it is stored as `undetermined`: the peer is in a container it did not identify.
    #[must_use]
    pub fn to_column(&self) -> String {
        match self {
            Self::Native => "native".to_owned(),
            Self::Container { id } if is_container_id(id) => format!("container:{id}"),
            Self::Container { .. } | Self::Undetermined => "undetermined".to_owned(),
            Self::Unrecognized => "unrecognized".to_owned(),
        }
    }

    /// The identity a stored value names; `None` for NULL (a peer that did not say) or anything
    /// [`Self::to_column`] would not write.
    #[must_use]
    pub fn from_column(value: Option<&str>) -> Option<Self> {
        match value? {
            "native" => Some(Self::Native),
            "undetermined" => Some(Self::Undetermined),
            "unrecognized" => Some(Self::Unrecognized),
            other => {
                let id = other.strip_prefix("container:")?;
                is_container_id(id).then(|| Self::Container { id: id.to_owned() })
            }
        }
    }

    /// The container this process runs in, when it named one.
    #[must_use]
    pub fn container_id(&self) -> Option<&str> {
        match self {
            Self::Container { id } => Some(id),
            Self::Native | Self::Undetermined | Self::Unrecognized => None,
        }
    }
}

/// Whether `id` is a full container ID: 64 lowercase hex characters.
#[must_use]
pub fn is_container_id(id: &str) -> bool {
    id.len() == CONTAINER_ID_LEN && is_lower_hex(id.as_bytes())
}

/// Whether a missing `/proc/self` file leaves the answer undetermined (`requireProcEvidence`).
///
/// On Linux it does: a container can run with `/proc` unmounted and no `/.dockerenv`, and that
/// must not read as native. Elsewhere there is no procfs to read and no Linux container to be in,
/// so a developer's native process keeps working.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum ProcEvidence {
    /// A missing proc file is unreadable evidence.
    Required,
    /// A missing proc file is no evidence at all.
    Optional,
}

impl ProcEvidence {
    /// The rule for the platform this build runs on.
    #[must_use]
    pub const fn platform() -> Self {
        if cfg!(target_os = "linux") {
            Self::Required
        } else {
            Self::Optional
        }
    }
}

/// How a failed read is described: the operation (`stat`, `open`, `read`), the path and the
/// error. The agent words it as Go's `*os.PathError` does; anything else may use the default.
pub type Describe<'call> = &'call dyn Fn(&str, &Path, &io::Error) -> String;

/// The default [`Describe`]: `<op> <path>: <error>`.
#[must_use]
pub fn describe_plainly(op: &str, path: &Path, error: &io::Error) -> String {
    format!("{op} {}: {error}", path.display())
}

/// Everything containerization is judged from, read once, so every answer about one environment
/// comes from the same reads.
#[derive(Debug, Default)]
pub struct Evidence {
    dockerenv: bool,
    mountinfo: Vec<u8>,
    cgroup: Vec<u8>,
    /// Why a signal could not be read, one entry per signal.
    pub unreadables: Vec<String>,
}

impl Evidence {
    /// Reads the three signals under `root` (`/` in production). A signal that could not be read
    /// is recorded: a `/.dockerenv` stat that failed other than by not existing, a proc file that
    /// exists and cannot be read, or, where procfs is required, a missing one.
    #[must_use]
    pub fn read(root: &Path, proc: ProcEvidence, describe: Describe<'_>) -> Self {
        let mut found = Self::default();
        let dockerenv = root.join(".dockerenv");
        match std::fs::metadata(&dockerenv) {
            Ok(_) => found.dockerenv = true,
            Err(error) if error.raw_os_error() == Some(ENOENT) => {}
            Err(error) => found.unreadables.push(format!(
                "cannot stat /.dockerenv: {}",
                describe("stat", &dockerenv, &error)
            )),
        }
        found.mountinfo = found.read_proc(root, "mountinfo", proc, describe);
        found.cgroup = found.read_proc(root, "cgroup", proc, describe);
        found
    }

    fn read_proc(
        &mut self,
        root: &Path,
        name: &str,
        proc: ProcEvidence,
        describe: Describe<'_>,
    ) -> Vec<u8> {
        let path: PathBuf = root.join("proc").join("self").join(name);
        let failure = match File::open(&path) {
            Err(error)
                if error.raw_os_error() == Some(ENOENT) && proc == ProcEvidence::Optional =>
            {
                return Vec::new();
            }
            Err(error) => describe("open", &path, &error),
            Ok(mut file) => {
                let mut data = Vec::new();
                match file.read_to_end(&mut data) {
                    Ok(_) => return data,
                    Err(error) => describe("read", &path, &error),
                }
            }
        };
        self.unreadables
            .push(format!("read /proc/self/{name}: {failure}"));
        Vec::new()
    }

    /// Whether any signal says "in a container" (`DetectContainerized`). Three independent
    /// signals, since none is universal: `/.dockerenv` (Docker), a runtime-injected
    /// `/etc/resolv.conf` (Docker and podman), a container cgroup path (containerd, CRI-O,
    /// Kubernetes). `false` is "no positive signal", not "native".
    #[must_use]
    pub fn containerized(&self) -> bool {
        self.dockerenv
            || container_from_mountinfo(&self.mountinfo).is_some()
            || container_from_cgroup(&self.cgroup).is_some()
            || CONTAINER_SLICES
                .iter()
                .any(|slice| contains(&self.cgroup, slice))
    }

    /// The container ID from the mount table or the cgroup path, empty when neither names one
    /// (`DetectContainerID`); a caller refuses on empty rather than guessing.
    #[must_use]
    pub fn container_id(&self) -> String {
        let mounted = container_from_mountinfo(&self.mountinfo);
        let scoped = container_from_cgroup(&self.cgroup);
        // A process sharing another container's network (`network_mode: service:…`) gets that
        // container's injected files, so its mount table names the donor. The cgroup is the
        // process's own; two sources that disagree name nothing a caller may trust.
        match (mounted, scoped) {
            (Some(mounted), Some(scoped)) if mounted != scoped => None,
            (mounted, scoped) => scoped.or(mounted),
        }
        .map(|id| String::from_utf8_lossy(id).into_owned())
        .unwrap_or_default()
    }

    /// What the evidence proves. A positive container signal wins over unreadable evidence, as in
    /// the Compose probe: only "native" needs complete evidence.
    #[must_use]
    pub fn identity(&self) -> SelfIdentity {
        if self.containerized() {
            let id = self.container_id();
            if id.is_empty() {
                SelfIdentity::Undetermined
            } else {
                SelfIdentity::Container { id }
            }
        } else if self.unreadables.is_empty() {
            SelfIdentity::Native
        } else {
            SelfIdentity::Undetermined
        }
    }
}

/// This process's identity, judged from `root` with the platform's procfs rule.
#[must_use]
pub fn detect(root: &Path) -> SelfIdentity {
    Evidence::read(root, ProcEvidence::platform(), &describe_plainly).identity()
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

#[cfg(test)]
mod tests;
