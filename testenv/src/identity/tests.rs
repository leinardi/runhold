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

//! The identity check's controls: each expectation refuses another binary's answer and any
//! partial match, on recorded answers and on a stub binary.

use std::path::{Path, PathBuf};
use std::time::Duration;

use super::{
    IDENTITY_FLAG, RUST_AGENT_REFUSAL, RUST_CONTROLLER_REFUSAL, RUST_REFUSAL_EXIT_CODE, Reply, ask,
    check, judge, sha256,
};
use crate::launcher::{Binary, Role};

/// What a binary of a Go release answered `-help` with as `argv[0]` `<role>`: Go's `flag`
/// package's defaults for `-config` on stderr, and exit 0. Captured from the last Go release and
/// kept as the negative control: a stale Go build left in `dist/` must never pass.
fn go_usage(role: Role) -> String {
    format!(
        "Usage of {}:\n  -config string\n    \tpath to YAML config file\n",
        role.as_str()
    )
}

fn reply(exit_code: i64, stdout: &str, stderr: &str) -> Reply {
    Reply {
        exit_code: Some(exit_code),
        stdout: stdout.to_owned(),
        stderr: stderr.to_owned(),
    }
}

fn accepts(role: Role, reply: &Reply) -> bool {
    judge(role, Path::new("/stub"), reply).is_ok()
}

/// Each role takes its own refusal and refuses a Go build's usage and the other role's refusal.
#[test]
fn each_role_takes_its_own_refusal_only() {
    for (role, own, other) in [
        (
            Role::Controller,
            RUST_CONTROLLER_REFUSAL,
            RUST_AGENT_REFUSAL,
        ),
        (Role::Agent, RUST_AGENT_REFUSAL, RUST_CONTROLLER_REFUSAL),
    ] {
        assert!(accepts(role, &reply(2, "", own)), "{role:?}");
        assert!(!accepts(role, &reply(2, "", other)), "{role:?}");
        assert!(!accepts(role, &reply(0, "", &go_usage(role))), "{role:?}");
    }
    let error = judge(
        Role::Agent,
        Path::new("dist/agent"),
        &reply(0, "", &go_usage(Role::Agent)),
    )
    .unwrap_err()
    .to_string();
    assert!(
        error.starts_with("dist/agent is not the Rust agent: -help exited 0"),
        "{error}"
    );
}

/// A partial match is refused: a cut or extended stderr, another exit code, output on stdout, or
/// a signal.
#[test]
fn partial_matches_are_refused() {
    let full = RUST_CONTROLLER_REFUSAL;
    for (name, candidate) in [
        ("cut", reply(2, "", &full[..full.len() - 1])),
        ("extended", reply(2, "", &format!("{full}extra\n"))),
        ("exit 1", reply(1, "", full)),
        ("exit 0", reply(0, "", full)),
        ("stdout", reply(2, "usage\n", full)),
        (
            "killed",
            Reply {
                exit_code: None,
                stdout: String::new(),
                stderr: full.to_owned(),
            },
        ),
    ] {
        assert!(!accepts(Role::Controller, &candidate), "{name}");
    }
}

/// Writes a stub that answers `stderr` and exits `code`, and runs it, retrying while another
/// test thread's fork still holds the freshly written file open (`ETXTBSY`).
async fn stub(dir: &Path, name: &str, stderr: &str, code: i64) -> (PathBuf, Reply) {
    let path = dir.join(name);
    let escaped = stderr
        .replace('\\', "\\\\")
        .replace('\n', "\\n")
        .replace('\t', "\\t");
    std::fs::write(
        &path,
        format!("#!/bin/sh\nprintf '{escaped}' >&2\nexit {code}\n"),
    )
    .unwrap();
    std::fs::set_permissions(&path, std::os::unix::fs::PermissionsExt::from_mode(0o755)).unwrap();
    for _ in 0..50 {
        match ask(&path, Role::Controller).await {
            Ok(answered) => return (path, answered),
            Err(error) if error.to_string().contains("Text file busy") => {
                tokio::time::sleep(Duration::from_millis(20)).await;
            }
            Err(error) => panic!("{error}"),
        }
    }
    panic!("the stub stayed busy");
}

