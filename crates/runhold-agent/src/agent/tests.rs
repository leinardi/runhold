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

use std::ffi::OsString;
use std::process::ExitCode;

use runhold_docker::EngineInfo;
use runhold_protocol::wire::PROTOCOL_VERSION;

use super::{build_hello, prepare};
use crate::buildinfo;

/// What `prepare` answered and wrote.
fn prepared(args: &[&str], environment: &[(&str, &str)]) -> (Option<ExitCode>, String, String) {
    let environment: Vec<(String, String)> = environment
        .iter()
        .map(|(name, value)| ((*name).to_owned(), (*value).to_owned()))
        .collect();
    let (mut stdout, mut stderr) = (Vec::new(), Vec::new());
    let code = prepare(
        args.iter().map(OsString::from),
        &environment,
        &mut stdout,
        &mut stderr,
    )
    .err();
    (
        code,
        String::from_utf8(stdout).expect("UTF-8"),
        String::from_utf8(stderr).expect("UTF-8"),
    )
}

/// A help request prints the usage on stdout and exits 0.
#[test]
fn help_exits_zero_with_the_usage_on_stdout() {
    let (code, stdout, stderr) = prepared(&["--help"], &[]);
    assert_eq!(code, Some(ExitCode::SUCCESS));
    assert!(stdout.contains("--config <PATH>"), "{stdout}");
    assert!(stderr.is_empty(), "{stderr}");
}

/// A version request prints `agent <version>` on stdout and exits 0 before any configuration
/// is read: an environment and a config file that cannot load change nothing (difference 37).
#[test]
fn version_exits_zero_with_the_version_on_stdout() {
    let want = format!("agent {}\n", buildinfo::version());
    for line in [
        &["--version"][..],
        &["--version", "--config", "/nonexistent/agent.yaml"],
    ] {
        let (code, stdout, stderr) = prepared(line, &[("RUNHOLD_NOT_A_KEY", "x")]);
        assert_eq!(code, Some(ExitCode::SUCCESS), "{line:?}: {stderr}");
        assert_eq!(stdout, want, "{line:?}");
        assert!(stderr.is_empty(), "{line:?}: {stderr}");
    }
}

/// The single-dash `-help` the identity check sends is refused with exit 2 and the exact text
/// the harness expects of the Rust agent (`testenv::identity::RUST_AGENT_REFUSAL`).
#[test]
fn single_dash_help_is_refused_with_exit_two() {
    let (code, stdout, stderr) = prepared(&["-help"], &[]);
    assert_eq!(code, Some(ExitCode::from(2)));
    assert!(stdout.is_empty(), "{stdout}");
    assert_eq!(
        stderr,
        "agent: -help is not an option; write it as --help\nUsage: agent [OPTIONS]\n"
    );
}

/// A configuration that cannot run exits 1 and names the problem on stderr (finding 219).
#[test]
fn a_config_that_cannot_run_exits_one() {
    let (code, _, stderr) = prepared(&["--config", "/nonexistent/agent.yaml"], &[]);
    assert_eq!(code, Some(ExitCode::FAILURE));
    assert!(stderr.starts_with("agent: load config: "), "{stderr}");
}

/// Go: `TestBuildHelloReportsTheBuild`: with or without a reachable engine.
#[test]
fn build_hello_reports_the_build() {
    let with_engine = build_hello(
        &Ok(EngineInfo {
            hostname: "castor".to_owned(),
            ..EngineInfo::default()
        }),
        || unreachable!("the engine named the host"),
    );
    let without_engine = build_hello(&Err("no engine".to_owned()), || "pollux".to_owned());
    for hello in [&with_engine, &without_engine] {
        assert_eq!(hello.version, buildinfo::version());
        assert_eq!(hello.protocol_version, PROTOCOL_VERSION);
    }
    assert_eq!(
        (with_engine.hostname.as_str(), with_engine.docker_available),
        ("castor", true)
    );
    assert_eq!(
        (
            without_engine.hostname.as_str(),
            without_engine.docker_error.as_str(),
            without_engine.swarm_role.as_str(),
            without_engine.docker_available,
        ),
        ("pollux", "no engine", "none", false)
    );
}

/// The Docker config directory is resolved as the Docker CLI resolves it: `DOCKER_CONFIG`, then
/// `$HOME/.docker` (cleaned, as `filepath.Join`), then none; an empty variable counts as unset.
#[test]
fn docker_config_dir_follows_the_cli() {
    use std::ffi::OsString;

    use super::docker_config_dir;

    let lookup = |config: &'static str, home: &'static str| {
        move |name: &str| {
            let value = match name {
                "DOCKER_CONFIG" => config,
                "HOME" => home,
                _ => "",
            };
            Some(OsString::from(value))
        }
    };
    assert_eq!(
        docker_config_dir(lookup("/etc/docker-cfg", "/root")),
        "/etc/docker-cfg"
    );
    assert_eq!(
        docker_config_dir(lookup("", "/home/op/")),
        "/home/op/.docker"
    );
    assert_eq!(docker_config_dir(lookup("", "")), "");
}
