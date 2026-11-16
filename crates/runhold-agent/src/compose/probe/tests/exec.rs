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

//! The real runner (`composeprobe_test.go`'s `ExecRunner` tests).

use std::path::Path;

use runhold_docker::CallContext;

use super::{Fixture, spawning};
use crate::compose::probe::{ExecRunner, ProbeError, Runner as _};

/// Go: `TestExecRunnerWithholdsTheOperatorsDockerConfigFromTheChild`
///
/// Go sets `DOCKER_CONFIG` and `HOME` in its own environment first; setting a variable is
/// `unsafe` in Rust 2024 and this crate forbids `unsafe`, so the test relies on the `HOME` every
/// test run has and checks that the child gets neither.
#[tokio::test]
async fn exec_runner_withholds_the_operators_docker_config_from_the_child() {
    let _spawning = spawning().await;
    let fixture = Fixture::new();
    let script = fixture.script(
        "runhold-env-fixture",
        "#!/bin/sh\nprintf 'DOCKER_CONFIG=[%s] HOME=[%s] PATH=[%s]' \"$DOCKER_CONFIG\" \"$HOME\" \
         \"$PATH\"\n",
    );
    let home = std::env::var("HOME").unwrap_or_default();

    let out = ExecRunner::new()
        .run(&CallContext::new(), &script, &[])
        .await
        .expect("the fixture runs");
    let out = String::from_utf8(out).expect("text");

    assert!(
        out.contains("DOCKER_CONFIG=[] HOME=[]"),
        "child environment {out:?} carries the operator's Docker config"
    );
    // HOME is withheld for the same reason: the CLI looks there when DOCKER_CONFIG is unset.
    assert!(
        home.is_empty() || !out.contains(&format!("[{home}]")),
        "child environment {out:?} leaked a config location"
    );
}

/// Go: `TestExecRunnerFindsACLIOutsideTheStandardDirectories`
#[tokio::test]
async fn exec_runner_finds_a_cli_outside_the_standard_directories() {
    let _spawning = spawning().await;
    let fixture = Fixture::new();
    let script = fixture.script("runhold-elsewhere-fixture", "#!/bin/sh\nprintf 2.40.0\n");
    let path = Path::new(&script);
    let dir = path.parent().expect("a parent").to_str().expect("text");
    let inherited = format!("{dir}:{}", std::env::var("PATH").unwrap_or_default());
    let name = path.file_name().expect("a name").to_str().expect("text");

    let out = ExecRunner::with_inherited_path(inherited)
        .run(&CallContext::new(), name, &[])
        .await
        .expect("the fixture runs");

    assert_eq!(out, b"2.40.0");
}

/// Go: `TestExecRunnerRefusesACommandNothingCanResolve`
#[tokio::test]
async fn exec_runner_refuses_a_command_nothing_can_resolve() {
    let answer = ExecRunner::new()
        .run(&CallContext::new(), "runhold-no-such-command", &[])
        .await;

    assert!(
        answer.as_ref().is_err_and(ProbeError::is_refused),
        "{answer:?}, want a refusal"
    );
}
