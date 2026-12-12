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

//! Where the agent runs (`composeprobe_test.go`'s detection tests and
//! `environment_internal_test.go`).

use std::sync::atomic::{AtomicUsize, Ordering};

use futures_util::future::BoxFuture;
use runhold_docker::CallContext;

use super::identity::bind;
use super::{CONTAINER_ID, Fixture};
use crate::compose::probe::environment::{ProcEvidence, detect_environment_with};
use crate::compose::probe::{
    EnvironmentError, LookupFailure, Mount, MountLookup, ProbeError, detect_container_id,
    detect_containerized, detect_self_identity, prove_path_identity,
};
use runhold_protocol::selfid::SelfIdentity;

/// One fixture file: its path under the root and its content.
type File<'text> = (&'text str, &'text str);
/// A fixture tree.
type Files<'text> = Vec<File<'text>>;

/// The mount a container's own table carries first: its options name a storage layer by a
/// full-length hex ID, the trap for an ID-shaped match anywhere (`overlayLine`).
pub(super) const OVERLAY_LINE: &str = "653 652 0:59 / /var/log rw,relatime - overlay ovl \
     rw,upperdir=/var/lib/docker/overlay2/\
     9f8e7d6c5b4a39281706f5e4d3c2b1a09f8e7d6c5b4a39281706f5e4d3c2b1a0/diff\n";
const CLEAN_CGROUP: &str = "0::/user.slice/user-1000.slice\n";
const CLEAN_MOUNTINFO: &str = "653 652 0:59 / / rw,relatime - ext4 /dev/sda1 rw\n";

/// The mount that names the container: its resolv.conf bound out of its own directory.
fn resolv_line() -> String {
    format!(
        "665 657 254:1 /var/lib/docker/containers/{CONTAINER_ID}/resolv.conf /etc/resolv.conf \
         rw,relatime - ext4 /dev/sda1 rw\n"
    )
}

/// Another container's directory bind-mounted in, the log-collector pattern.
const FOREIGN_CONTAINER_LINE: &str = "712 657 254:1 /var/lib/docker/containers/\
     1122334455667788990011223344556677889900112233445566778899001122\
     / /var/log/pods ro,relatime - ext4 /dev/sda1 ro\n";

/// containerd injects resolv.conf out of the pod sandbox, whose ID is the pause container's.
const SANDBOX_RESOLV_LINE: &str = "665 657 254:1 /var/lib/containerd/io.containerd.grpc.v1.cri/sandboxes/\
     aabbccddeeff00112233445566778899aabbccddeeff00112233445566778899\
     /resolv.conf /etc/resolv.conf rw,relatime - ext4 /dev/sda1 rw\n";

/// A mount lookup that counts its calls and answers `answer`.
struct Lookup {
    calls: AtomicUsize,
    answer: fn() -> Result<Vec<Mount>, LookupFailure>,
}

impl Lookup {
    fn answering(answer: fn() -> Result<Vec<Mount>, LookupFailure>) -> Self {
        Self {
            calls: AtomicUsize::new(0),
            answer,
        }
    }

    /// `noMounts`.
    fn none() -> Self {
        Self::answering(|| Ok(Vec::new()))
    }
}

impl MountLookup for Lookup {
    fn mounts<'call>(
        &'call self,
        _cx: &'call CallContext,
        _container_id: &'call str,
    ) -> BoxFuture<'call, Result<Vec<Mount>, LookupFailure>> {
        self.calls.fetch_add(1, Ordering::SeqCst);
        let answer = (self.answer)();
        Box::pin(async move { answer })
    }
}

