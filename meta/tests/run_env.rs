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

//! `make run` stamps the Rust builds it starts and never the binaries themselves
//! (`.mk/run.mk`): both binaries refuse an unknown `RUNHOLD_*` variable (difference 13), and
//! the stamps are such variables, so the stamp run.mk exports to the whole invocation stopped the
//! Rust controller at its config load until run's recipe removed the stamps from the binaries'
//! environment.
//!
//! The facts come from make running the real recipes, with the binaries and cargo replaced by
//! probes that record their environment, and the builds `make run` would make first left alone
//! (`-o`). A control empties run's `RUN_UNSTAMPED` and requires the probe to see every stamp.

use std::fs;
use std::os::unix::fs::PermissionsExt as _;
use std::path::Path;
use std::process::Command;

/// The stamp variables a Rust build reads (`RUST_STAMP_PREFIX := RUNHOLD`).
const STAMPS: [&str; 3] = ["RUNHOLD_VERSION", "RUNHOLD_COMMIT", "RUNHOLD_DATE"];

/// A fixed version, so the stamp the builds see is known.
const VERSION: &str = "GIT_VERSION=v0.0.0-meta";

/// Writes an executable `sh` script at `path`.
fn script(path: &Path, body: &str) {
    fs::write(path, format!("#!/bin/sh\n{body}\n"))
        .unwrap_or_else(|error| panic!("write {}: {error}", path.display()));
    fs::set_permissions(path, fs::Permissions::from_mode(0o755))
        .unwrap_or_else(|error| panic!("chmod {}: {error}", path.display()));
}

/// Runs make in the repository with `arguments`, outside any make that runs this test, under
/// `TMPDIR=scratch` (run's recipe makes its data directories there) and with `PROBE_OUT`
/// naming where the probes write. Returns make's stdout.
fn make(scratch: &Path, arguments: &[&str], environment: &[(&str, &str)]) -> String {
    let repo = meta::repo();
    let output = Command::new("make")
        .current_dir(repo.path("."))
        .args(["--no-print-directory"])
        .args(arguments)
        .arg(VERSION)
        .env_remove("MAKEFLAGS")
        .env_remove("MFLAGS")
        .env_remove("MAKELEVEL")
        .env_remove("MAKEOVERRIDES")
        .env("TMPDIR", scratch)
        .env("PROBE_OUT", scratch.join("probe"))
        .envs(environment.iter().copied())
        .output()
        .unwrap_or_else(|error| panic!("run make {arguments:?}: {error}"));
    let stdout = String::from_utf8_lossy(&output.stdout).into_owned();
    assert!(
        output.status.success(),
        "make {arguments:?} failed: {}\n{stdout}\n{}",
        output.status,
        String::from_utf8_lossy(&output.stderr)
    );
    stdout
}

/// The commit and date stamps, as a caller's environment (or rust.mk's prefix) would carry them.
const CALLER_STAMPS: [(&str, &str); 2] = [
    ("RUNHOLD_COMMIT", "000000000000"),
    ("RUNHOLD_DATE", "2026-01-01T00:00:00Z"),
];