/// A stub binary that answers with the controller's refusal passes, with its sha256; one that
/// answers as a Go build does is refused.
#[tokio::test]
async fn a_rust_stub_passes_and_a_go_stub_is_refused() {
    let dir = tempfile::tempdir().unwrap();
    let (path, answered) = stub(dir.path(), "controller", RUST_CONTROLLER_REFUSAL, 2).await;
    assert_eq!(answered, reply(2, "", RUST_CONTROLLER_REFUSAL));
    let rust = Binary {
        role: Role::Controller,
        path: path.clone(),
    };
    let identity = check(&rust).await.unwrap();
    assert_eq!(identity.sha256, sha256(&path).unwrap());
    assert_eq!(identity.sha256.len(), 64);

    let usage = go_usage(Role::Controller);
    let (go_path, answered) = stub(dir.path(), "go-controller", &usage, 0).await;
    assert_eq!(answered, reply(0, "", &usage));
    let go = Binary {
        role: Role::Controller,
        path: go_path,
    };
    let error = check(&go).await.unwrap_err().to_string();
    assert!(
        error.contains("is not the Rust controller: -help exited 0"),
        "{error}"
    );
}

/// Decision 5: the agent refusal fixed here is the one `runhold_agent::cli` writes, so the
/// identity check cannot drift from the binary.
#[test]
fn the_agent_refusal_is_the_agents() {
    let Err(refused) = runhold_agent::cli::parse([std::ffi::OsString::from(IDENTITY_FLAG)]) else {
        panic!("the agent accepted {IDENTITY_FLAG}");
    };
    assert_eq!(
        i64::from(runhold_agent::cli::CliError::EXIT_CODE),
        RUST_REFUSAL_EXIT_CODE
    );
    assert_eq!(refused.stderr(), RUST_AGENT_REFUSAL);
}

/// Difference 37: `--version` runs on both Rust binaries, and the single-dash `-help` the check
/// sends is still refused with the fixed text, so the check classifies both binaries as before.
#[test]
fn the_version_flag_leaves_the_identity_answer_alone() {
    use std::ffi::OsString;

    assert!(
        matches!(
            runhold_controller::cli::parse([OsString::from("--version")]),
            Ok(runhold_controller::cli::Parsed::Version(_))
        ),
        "the controller refused --version"
    );
    assert!(
        matches!(
            runhold_agent::cli::parse([OsString::from("--version")]),
            Ok(runhold_agent::cli::Parsed::Version(_))
        ),
        "the agent refused --version"
    );
    let Err(controller) = runhold_controller::cli::parse([OsString::from(IDENTITY_FLAG)]) else {
        panic!("the controller accepted {IDENTITY_FLAG}");
    };
    assert_eq!(controller.stderr(), RUST_CONTROLLER_REFUSAL);
    let Err(agent) = runhold_agent::cli::parse([OsString::from(IDENTITY_FLAG)]) else {
        panic!("the agent accepted {IDENTITY_FLAG}");
    };
    assert_eq!(agent.stderr(), RUST_AGENT_REFUSAL);
}

/// Decision 5: the controller refusal fixed here is the one `runhold_controller::cli` writes, so
/// the identity check cannot drift from the binary.
#[test]
fn the_controller_refusal_is_the_controllers() {
    let Err(refused) = runhold_controller::cli::parse([std::ffi::OsString::from(IDENTITY_FLAG)])
    else {
        panic!("the controller accepted {IDENTITY_FLAG}");
    };
    assert_eq!(
        i64::from(runhold_controller::cli::CliError::EXIT_CODE),
        RUST_REFUSAL_EXIT_CODE
    );
    assert_eq!(refused.stderr(), RUST_CONTROLLER_REFUSAL);
}