/// Go: `TestDetectContainerizedTakesPositiveEvidenceFromAnyRuntime` (its five subtests as rows)
#[test]
fn detect_containerized_takes_positive_evidence_from_any_runtime() {
    let docker_host = format!(
        "812 24 0:70 / /var/lib/docker/containers/{CONTAINER_ID}/mounts/shm rw,nosuid - tmpfs shm \
         rw,size=65536k\n"
    );
    let podman = format!(
        "690 689 0:44 /var/lib/containers/storage/overlay-containers/{CONTAINER_ID}\
         /userdata/resolv.conf /etc/resolv.conf rw - tmpfs "
    );
    let kubernetes = format!("0::/kubepods/besteffort/pod3a4b/{CONTAINER_ID}\n");
    let cases: [(&str, Files<'_>, bool); 5] = [
        (
            "a host with nothing to suggest otherwise",
            vec![
                ("proc/self/mountinfo", OVERLAY_LINE),
                ("proc/self/cgroup", CLEAN_CGROUP),
            ],
            false,
        ),
        (
            // A Docker host's own table names container directories too, at their own paths.
            "a Docker host, whose mount table names containers too",
            vec![
                ("proc/self/mountinfo", &docker_host),
                ("proc/self/cgroup", CLEAN_CGROUP),
            ],
            false,
        ),
        ("the Docker marker file", vec![(".dockerenv", "")], true),
        (
            "a podman container, by its injected resolv.conf",
            vec![("proc/self/mountinfo", &podman)],
            true,
        ),
        (
            "a Kubernetes pod, by its cgroup",
            vec![("proc/self/cgroup", &kubernetes)],
            true,
        ),
    ];
    for (name, files, want) in cases {
        let fixture = Fixture::new();
        fixture.tree(&files);

        assert_eq!(
            detect_containerized(fixture.root()),
            want,
            "{name}: reading a containerized agent as native skips the proof entirely"
        );
    }
}

/// Go: `TestDetectContainerIDReadsTheKernelsOwnBookkeeping` (its six subtests as rows)
#[test]
fn detect_container_id_reads_the_kernels_own_bookkeeping() {
    let decoys = format!("{OVERLAY_LINE}{FOREIGN_CONTAINER_LINE}{}", resolv_line());
    let pod = format!("0::/kubepods/besteffort/pod3a4b/{CONTAINER_ID}\n");
    let scope = format!("0::/system.slice/docker-{CONTAINER_ID}.scope\n");
    let v1 = format!("1:name=systemd:/docker/{CONTAINER_ID}\n");
    let cases: [(&str, Files<'_>, &str); 6] = [
        (
            "from the mount table, past the decoys that precede it",
            vec![("proc/self/mountinfo", &decoys)],
            CONTAINER_ID,
        ),
        (
            "not from a pod sandbox path, which names a different container",
            vec![
                ("proc/self/mountinfo", SANDBOX_RESOLV_LINE),
                ("proc/self/cgroup", &pod),
            ],
            CONTAINER_ID,
        ),
        (
            "from the cgroup scope when the mount table says nothing",
            vec![
                ("proc/self/mountinfo", OVERLAY_LINE),
                ("proc/self/cgroup", &scope),
            ],
            CONTAINER_ID,
        ),
        (
            "from a cgroup v1 path that ends at the ID",
            vec![("proc/self/cgroup", &v1)],
            CONTAINER_ID,
        ),
        (
            "neither source names a container",
            vec![
                ("proc/self/mountinfo", OVERLAY_LINE),
                ("proc/self/cgroup", CLEAN_CGROUP),
            ],
            "",
        ),
        ("nothing to read at all", vec![], ""),
    ];
    for (name, files, want) in cases {
        let fixture = Fixture::new();
        fixture.tree(&files);

        assert_eq!(detect_container_id(fixture.root()), want, "{name}");
    }
}

/// The identity the agent reports judges the same evidence as the probe: a named container, a
/// container it cannot name, and a host whose evidence all reads.
#[test]
fn detect_self_identity_judges_the_probes_evidence() {
    let scope = format!("0::/system.slice/docker-{CONTAINER_ID}.scope\n");
    let cases: [(&str, Files<'_>, SelfIdentity); 3] = [
        (
            "a container the cgroup names",
            vec![
                ("proc/self/mountinfo", OVERLAY_LINE),
                ("proc/self/cgroup", &scope),
            ],
            SelfIdentity::Container {
                id: CONTAINER_ID.to_owned(),
            },
        ),
        (
            "a container nothing names",
            vec![
                (".dockerenv", ""),
                ("proc/self/mountinfo", CLEAN_MOUNTINFO),
                ("proc/self/cgroup", CLEAN_CGROUP),
            ],
            SelfIdentity::Undetermined,
        ),
        (
            "a host whose evidence all reads",
            vec![
                ("proc/self/mountinfo", CLEAN_MOUNTINFO),
                ("proc/self/cgroup", CLEAN_CGROUP),
            ],
            SelfIdentity::Native,
        ),
    ];
    for (name, files, want) in cases {
        let fixture = Fixture::new();
        fixture.tree(&files);

        assert_eq!(detect_self_identity(fixture.root()), want, "{name}");
    }
}

/// Go: `TestDetectEnvironmentNativeNeedsPositiveEvidence` (its four subtests as rows)
#[tokio::test]
async fn detect_environment_native_needs_positive_evidence() {
    let cases: [(&str, &[File<'_>], bool, ProcEvidence, &str); 4] = [
        (
            "mountinfo exists but cannot be read",
            &[
                ("proc/self/mountinfo", "<dir>"),
                ("proc/self/cgroup", CLEAN_CGROUP),
            ],
            false,
            ProcEvidence::Required,
            "mountinfo",
        ),
        (
            "cgroup exists but cannot be read, even where procfs is optional",
            &[
                ("proc/self/mountinfo", CLEAN_MOUNTINFO),
                ("proc/self/cgroup", "<dir>"),
            ],
            false,
            ProcEvidence::Optional,
            "cgroup",
        ),
        (
            "no proc at all on Linux",
            &[],
            false,
            ProcEvidence::Required,
            "mountinfo",
        ),
        (
            "the /.dockerenv stat fails for a reason other than not existing",
            &[
                ("proc/self/mountinfo", CLEAN_MOUNTINFO),
                ("proc/self/cgroup", CLEAN_CGROUP),
            ],
            // A symlink to itself: the stat fails with a loop, not with not-exist.
            true,
            ProcEvidence::Required,
            ".dockerenv",
        ),
    ];
    for (name, files, looping_dockerenv, proc, mentions) in cases {
        let fixture = Fixture::new();
        fixture.tree(files);
        if looping_dockerenv {
            fixture.symlink(".dockerenv", ".dockerenv".as_ref());
        }
        let lookup = Lookup::none();

        let detected =
            detect_environment_with(&CallContext::new(), fixture.root(), Some(&lookup), proc).await;

        assert!(
            matches!(detected.problem, Some(EnvironmentError::Undetermined(_))),
            "{name}: {:?}, want the environment undetermined",
            detected.problem
        );
        let environment = detected.environment;
        assert!(
            !environment.containerized,
            "{name}: unreadable evidence must not read as containerized either"
        );
        assert!(
            environment.undetermined.contains(mentions),
            "{name}: undetermined = {:?}, want it to name {mentions}",
            environment.undetermined
        );
        let proof = prove_path_identity(&environment, &["/srv/compose/compose.yaml"]);
        assert!(
            proof.as_ref().is_err_and(ProbeError::is_refused),
            "{name}: {proof:?}, want an undetermined environment refused"
        );
    }
}

/// Go: `TestDetectEnvironmentNative`
#[tokio::test]
async fn detect_environment_native() {
    let fixture = Fixture::new();
    fixture.tree(&[
        ("proc/self/mountinfo", CLEAN_MOUNTINFO),
        ("proc/self/cgroup", CLEAN_CGROUP),
    ]);

    let detected = detect_environment_with(
        &CallContext::new(),
        fixture.root(),
        None,
        ProcEvidence::Required,
    )
    .await;

    assert!(
        detected.problem.is_none(),
        "{:?}, want none for a native agent",
        detected.problem
    );
    let environment = detected.environment;
    assert!(
        !environment.containerized && environment.undetermined.is_empty(),
        "{environment:?}, want native"
    );
    prove_path_identity(&environment, &["/srv/compose/compose.yaml"])
        .expect("a native agent accepted");
}

/// Go: `TestDetectEnvironmentWithoutProcfsOffLinux`
#[tokio::test]
async fn detect_environment_without_procfs_off_linux() {
    let fixture = Fixture::new();

    let detected = detect_environment_with(
        &CallContext::new(),
        fixture.root(),
        None,
        ProcEvidence::Optional,
    )
    .await;

    assert!(detected.problem.is_none(), "{:?}", detected.problem);
    let environment = detected.environment;
    assert!(
        !environment.containerized && environment.undetermined.is_empty(),
        "{environment:?}, want native"
    );
}

/// Go: `TestDetectEnvironmentContainerSignalWins`
#[tokio::test]
async fn detect_environment_container_signal_wins() {
    let fixture = Fixture::new();
    let resolv = resolv_line();
    fixture.tree(&[
        ("proc/self/mountinfo", &resolv),
        ("proc/self/cgroup", "<dir>"),
    ]);
    let lookup = Lookup::answering(|| Ok(vec![bind("/srv", "/srv")]));

    let detected = detect_environment_with(
        &CallContext::new(),
        fixture.root(),
        Some(&lookup),
        ProcEvidence::Required,
    )
    .await;

    assert!(
        detected.problem.is_none(),
        "{:?}, want none for an identified container",
        detected.problem
    );
    let environment = detected.environment;
    assert!(
        environment.containerized
            && environment.undetermined.is_empty()
            && environment.container_id == CONTAINER_ID,
        "{environment:?}, want containerized as {CONTAINER_ID}"
    );
    assert_eq!(lookup.calls.load(Ordering::SeqCst), 1, "mount lookups");
}

/// Go: `TestDetectEnvironmentContainerFailures` (its three subtests as rows)
#[tokio::test]
async fn detect_environment_container_failures() {
    let resolv = resolv_line();
    let failing = Lookup::answering(|| Err("inspect failed".into()));
    let none = Lookup::none();
    let cases: [(&str, Files<'_>, Option<&Lookup>); 3] = [
        (
            "no recoverable container ID",
            vec![
                (".dockerenv", ""),
                ("proc/self/mountinfo", CLEAN_MOUNTINFO),
                ("proc/self/cgroup", CLEAN_CGROUP),
            ],
            Some(&none),
        ),
        (
            "the mount lookup failed",
            vec![
                ("proc/self/mountinfo", &resolv),
                ("proc/self/cgroup", CLEAN_CGROUP),
            ],
            Some(&failing),
        ),
        (
            "no way to inspect itself",
            vec![
                ("proc/self/mountinfo", &resolv),
                ("proc/self/cgroup", CLEAN_CGROUP),
            ],
            None,
        ),
    ];
    for (name, files, lookup) in cases {
        let fixture = Fixture::new();
        fixture.tree(&files);
        let lookup = lookup.map(|lookup| lookup as &dyn MountLookup);

        let detected = detect_environment_with(
            &CallContext::new(),
            fixture.root(),
            lookup,
            ProcEvidence::Required,
        )
        .await;

        let environment = &detected.environment;
        match (name, &detected.problem) {
            ("no recoverable container ID", Some(EnvironmentError::NoContainerId)) => {
                assert!(
                    environment.containerized && environment.container_id.is_empty(),
                    "{name}: {environment:?}, want containerized with no ID"
                );
            }
            ("the mount lookup failed", Some(EnvironmentError::MountLookup(error))) => {
                assert_eq!(error.to_string(), "inspect failed", "{name}");
                assert!(
                    environment.container_id.is_empty(),
                    "{name}: the ID is cleared so the proof refuses"
                );
            }
            ("no way to inspect itself", Some(EnvironmentError::NoMountLookup)) => {}
            (_, problem) => panic!("{name}: {problem:?}"),
        }
        assert!(
            prove_path_identity(environment, &["/srv/x"]).is_err(),
            "{name}: must be refused"
        );
    }
}
