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
 */

//! `make build` makes both binaries: web.mk's `build` builds the SPA, then runs
//! `WEB_BUILD_NEXT`, which the Makefile sets to run.mk's `rust-dist-bins`, and that runs
//! make-common's `rust-dist` once for each of `RUST_DIST_BINS`, `controller` and `agent`.
//! Without the setting, web.mk falls through to `rust-dist`, which builds `BIN_NAME` alone, and
//! `make run` would start a stale or missing `dist/agent`.
//!
//! The facts come from make: its database (`make -pn`) for the two settings, and a real run of
//! `make build` with the SPA build left alone (`-o web-build`), cargo replaced by a probe that
//! records each build and writes the binary it was asked for, and the target and dist directories
//! in a scratch directory. Each rule is a function of make's output, with negative controls.

use std::fs;
use std::os::unix::fs::PermissionsExt as _;
use std::path::Path;
use std::process::{Command, Output};

/// The binaries `make build` makes, in order.
const BINARIES: [&str; 2] = ["controller", "agent"];

/// A fixed version, so the stamp each build sees is known.
const VERSION: &str = "v0.0.0-meta";

/// The probe cargo: one line per call, `<binary> RUNHOLD_VERSION=<value>`, then the binary it was
/// asked for, where rust-dist copies it from.
const CARGO_PROBE: &str = r#"#!/bin/sh
bin=
while [ "$#" -gt 0 ]; do
  if [ "$1" = --bin ]; then bin=$2; fi
  shift
done
echo "$bin RUNHOLD_VERSION=${RUNHOLD_VERSION-unset}" >> "$PROBE_LOG"
mkdir -p "$PROBE_TARGET/release"
echo "$bin" > "$PROBE_TARGET/release/$bin"
"#;

/// Runs make in the repository with `arguments`, outside any make that runs this test.
fn make(arguments: &[&str], environment: &[(&str, &Path)]) -> Output {
    let repo = meta::repo();
    Command::new("make")
        .current_dir(repo.path("."))
        .args(["--no-print-directory"])
        .args(arguments)
        .arg(format!("GIT_VERSION={VERSION}"))
        .env_remove("MAKEFLAGS")
        .env_remove("MFLAGS")
        .env_remove("MAKELEVEL")
        .env_remove("MAKEOVERRIDES")
        .env_remove("RUNHOLD_VERSION")
        .envs(environment.iter().copied())
        .output()
        .unwrap_or_else(|error| panic!("run make {arguments:?}: {error}"))
}

fn stdout_of(arguments: &[&str], output: &Output) -> String {
    let stdout = String::from_utf8_lossy(&output.stdout).into_owned();
    assert!(
        output.status.success(),
        "make {arguments:?} failed: {}\n{stdout}\n{}",
        output.status,
        String::from_utf8_lossy(&output.stderr)
    );
    stdout
}

/// The value make's database gives `variable`, or `None` when it has none.
fn variable<'database>(database: &'database str, variable: &str) -> Option<&'database str> {
    database.lines().find_map(|line| {
        let rest = line.strip_prefix(variable)?;
        rest.strip_prefix(" := ")
            .or_else(|| rest.strip_prefix(" = "))
    })
}

/// What is wrong with the two settings: `WEB_BUILD_NEXT` must be `rust-dist-bins` and
/// `RUST_DIST_BINS` exactly [`BINARIES`].
fn setting_problems(database: &str) -> Vec<String> {
    let mut problems = Vec::new();
    let next = variable(database, "WEB_BUILD_NEXT");
    if next != Some("rust-dist-bins") {
        problems.push(format!(
            "WEB_BUILD_NEXT is {next:?}, want rust-dist-bins, which builds every binary"
        ));
    }
    let binaries: Option<Vec<&str>> =
        variable(database, "RUST_DIST_BINS").map(|value| value.split_whitespace().collect());
    if binaries.as_deref() != Some(&BINARIES[..]) {
        problems.push(format!(
            "RUST_DIST_BINS is {binaries:?}, want exactly {BINARIES:?}"
        ));
    }
    problems
}

