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

//! `make run` starts binaries of its own (`dist/run/controller` and `dist/run/agent`, whose stamped
//! build `make_build.rs` checks) and never hands them a stamp (`.mk/run.mk`): both binaries refuse
//! an unknown `RUNHOLD_*` variable (difference 13), and the stamps are such variables, so a stamp in
//! the caller's environment would stop the controller at its config load. `make lab-run` hands the
//! agent its config with the long `--config`, the only spelling its CLI takes (difference 2),
//! whatever a caller still sets from the Go days (`AGENT_IMPL`, `CONTROLLER_IMPL`).
//!
//! The facts come from make running the real recipes, with the binaries replaced by probes that
//! record their environment, and the build `make run` would make first left alone (`-o`). A
//! control empties run's `RUN_UNSTAMPED` and requires the probe to see every stamp.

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

/// The stamps, as a caller's environment would carry them.
const CALLER_STAMPS: [(&str, &str); 3] = [
    ("RUNHOLD_VERSION", "v0.0.0-meta"),
    ("RUNHOLD_COMMIT", "000000000000"),
    ("RUNHOLD_DATE", "2026-01-01T00:00:00Z"),
];

/// The `RUNHOLD_*` environment of each binary `make run` started, one list per probe run, with
/// `extra` added to make's arguments and the stamps in make's environment.
fn started_environments(extra: &[&str]) -> Vec<Vec<String>> {
    let scratch = tempfile::tempdir().unwrap_or_else(|error| panic!("scratch dir: {error}"));
    let probe = scratch.path().join("binary.sh");
    script(&probe, r#"env | grep '^RUNHOLD_' > "$PROBE_OUT.$$""#);
    let controller = format!("RUN_CONTROLLER_BINARY={}", probe.display());
    let agent = format!("RUN_AGENT_BINARY={}", probe.display());
    let mut arguments = vec![controller.as_str(), agent.as_str(), "-o", "run-build"];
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

/// Control: without run's `RUN_UNSTAMPED`, the stamps the caller's environment carries all reach
/// the binaries, so the check above can fail.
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

/// What is wrong with the agent's command in a dry run of `make lab-run`: the agent binary must
/// be started with `--config '<the lab's agent.yaml>'`.
fn lab_config_problems(recipe: &str) -> Vec<String> {
    let started: Vec<&str> = recipe
        .lines()
        .filter(|line| !line.starts_with("cp ") && line.contains("/dist/run/agent\""))
        .collect();
    let [line] = started.as_slice() else {
        return vec![format!(
            "the dry run starts the agent {} times, want once:\n{recipe}",
            started.len()
        )];
    };
    let Some((_, arguments)) = line.split_once("/dist/run/agent\"") else {
        return vec![format!("no agent arguments in {line:?}")];
    };
    if arguments.trim_start().starts_with("--config '") && arguments.contains("agent.yaml'") {
        return Vec::new();
    }
    vec![format!(
        "the agent is not started with --config and the lab's agent.yaml: {line}"
    )]
}

/// A dry run of `make lab-run` with `extra`: lab-run's recipe runs make again, which a dry run
/// still does, so the output holds run's recipe as lab-run calls it.
fn lab_run(extra: &[&str]) -> String {
    let scratch = tempfile::tempdir().unwrap_or_else(|error| panic!("scratch dir: {error}"));
    let mut arguments = vec!["-n", "lab-run"];
    arguments.extend_from_slice(extra);
    make(scratch.path(), &arguments, &[])
}

#[test]
fn lab_run_hands_the_agent_its_config_with_the_long_flag() {
    for extra in [&[][..], &["AGENT_IMPL=go", "CONTROLLER_IMPL=go"][..]] {
        let problems = lab_config_problems(&lab_run(extra));
        assert!(problems.is_empty(), "{extra:?}: {}", problems.join("\n"));
    }
}

/// Control: the Go spelling, `-config`, and no config at all are found.
#[test]
fn lab_run_config_rule_refuses_the_go_flag() {
    let recipe = lab_run(&[]);
    for (name, broken) in [
        (
            "the Go flag",
            recipe.replacen("\" --config '", "\" -config '", 1),
        ),
        ("no config", recipe.replacen("\" --config '", "\" '", 1)),
    ] {
        assert_ne!(broken, recipe, "{name}: the control changed nothing");
        assert_eq!(lab_config_problems(&broken).len(), 1, "{name}");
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
