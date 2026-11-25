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

//! The identity check's controls: each expectation refuses the other implementation's answer and
//! any partial match, on recorded answers and on a stub binary.

use std::path::{Path, PathBuf};
use std::time::Duration;

use super::{
    GO_AGENT_STDERR, GO_CONTROLLER_STDERR, IDENTITY_FLAG, RUST_AGENT_REFUSAL,
    RUST_CONTROLLER_REFUSAL, RUST_REFUSAL_EXIT_CODE, Reply, ask, check, judge, sha256,
};
use crate::launcher::{Binary, Implementation, Role};

fn reply(exit_code: i64, stdout: &str, stderr: &str) -> Reply {
    Reply {
        exit_code: Some(exit_code),
        stdout: stdout.to_owned(),
        stderr: stderr.to_owned(),
    }
}

fn accepts(role: Role, implementation: Implementation, reply: &Reply) -> bool {
    judge(role, implementation, Path::new("/stub"), reply).is_ok()
}

/// The captured Go answers are the `flag` package's defaults for `-config`, under the role's
/// `argv[0]`.
#[test]
fn the_go_answers_are_flag_s_usage() {
    for (role, text) in [
        (Role::Controller, GO_CONTROLLER_STDERR),
        (Role::Agent, GO_AGENT_STDERR),
    ] {
        assert_eq!(
            text,
            format!(
                "Usage of {}:\n  -config string\n    \tpath to YAML config file\n",
                role.as_str()
            )
        );
    }
}

/// Each expectation takes its own implementation's answer and refuses the other's.
#[test]
fn each_answer_is_refused_by_the_other_expectation() {
    for (role, go, rust) in [
        (
            Role::Controller,
            GO_CONTROLLER_STDERR,
            RUST_CONTROLLER_REFUSAL,
        ),
        (Role::Agent, GO_AGENT_STDERR, RUST_AGENT_REFUSAL),
    ] {
        let go = reply(0, "", go);
        let rust = reply(2, "", rust);
        assert!(accepts(role, Implementation::Go, &go), "{role:?}");
        assert!(accepts(role, Implementation::Rust, &rust), "{role:?}");
        assert!(!accepts(role, Implementation::Rust, &go), "{role:?}");
        assert!(!accepts(role, Implementation::Go, &rust), "{role:?}");
    }
    let error = judge(
        Role::Agent,
        Implementation::Rust,
        Path::new("dist/agent"),
        &reply(0, "", GO_AGENT_STDERR),
    )
    .unwrap_err()
    .to_string();
    assert!(
        error.starts_with("dist/agent is not the rust agent: -help exited 0"),
        "{error}"
    );
}

/// A partial match is refused: a cut or extended stderr, another exit code, output on stdout, the
/// other role's text, or a signal.
#[test]
fn partial_matches_are_refused() {
    let full = GO_CONTROLLER_STDERR;
    for (name, candidate) in [
        ("cut", reply(0, "", &full[..full.len() - 1])),
        ("extended", reply(0, "", &format!("{full}extra\n"))),
        ("exit 2", reply(2, "", full)),
        ("stdout", reply(0, "usage\n", full)),
        ("agent's text", reply(0, "", GO_AGENT_STDERR)),
        (
            "killed",
            Reply {
                exit_code: None,
                stdout: String::new(),
                stderr: full.to_owned(),
            },
        ),
    ] {
        assert!(
            !accepts(Role::Controller, Implementation::Go, &candidate),
            "{name}"
        );
    }
    let rust = RUST_CONTROLLER_REFUSAL;
    assert!(!accepts(
        Role::Controller,
        Implementation::Rust,
        &reply(2, "", &rust[..rust.len() - 1])
    ));
    assert!(!accepts(
        Role::Controller,
        Implementation::Rust,
        &reply(1, "", rust)
    ));
}

/// Writes a stub that answers as the Rust controller does, and runs it, retrying while another
/// test thread's fork still holds the freshly written file open (`ETXTBSY`).
async fn rust_stub(dir: &Path) -> (PathBuf, Reply) {
    let path = dir.join("controller");
    std::fs::write(
        &path,
        "#!/bin/sh\nprintf 'controller: -help is not an option; write it as --help\\nUsage: \
         controller [OPTIONS]\\n' >&2\nexit 2\n",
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

/// A stub binary that answers with the Rust refusal passes the Rust expectation, with its sha256,
/// and is refused by the Go one.
#[tokio::test]
async fn a_rust_stub_is_refused_by_the_go_expectation() {
    let dir = tempfile::tempdir().unwrap();
    let (path, answered) = rust_stub(dir.path()).await;
    assert_eq!(answered, reply(2, "", RUST_CONTROLLER_REFUSAL));

    let rust = Binary {
        role: Role::Controller,
        implementation: Implementation::Rust,
        path: path.clone(),
    };
    let identity = check(&rust).await.unwrap();
    assert_eq!(identity.sha256, sha256(&path).unwrap());
    assert_eq!(identity.sha256.len(), 64);

    let go = Binary {
        implementation: Implementation::Go,
        ..rust
    };
    let error = check(&go).await.unwrap_err().to_string();
    assert!(
        error.contains("is not the go controller: -help exited 2"),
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