/// The `RUNHOLD_*` environment of each binary `make run` started, one list per probe run, with
/// `extra` added to make's arguments and the commit and date stamps in make's environment.
fn started_environments(extra: &[&str]) -> Vec<Vec<String>> {
    let scratch = tempfile::tempdir().unwrap_or_else(|error| panic!("scratch dir: {error}"));
    let probe = scratch.path().join("binary.sh");
    script(&probe, r#"env | grep '^RUNHOLD_' > "$PROBE_OUT.$$""#);
    let controller = format!("RUN_CONTROLLER_BINARY={}", probe.display());
    let agent = format!("RUN_AGENT_BINARY={}", probe.display());
    let mut arguments = vec![
        "CONTROLLER_IMPL=rust",
        "AGENT_IMPL=rust",
        controller.as_str(),
        agent.as_str(),
        "-o",
        "build",
        "-o",
        "rust-test-controller-build",
        "-o",
        "rust-test-agent-build",
    ];
    arguments.extend_from_slice(extra);
    arguments.push("run");
    make(scratch.path(), &arguments, &CALLER_STAMPS);
    let mut found: Vec<Vec<String>> = fs::read_dir(scratch.path())
        .unwrap_or_else(|error| panic!("read the scratch dir: {error}"))
        .filter_map(|entry| {
            let path = entry.ok()?.path();
            let name = path.file_name()?.to_str()?.to_owned();
            name.starts_with("probe.").then_some(path)
        })
        .map(|path| {
            fs::read_to_string(&path)
                .unwrap_or_else(|error| panic!("read {}: {error}", path.display()))
                .lines()
                .map(str::to_owned)
                .collect()
        })
        .collect();
    found.sort();
    found
}

/// The stamp variables in `environment`.
fn stamps_in(environment: &[String]) -> Vec<&str> {
    environment
        .iter()
        .map(String::as_str)
        .filter(|line| {
            STAMPS
                .iter()
                .any(|stamp| line.starts_with(&format!("{stamp}=")))
        })
        .collect()
}

#[test]
fn run_starts_both_binaries_without_the_stamps() {
    let environments = started_environments(&[]);
    assert_eq!(
        environments.len(),
        2,
        "both binaries started: {environments:?}"
    );
    for environment in &environments {
        assert!(
            environment
                .iter()
                .any(|line| line.starts_with("RUNHOLD_LOG__LEVEL=")),
            "the probe saw run's own settings: {environment:?}"
        );
        assert_eq!(
            stamps_in(environment),
            Vec::<&str>::new(),
            "{environment:?}"
        );
    }
}

/// Control: without run's `RUN_UNSTAMPED`, the stamp run.mk exports and the ones the caller's
/// environment carries all reach the binaries, so the check above can fail.
#[test]
fn run_without_its_strip_passes_every_stamp_to_the_binaries() {
    let environments = started_environments(&["RUN_UNSTAMPED="]);
    assert_eq!(
        environments.len(),
        2,
        "both binaries started: {environments:?}"
    );
    for environment in &environments {
        let mut stamps = stamps_in(environment);
        stamps.sort_unstable();
        assert_eq!(
            stamps,
            [
                "RUNHOLD_COMMIT=000000000000",
                "RUNHOLD_DATE=2026-01-01T00:00:00Z",
                "RUNHOLD_VERSION=v0.0.0-meta"
            ],
            "{environment:?}"
        );
    }
}

/// What the probe cargo saw for each build of `targets`, with `settings` added.
fn build_stamps(settings: &[&str], targets: &[&str]) -> String {
    let scratch = tempfile::tempdir().unwrap_or_else(|error| panic!("scratch dir: {error}"));
    let cargo = scratch.path().join("cargo.sh");
    script(
        &cargo,
        r#"echo "cargo $* RUNHOLD_VERSION=${RUNHOLD_VERSION-unset}""#,
    );
    let cargo_setting = format!("CARGO={}", cargo.display());
    let mut arguments: Vec<&str> = settings.to_vec();
    arguments.extend([cargo_setting.as_str(), "-o", "web-build"]);
    arguments.extend_from_slice(targets);
    make(scratch.path(), &arguments, &[])
}

#[test]
fn run_stamps_the_rust_builds_it_starts() {
    let builds = build_stamps(
        &["CONTROLLER_IMPL=rust", "AGENT_IMPL=rust"],
        &["rust-test-controller-build", "rust-test-agent-build"],
    );
    for package in ["runhold-controller", "runhold-agent"] {
        assert!(
            builds.contains(&format!(
                "cargo build --locked --release -p {package} RUNHOLD_VERSION=v0.0.0-meta"
            )),
            "{package} is not stamped: {builds}"
        );
    }
}

/// Only a Rust binary make run starts is stamped, so the integration suites' unstamped builds
/// are not rebuilt by a run with the Go binaries.
#[test]
fn run_leaves_the_builds_unstamped_without_a_rust_binary() {
    let builds = build_stamps(
        &[],
        &["rust-test-controller-build", "rust-test-agent-build"],
    );
    for package in ["runhold-controller", "runhold-agent"] {
        assert!(
            builds.contains(&format!(
                "cargo build --locked --release -p {package} RUNHOLD_VERSION=unset"
            )),
            "{package} is stamped: {builds}"
        );
    }
}

/// make-common's `rust-run` compiles the stamps in and, with `RUST_RUN_UNSTAMPED`, starts its
/// binary through a runner that removes them from its environment.
#[test]
fn rust_run_starts_its_binary_unstamped() {
    let scratch = tempfile::tempdir().unwrap_or_else(|error| panic!("scratch dir: {error}"));
    let recipe = make(scratch.path(), &["-n", "rust-run"], &[]);
    let runner = format!("env -u {}", STAMPS.join(" -u "));
    assert!(
        recipe.contains(&runner),
        "rust-run has no unstamping runner:\n{recipe}"
    );
    for stamp in STAMPS {
        assert!(
            recipe.contains(&format!("{stamp}=")),
            "rust-run does not stamp {stamp}:\n{recipe}"
        );
    }
}

/// Control: with `RUST_RUN_UNSTAMPED` empty, `rust-run` sets no runner, so the check above would
/// see a Makefile that dropped the setting.
#[test]
fn rust_run_without_the_setting_keeps_the_stamps() {
    let scratch = tempfile::tempdir().unwrap_or_else(|error| panic!("scratch dir: {error}"));
    let recipe = make(
        scratch.path(),
        &["-n", "rust-run", "RUST_RUN_UNSTAMPED="],
        &[],
    );
    assert!(
        !recipe.contains("env -u RUNHOLD_VERSION"),
        "a runner without the setting:\n{recipe}"
    );
}
