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
 *
 * Adapted from bitgauge/testenv/src/identity.rs at 9be3b0d20765, originally GPL-3.0-or-later, Copyright (c) 2026 Roberto Leinardi.
 */

//! The implementation identity check: before any test, the suite proves that each binary under
//! test is the implementation it was asked to test, and fails (never skips) when it is not.
//!
//! Each binary runs as `<binary> -help` ([`IDENTITY_FLAG`]) with `argv[0]` set to its role, an
//! empty environment and no stdin. Go's `flag` package prints its defaults on stderr, exactly
//! the text captured from a Go run into `testenv/testdata/identity/go_<role>.stderr`, and exits 0.
//! The Rust binaries' argument pre-scan refuses a single-dash long option, as BitGauge's does:
//! [`RUST_CONTROLLER_REFUSAL`] or [`RUST_AGENT_REFUSAL`] on stderr, nothing on stdout, exit 2.
//! Each answer is matched whole ([`judge`]), so neither build can stand in for the other. The
//! Rust answers are fixed here; `identity::tests::the_agent_refusal_is_the_agents` binds the
//! agent's to `runhold_agent::cli`, and M4 phase 1 binds the controller's to its CLI.
//!
//! The check does not tell the controller from the agent: the Go binaries answer the same text
//! for the same `argv[0]`, and the role is the one the launcher passes. A swapped binary fails at
//! startup instead, on its config.

use std::fmt::Write as _;
use std::path::Path;
use std::process::Stdio;
use std::time::Duration;

use sha2::{Digest as _, Sha256};
use testenv_core::identity::{Answer, Quoting, Text, excerpt};

pub use testenv_core::identity::IDENTITY_FLAG;

use crate::Error;
use crate::launcher::{Binary, Implementation, Role};

/// Bounds one `-help` run: a binary that does not answer is not the one expected.
const HELP_TIMEOUT: Duration = Duration::from_secs(10);

/// What the Go controller writes to stderr for [`IDENTITY_FLAG`] as `argv[0]` `controller`.
pub const GO_CONTROLLER_STDERR: &str = include_str!("../testdata/identity/go_controller.stderr");
/// What the Go agent writes to stderr for [`IDENTITY_FLAG`] as `argv[0]` `agent`.
pub const GO_AGENT_STDERR: &str = include_str!("../testdata/identity/go_agent.stderr");
/// The exit code Go's `flag` package answers a help request with.
pub const GO_HELP_EXIT_CODE: i64 = 0;

/// The exit code the Rust binaries refuse [`IDENTITY_FLAG`] with: a command line that cannot run.
pub const RUST_REFUSAL_EXIT_CODE: i64 = 2;
/// What the Rust controller writes to stderr for [`IDENTITY_FLAG`], byte for byte.
pub const RUST_CONTROLLER_REFUSAL: &str =
    "controller: -help is not an option; write it as --help\nUsage: controller [OPTIONS]\n";
/// What the Rust agent writes to stderr for [`IDENTITY_FLAG`], byte for byte.
pub const RUST_AGENT_REFUSAL: &str =
    "agent: -help is not an option; write it as --help\nUsage: agent [OPTIONS]\n";

/// The whole answer `implementation`'s `role` gives [`IDENTITY_FLAG`].
#[must_use]
pub const fn answer(role: Role, implementation: Implementation) -> Answer {
    match (implementation, role) {
        (Implementation::Go, Role::Controller) => go(GO_CONTROLLER_STDERR),
        (Implementation::Go, Role::Agent) => go(GO_AGENT_STDERR),
        (Implementation::Rust, Role::Controller) => rust(RUST_CONTROLLER_REFUSAL),
        (Implementation::Rust, Role::Agent) => rust(RUST_AGENT_REFUSAL),
    }
}

const fn go(stderr: &'static str) -> Answer {
    Answer {
        exit_code: GO_HELP_EXIT_CODE,
        stdout: Text::Empty,
        stderr: Text::Exact(stderr),
    }
}

const fn rust(stderr: &'static str) -> Answer {
    Answer {
        exit_code: RUST_REFUSAL_EXIT_CODE,
        stdout: Text::Empty,
        stderr: Text::Exact(stderr),
    }
}

