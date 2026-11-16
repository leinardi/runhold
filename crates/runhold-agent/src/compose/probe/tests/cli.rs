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

//! The CLI probe and plugin resolution (`composeprobe_test.go`, `plugin_internal_test.go`).

use std::path::Path;
use std::sync::Mutex;

use runhold_docker::{CallContext, ContextError};

use super::Fixture;
use crate::compose::probe::plugin::{PLUGIN_NAME, probe_cli_in, require_plugin_in};
use crate::compose::probe::{ProbeError, probe_cli, probe_cli_at, require_plugin};

/// What exec reports when the plugin is not installed at all (`errNoComposePlugin`).
const NO_COMPOSE_PLUGIN: &str = r#""compose" is not a docker command"#;

/// A plugin fixture: an executable named as the plugin is, in `dir` (`plugin`).
fn plugin(fixture: &Fixture, dir: &str) -> String {
    fixture.script(&format!("{dir}/{PLUGIN_NAME}"), "#!/bin/sh\n")
}

/// Go: `TestProbeCLIReportsTheVersionOfTheBinaryARefreshWouldRun`
#[tokio::test]
async fn probe_cli_reports_the_version_of_the_binary_a_refresh_would_run() {
    let fixture = Fixture::new();
    let pinned = fixture.script("docker-compose", "#!/bin/sh\n");
    let ran = Mutex::new(String::new());
    let runner = |_: &CallContext, name: &str, args: &[&str]| {
        *ran.lock().expect("lock") = [&[name], args].concat().join(" ");
        Ok(b"2.40.0\n".to_vec())
    };

    let version = probe_cli(&CallContext::new(), &runner, &pinned)
        .await
        .expect("a version");

    assert_eq!(version, "2.40.0");
    // The pinned binary by absolute path and `version --short`, never `docker compose`: plugin
    // resolution would run a binary of someone else's choosing on every heartbeat.
    assert_eq!(
        *ran.lock().expect("lock"),
        format!("{pinned} version --short")
    );
}

/// Go: `TestProbeCLIDoesNotCallATimeoutARefusal`
#[tokio::test]
async fn probe_cli_does_not_call_a_timeout_a_refusal() {
    let fixture = Fixture::new();
    let cx = CallContext::new();
    cx.cancel();
    let runner = |call: &CallContext, _: &str, _: &[&str]| {
        Err(ProbeError::Failed(
            call.err()
                .map(ContextError::text)
                .unwrap_or_default()
                .to_owned(),
        ))
    };

    let error = probe_cli(
        &cx,
        &runner,
        &fixture.script("docker-compose", "#!/bin/sh\n"),
    )
    .await
    .expect_err("a canceled probe");

    assert_eq!(
        error.context_error(),
        Some(ContextError::Canceled),
        "{error}"
    );
    assert!(
        !error.is_refused(),
        "a canceled probe was reported as a refusal: {error}"
    );
}

/// Go: `TestProbeCLIRefusesWhatIsNotAVersion` (its four subtests as rows)
#[tokio::test]
async fn probe_cli_refuses_what_is_not_a_version() {
    let cases: [(&str, &str, Option<&str>); 4] = [
        ("the plugin is not installed", "", Some(NO_COMPOSE_PLUGIN)),
        ("nothing came back", "", None),
        (
            "a usage message came back instead",
            "Usage:  docker compose [OPTIONS]",
            None,
        ),
        ("an answer with no minor version", "v2", None),
    ];
    for (name, output, failure) in cases {
        let fixture = Fixture::new();
        let runner = |_: &CallContext, _: &str, _: &[&str]| match failure {
            Some(text) => Err(ProbeError::Failed(text.to_owned())),
            None => Ok(output.as_bytes().to_vec()),
        };

        let answer = probe_cli(
            &CallContext::new(),
            &runner,
            &fixture.script("docker-compose", "#!/bin/sh\n"),
        )
        .await;

        assert!(
            answer.as_ref().is_err_and(ProbeError::is_refused),
            "{name}: {answer:?}, want a refusal"
        );
    }
}

/// Go: `TestRequirePluginInvokesThePinnedBinaryRatherThanLettingTheCLIChoose`
#[test]
fn require_plugin_invokes_the_pinned_binary_rather_than_letting_the_cli_choose() {
    let fixture = Fixture::new();
    let pinned = fixture.script("docker-compose", "#!/bin/sh\n");

    // A concrete file, never a command name.
    assert_eq!(require_plugin(&pinned).expect("resolved"), pinned);
}