/// What is wrong with one `make build`: the probe's `log` must hold one build of each binary, in
/// order, each stamped with [`VERSION`], and `dist` must hold each binary that build wrote.
fn build_problems(log: &str, dist: &Path) -> Vec<String> {
    let mut problems = Vec::new();
    let wanted: Vec<String> = BINARIES
        .iter()
        .map(|binary| format!("{binary} RUNHOLD_VERSION={VERSION}"))
        .collect();
    let builds: Vec<&str> = log.lines().collect();
    if builds != wanted {
        problems.push(format!(
            "make build ran the builds {builds:?}, want exactly {wanted:?}"
        ));
    }
    for binary in BINARIES {
        let path = dist.join(binary);
        match fs::read_to_string(&path) {
            Ok(content) if content.trim() == binary => {}
            Ok(content) => problems.push(format!(
                "{} holds {content:?}, not the {binary} build",
                path.display()
            )),
            Err(error) => problems.push(format!("{}: {error}", path.display())),
        }
    }
    problems
}

/// A real `make build` with `extra`, the SPA build left alone and cargo the probe: the probe's
/// log, and the scratch directory holding `dist`.
fn build(extra: &[&str]) -> (String, tempfile::TempDir) {
    let scratch = tempfile::tempdir().unwrap_or_else(|error| panic!("scratch dir: {error}"));
    let cargo = scratch.path().join("cargo.sh");
    fs::write(&cargo, CARGO_PROBE)
        .unwrap_or_else(|error| panic!("write {}: {error}", cargo.display()));
    fs::set_permissions(&cargo, fs::Permissions::from_mode(0o755))
        .unwrap_or_else(|error| panic!("chmod {}: {error}", cargo.display()));
    let log = scratch.path().join("builds.log");
    let target = scratch.path().join("target");
    let settings = [
        format!("CARGO={}", cargo.display()),
        format!("RUST_TARGET_DIR={}", target.display()),
        format!("DIST_DIR={}", scratch.path().join("dist").display()),
    ];
    let mut arguments: Vec<&str> = vec!["-o", "web-build"];
    arguments.extend(settings.iter().map(String::as_str));
    arguments.extend_from_slice(extra);
    arguments.push("build");
    let output = make(
        &arguments,
        &[("PROBE_LOG", &log), ("PROBE_TARGET", &target)],
    );
    stdout_of(&arguments, &output);
    let builds = fs::read_to_string(&log).unwrap_or_default();
    (builds, scratch)
}

fn database() -> String {
    let arguments = ["-pn", "help"];
    stdout_of(&arguments, &make(&arguments, &[]))
}

#[test]
fn build_runs_rust_dist_for_every_binary() {
    let problems = setting_problems(&database());
    assert!(problems.is_empty(), "{}", problems.join("\n"));
}

#[test]
fn make_build_writes_both_binaries_stamped() {
    let (log, scratch) = build(&[]);
    let problems = build_problems(&log, &scratch.path().join("dist"));
    assert!(problems.is_empty(), "{}", problems.join("\n"));
}

/// The controls: web.mk's fallback (`rust-dist`, the controller alone) and a binary dropped from
/// `RUST_DIST_BINS`, in the database and in a real run; an unstamped build; and a dist missing a
/// binary are each found.
#[test]
fn the_build_controls_fail() {
    let database = database();
    for (name, from, to) in [
        (
            "the fallback",
            "\nWEB_BUILD_NEXT := rust-dist-bins\n",
            "\nWEB_BUILD_NEXT := rust-dist\n",
        ),
        (
            "a dropped binary",
            "\nRUST_DIST_BINS := controller agent\n",
            "\nRUST_DIST_BINS := controller\n",
        ),
    ] {
        let broken = database.replacen(from, to, 1);
        assert_ne!(broken, database, "{name}: the database has no {from:?}");
        assert_eq!(setting_problems(&broken).len(), 1, "{name} in the database");
    }
    for (name, extra) in [
        ("the fallback", "WEB_BUILD_NEXT=rust-dist"),
        ("a dropped binary", "RUST_DIST_BINS=controller"),
    ] {
        let (log, scratch) = build(&[extra]);
        assert!(
            !build_problems(&log, &scratch.path().join("dist")).is_empty(),
            "{name} in a real build"
        );
    }
    let (log, scratch) = build(&[]);
    let dist = scratch.path().join("dist");
    let unstamped = log.replace(&format!("={VERSION}"), "=unset");
    assert_eq!(
        build_problems(&unstamped, &dist).len(),
        1,
        "an unstamped build"
    );
    fs::remove_file(dist.join("agent"))
        .unwrap_or_else(|error| panic!("remove dist/agent: {error}"));
    assert_eq!(
        build_problems(&log, &dist).len(),
        1,
        "a dist without the agent"
    );
}