/// A checked binary.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Identity {
    /// What it is.
    pub role: Role,
    /// The implementation its answer proved.
    pub implementation: Implementation,
    /// Its sha256, in lowercase hex.
    pub sha256: String,
}

/// What a binary answered.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Reply {
    /// Its exit code; `None` when a signal ended it.
    pub exit_code: Option<i64>,
    /// Its stdout.
    pub stdout: String,
    /// Its stderr.
    pub stderr: String,
}

/// Judges `reply` against the answer `implementation`'s `role` gives, whole: the exit code,
/// stdout and stderr.
///
/// # Errors
///
/// Any other reply, named with what was expected.
pub fn judge(
    role: Role,
    implementation: Implementation,
    path: &Path,
    reply: &Reply,
) -> Result<(), Error> {
    let want = answer(role, implementation);
    if want.matches(reply.exit_code, &reply.stdout, &reply.stderr) {
        return Ok(());
    }
    let status = reply
        .exit_code
        .map_or_else(|| "was killed".to_owned(), |code| format!("exited {code}"));
    let expected = match want.stderr {
        Text::Exact(text) => format!("{text:?}"),
        Text::Empty | Text::Prefix(_) => String::new(),
    };
    Err(Error::new(format!(
        "{} is not the {} {}: {IDENTITY_FLAG} {status} with stdout {} and stderr {}, want exit \
         {} with stderr {expected} and nothing on stdout",
        path.display(),
        implementation.as_str(),
        role.as_str(),
        excerpt(&reply.stdout, Quoting::Debug),
        excerpt(&reply.stderr, Quoting::Debug),
        want.exit_code,
    )))
}

/// Runs `path` with [`IDENTITY_FLAG`] as `role`.
///
/// # Errors
///
/// It could not be started, or did not exit within ten seconds.
pub async fn ask(path: &Path, role: Role) -> Result<Reply, Error> {
    let child = tokio::process::Command::new(path)
        .arg0(role.as_str())
        .arg(IDENTITY_FLAG)
        .env_clear()
        .stdin(Stdio::null())
        .stdout(Stdio::piped())
        .stderr(Stdio::piped())
        .kill_on_drop(true)
        .spawn()
        .map_err(|error| Error::new(format!("run {} {IDENTITY_FLAG}: {error}", path.display())))?;
    let output = tokio::time::timeout(HELP_TIMEOUT, child.wait_with_output())
        .await
        .map_err(|_| {
            Error::new(format!(
                "{} {IDENTITY_FLAG} did not exit within {HELP_TIMEOUT:?}",
                path.display()
            ))
        })?
        .map_err(|error| Error::new(format!("run {} {IDENTITY_FLAG}: {error}", path.display())))?;
    Ok(Reply {
        exit_code: output.status.code().map(i64::from),
        stdout: String::from_utf8_lossy(&output.stdout).into_owned(),
        stderr: String::from_utf8_lossy(&output.stderr).into_owned(),
    })
}

/// The sha256 of the file at `path`, in lowercase hex.
///
/// # Errors
///
/// It could not be read.
pub fn sha256(path: &Path) -> Result<String, Error> {
    let bytes = std::fs::read(path)
        .map_err(|error| Error::new(format!("read {}: {error}", path.display())))?;
    let digest = Sha256::digest(&bytes);
    let mut hex = String::with_capacity(digest.len() * 2);
    for byte in digest {
        let _ = write!(hex, "{byte:02x}");
    }
    Ok(hex)
}

/// Checks that `binary` is the implementation it is expected to be, and returns its sha256 for
/// the run log.
///
/// # Errors
///
/// It is not ([`judge`]), or it could not be run or read.
pub async fn check(binary: &Binary) -> Result<Identity, Error> {
    let reply = ask(&binary.path, binary.role).await?;
    judge(binary.role, binary.implementation, &binary.path, &reply)?;
    Ok(Identity {
        role: binary.role,
        implementation: binary.implementation,
        sha256: sha256(&binary.path)?,
    })
}

#[cfg(test)]
mod tests;