/// Go: `TestProbeCLIAtNeverResolves`
#[tokio::test]
async fn probe_cli_at_never_resolves() {
    // Not executable and not absolute: require_plugin would refuse it outright.
    const GIVEN: &str = "relative/not-a-plugin";
    let ran = Mutex::new(String::new());
    let runner = |_: &CallContext, name: &str, _: &[&str]| {
        name.clone_into(&mut ran.lock().expect("lock"));
        Ok(b"v2.40.0\n".to_vec())
    };

    let version = probe_cli_at(&CallContext::new(), &runner, GIVEN)
        .await
        .expect("a version");

    assert_eq!(*ran.lock().expect("lock"), GIVEN);
    assert_eq!(version, "v2.40.0");
}

/// Go: `TestRequirePluginPrefersThePinnedPathOverEveryFallback`
#[test]
fn require_plugin_prefers_the_pinned_path_over_every_fallback() {
    let fixture = Fixture::new();
    let installed = plugin(&fixture, "installed/cli-plugins");
    let pinned = plugin(&fixture, "pinned");
    let installed_dir = Path::new(&installed).parent().expect("a parent");

    let got = require_plugin_in(&pinned, &[installed_dir.to_str().expect("text")], b"")
        .expect("resolved");

    assert_eq!(got, pinned);
}

/// Go: `TestRequirePluginServesAnAgentThatInstalledComposeElsewhere`
#[test]
fn require_plugin_serves_an_agent_that_installed_compose_elsewhere() {
    let fixture = Fixture::new();
    let installed = plugin(&fixture, "installed/cli-plugins");
    let empty = fixture.dir("empty");

    let got = require_plugin_in(
        &fixture.text("absent/docker-compose"),
        &[&empty, &fixture.text("installed/cli-plugins")],
        b"",
    )
    .expect("resolved");

    assert_eq!(got, installed);
}

/// Go: `TestRequirePluginRefusesRatherThanFallingBackToPluginResolution` (its three subtests as
/// rows). Go empties the process `PATH`; here the agent's `PATH` is given as an empty directory.
#[test]
fn require_plugin_refuses_rather_than_falling_back_to_plugin_resolution() {
    let fixture = Fixture::new();
    let empty_path = fixture.dir("empty-path");
    let non_executable = fixture.file("plain/docker-compose", b"not a binary\n", 0o600);
    let cases = [
        (
            "nothing installed there",
            fixture.text("absent/docker-compose"),
        ),
        ("a directory at the location", fixture.dir("a-directory")),
        ("a file with no execute bit", non_executable),
    ];
    for (name, plugin_path) in cases {
        let empty_dir = fixture.dir(&format!("dirs-{}", name.len()));

        let got = require_plugin_in(&plugin_path, &[&empty_dir], empty_path.as_bytes());

        assert!(
            got.as_ref().is_err_and(ProbeError::is_refused),
            "{name}: {got:?}, want a refusal"
        );
    }
}

/// Go: `TestRequirePluginRefusesAPathWhoseMeaningDependsOnTheWorkingDirectory`
///
/// Go changes the working directory into the fixture so the bare name resolves; the process's
/// working directory is shared by every test here, so the relative path instead climbs from the
/// test's own working directory to the fixture. It resolves to a real executable all the same.
#[test]
fn require_plugin_refuses_a_path_whose_meaning_depends_on_the_working_directory() {
    let fixture = Fixture::new();
    let installed = plugin(&fixture, "dir");
    let cwd = std::env::current_dir().expect("a working directory");
    let climb = "../".repeat(cwd.components().count().saturating_sub(1));
    let relative = format!("{climb}{}", installed.trim_start_matches('/'));
    assert!(Path::new(&relative).is_file(), "{relative} resolves");

    let got = require_plugin_in(&relative, &[], b"");

    assert!(
        got.as_ref().is_err_and(ProbeError::is_refused),
        "{got:?}, want a refusal"
    );
}

/// Go: `TestProbeCLIAnswersForTheSameBinaryARefreshWouldRun`
#[tokio::test]
async fn probe_cli_answers_for_the_same_binary_a_refresh_would_run() {
    let fixture = Fixture::new();
    let called = Mutex::new(false);
    let runner = |_: &CallContext, _: &str, _: &[&str]| {
        *called.lock().expect("lock") = true;
        Ok(b"2.40.0\n".to_vec())
    };

    let got = probe_cli_in(
        &CallContext::new(),
        &runner,
        &fixture.text("absent/docker-compose"),
        &[&fixture.dir("empty")],
        fixture.dir("empty-path").as_bytes(),
    )
    .await;

    assert!(
        got.as_ref().is_err_and(ProbeError::is_refused),
        "{got:?}, want the refusal"
    );
    // Nothing runs: there is no binary this agent is willing to invoke.
    assert!(
        !*called.lock().expect("lock"),
        "the probe ran a command after resolution refused"
    );
}
