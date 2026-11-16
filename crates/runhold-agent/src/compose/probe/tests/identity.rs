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

//! Readability and the path-identity proof (`composeprobe_test.go`).

use super::{CONTAINER_ID, Fixture};
use crate::compose::probe::{Environment, Mount, ProbeError, probe_readable, prove_path_identity};

pub(super) fn bind(source: &str, destination: &str) -> Mount {
    Mount {
        mount_type: "bind".to_owned(),
        source: source.to_owned(),
        destination: destination.to_owned(),
    }
}

/// Go: `TestProbeReadableFailsBeforeARefreshRatherThanDuringOne`
#[test]
fn probe_readable_fails_before_a_refresh_rather_than_during_one() {
    let fixture = Fixture::new();
    let present = fixture.file("compose.yaml", b"services: {}\n", 0o600);
    let dir = fixture.root().to_str().expect("text").to_owned();

    // A directory counts as readable: a bind-mount source is one.
    probe_readable(&[present.as_str(), dir.as_str()]).expect("readable");

    let absent = fixture.text("absent.env");
    let error = probe_readable(&[present, absent.clone()]).expect_err("a refusal");
    assert!(error.is_refused(), "{error}");
    assert!(
        error.to_string().contains(&absent),
        "refusal {error} does not name the path that could not be read"
    );
}

/// Go: `TestProvePathIdentityAcceptsANativeAgent`
#[test]
fn prove_path_identity_accepts_a_native_agent() {
    prove_path_identity(
        &Environment::default(),
        &["/srv/compose/media/compose.yaml"],
    )
    .expect("a native agent has nothing to prove");
}

/// Go: `TestProvePathIdentityRefusesAnAgentThatCannotIdentifyItself`
#[test]
fn prove_path_identity_refuses_an_agent_that_cannot_identify_itself() {
    let environment = Environment {
        containerized: true,
        ..Environment::default()
    };

    let error = prove_path_identity(&environment, &["/srv/compose/media/compose.yaml"])
        .expect_err("a refusal");

    assert!(error.is_refused(), "{error}");
    assert!(
        error.to_string().contains("identify"),
        "refusal {error} does not say self-identification was the problem"
    );
}

/// Go: `TestProvePathIdentityRequiresABindMountedAtItsOwnPath` (its eight subtests as rows)
#[test]
fn prove_path_identity_requires_a_bind_mounted_at_its_own_path() {
    let volume = Mount {
        mount_type: "volume".to_owned(),
        source: "/srv/compose".to_owned(),
        destination: "/srv/compose".to_owned(),
    };
    let cases: [(&str, Vec<Mount>, &[&str], bool); 8] = [
        (
            "a bind whose source and destination match",
            vec![bind("/srv/compose", "/srv/compose")],
            &["/srv/compose/media/compose.yaml", "/srv/compose"],
            false,
        ),
        (
            "a bind that relocates the directory",
            vec![bind("/srv/compose", "/app")],
            &["/app/compose.yaml"],
            true,
        ),
        (
            "a named volume rather than a bind",
            vec![volume],
            &["/srv/compose/compose.yaml"],
            true,
        ),
        (
            "a bind on a sibling with a shared prefix",
            vec![bind("/srv/compose-other", "/srv/compose-other")],
            &["/srv/compose/compose.yaml"],
            true,
        ),
        (
            "a bind whose path is a string prefix of the directory",
            vec![bind("/srv/comp", "/srv/comp")],
            &["/srv/compose/compose.yaml"],
            true,
        ),
        (
            "working_dir covered but a discovered path outside it",
            vec![bind("/srv/compose", "/srv/compose")],
            &["/srv/compose/compose.yaml", "/srv/shared/db.env"],
            true,
        ),
        (
            "each path covered by its own identity bind",
            vec![
                bind("/srv/compose", "/srv/compose"),
                bind("/srv/shared", "/srv/shared"),
            ],
            &["/srv/compose/compose.yaml", "/srv/shared/db.env"],
            false,
        ),
        (
            "a relative path no mount can be shown to cover",
            vec![bind("/srv/compose", "/srv/compose")],
            &["compose.yaml"],
            true,
        ),
    ];
    for (name, mounts, paths, refused) in cases {
        let environment = Environment {
            containerized: true,
            container_id: CONTAINER_ID.to_owned(),
            mounts,
            ..Environment::default()
        };

        let answer = prove_path_identity(&environment, paths);

        if refused {
            assert!(
                answer.as_ref().is_err_and(ProbeError::is_refused),
                "{name}: {answer:?}, want a refusal"
            );
        } else {
            assert!(answer.is_ok(), "{name}: {answer:?}");
        }
    }
}
