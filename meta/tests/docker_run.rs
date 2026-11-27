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

//! `make docker-run` starts one controller image and one agent image, and `scripts/docker-run.sh`
//! starts the agent with the long `--config`, the only spelling its CLI takes (difference 2).
//!
//! - docker-run.mk accepts exactly `controller` as the controller image and `agent` or
//!   `agent-compose` as the agent image, checked when the Makefile is read: the value names a make
//!   target and must never reach a recipe as anything else.
//! - The script runs in a scratch repository with a stub `docker` first on `PATH`, which records
//!   every call and answers the ones the script waits on, so no container, network or socket of
//!   the host is touched. A setting left over from the Go days (`DOCKER_RUN_AGENT_IMPL`) changes
//!   nothing, and an invalid input is refused before anything is created.

use std::fs;
use std::os::unix::fs::PermissionsExt;
use std::os::unix::net::UnixListener;
use std::path::{Path, PathBuf};
use std::process::Command;

use repo_meta::scratch::ScratchRepo;

/// The stub `docker`: one tab-separated line of arguments per call, then the answers the script
/// needs to reach its end. Nothing exists yet (both inspects fail), a create prints an id, and a
/// wait returns at once, so the script removes the stack and exits as when a container stops.
const DOCKER_STUB: &str = r#"#!/usr/bin/env bash
{ printf '%s\t' "$@"; printf '\n'; } >>"${DOCKER_STUB_LOG}"
case "$1 ${2-}" in
  "container inspect" | "network inspect") exit 1 ;;
  "create "*) echo stub-container-id ;;
  "wait "*) echo 0 ;;
esac
exit 0
"#;

/// The stub `curl`: the controller's health check answers at once.
const CURL_STUB: &str = "#!/usr/bin/env bash\nexit 0\n";

/// The agent image reference the runs pass; the arguments after it are the agent's own.
const AGENT_IMAGE: &str = "runhold-agent:test";

/// One run of the script: its exit status, its output, and the docker calls it made, in order.
struct Run {
    passed: bool,
    output: String,
    calls: Vec<Vec<String>>,
    identity_dir: String,
    agent_config: String,
}

impl Run {
    /// The arguments of the agent's `docker create`.
    fn agent_create(&self) -> &[String] {
        self.calls
            .iter()
            .find(|call| {
                call.first().is_some_and(|verb| verb == "create")
                    && call.contains(&AGENT_IMAGE.to_owned())
            })
            .unwrap_or_else(|| panic!("no agent create among {:?}\n{}", self.calls, self.output))
    }

    /// What the agent image is started with: the arguments after the image reference.
    fn agent_command(&self) -> Vec<String> {
        let create = self.agent_create();
        let image = create
            .iter()
            .position(|argument| argument == AGENT_IMAGE)
            .unwrap_or_else(|| panic!("no image in {create:?}"));
        create[image + 1..].to_vec()
    }

    fn assert_nothing_created(&self) {
        let created: Vec<&Vec<String>> = self
            .calls
            .iter()
            .filter(|call| call.iter().any(|argument| argument == "create"))
            .collect();
        assert!(
            created.is_empty(),
            "created before refusing: {created:?}\n{}",
            self.output
        );
    }
}

fn executable(path: &Path, content: &str) {
    fs::write(path, content).unwrap_or_else(|error| panic!("write {}: {error}", path.display()));
    fs::set_permissions(path, fs::Permissions::from_mode(0o755))
        .unwrap_or_else(|error| panic!("chmod {}: {error}", path.display()));
}

fn utf8(path: &Path) -> String {
    path.to_str()
        .unwrap_or_else(|| panic!("{} is not UTF-8", path.display()))
        .to_owned()
}

/// Runs the real script in a scratch repository, with an agent config and an identity directory
/// so both bind mounts and the config flag are exercised, and `extra` (`NAME=value` each) added to
/// its environment. The environment is cleared first, so nothing the test process carries (a
/// `DOCKER_RUN_*` of its own) reaches the script.
fn run(extra: &[&str]) -> Run {
    let scratch = ScratchRepo::new();
    let script = meta::repo().read("scripts/docker-run.sh");
    scratch.write("scripts/docker-run.sh", &script);
    scratch.write("lab/agent.yaml", "compose_projects: []\n");
    scratch.write("lab/compose/compose.yaml", "services: {}\n");

    let stubs = scratch.path().join("stubs");
    fs::create_dir(&stubs).unwrap_or_else(|error| panic!("create the stub directory: {error}"));
    executable(&stubs.join("docker"), DOCKER_STUB);
    executable(&stubs.join("curl"), CURL_STUB);

    // The script checks that DOCKER_SOCKET is a socket; this one is never connected to.
    let socket: PathBuf = scratch.path().join("docker.sock");
    let _listener = UnixListener::bind(&socket)
        .unwrap_or_else(|error| panic!("bind {}: {error}", socket.display()));

    let log = scratch.path().join("docker-calls.log");
    let identity_dir = utf8(&scratch.path().join("lab"));
    let agent_config = utf8(&scratch.path().join("lab/agent.yaml"));
    let path = format!(
        "{}:{}",
        utf8(&stubs),
        std::env::var("PATH").unwrap_or_else(|error| panic!("PATH: {error}"))
    );

    let mut arguments: Vec<String> = vec![
        "-i".to_owned(),
        format!("PATH={path}"),
        format!("DOCKER_STUB_LOG={}", utf8(&log)),
        "DOCKER_RUN_CONTROLLER_REF=runhold-controller:test".to_owned(),
        format!("DOCKER_RUN_AGENT_REF={AGENT_IMAGE}"),
        format!("DOCKER_SOCKET={}", utf8(&socket)),
        format!("DOCKER_RUN_IDENTITY_DIR={identity_dir}"),
        format!("DOCKER_RUN_AGENT_CONFIG={agent_config}"),
    ];
    arguments.extend(extra.iter().map(|setting| (*setting).to_owned()));
    arguments.extend(["bash".to_owned(), "scripts/docker-run.sh".to_owned()]);
    let arguments: Vec<&str> = arguments.iter().map(String::as_str).collect();
    let (passed, output) = scratch.run(Path::new("env"), &arguments);

    let calls = match fs::read_to_string(&log) {
        Ok(text) => text
            .lines()
            .map(|line| {
                line.strip_suffix('\t')
                    .unwrap_or(line)
                    .split('\t')
                    .map(str::to_owned)
                    .collect()
            })
            .collect(),
        Err(error) if error.kind() == std::io::ErrorKind::NotFound => Vec::new(),
        Err(error) => panic!("read the docker call log: {error}"),
    };
    Run {
        passed,
        output,
        calls,
        identity_dir,
        agent_config,
    }
}

/// A run that reached its end: the stack was created, both containers "exited", and the script
/// removed what it made.
fn completed(extra: &[&str]) -> Run {
    let run = run(extra);
    assert!(
        run.output.contains("the stack has been removed"),
        "the run with {extra:?} did not reach its end\n{}",
        run.output
    );
    run
}

/// The agent gets `--config <path>`; its CLI refuses `-config`.
#[test]
fn the_agent_gets_the_long_config_flag() {
    let run = completed(&[]);
    assert_eq!(run.agent_command(), ["--config", run.agent_config.as_str()]);
}

/// The agent's create with the run's own scratch paths masked, so two runs compare.
fn masked(run: &Run) -> Vec<String> {
    let scratch = utf8(
        Path::new(&run.identity_dir)
            .parent()
            .unwrap_or_else(|| panic!("{} has no parent", run.identity_dir)),
    );
    run.agent_create()
        .iter()
        .map(|argument| argument.replace(&scratch, "<scratch>"))
        .collect()
}

/// A `DOCKER_RUN_AGENT_IMPL` left in the environment changes nothing: the script no longer reads
/// it, so it cannot hand the agent Go's `-config`.
#[test]
fn a_leftover_implementation_setting_changes_nothing() {
    let plain = completed(&[]);
    for leftover in ["DOCKER_RUN_AGENT_IMPL=go", "DOCKER_RUN_AGENT_IMPL=java"] {
        let run = completed(&[leftover]);
        assert_eq!(
            run.agent_command(),
            ["--config", run.agent_config.as_str()],
            "{leftover}"
        );
        assert_eq!(
            masked(&run),
            masked(&plain),
            "{leftover}: another agent create"
        );
    }
}

/// The control of the refusal path: an invalid port is refused before docker is called at all, so
/// `assert_nothing_created` sees a run that stopped where the script validates.
#[test]
fn an_invalid_port_is_refused_before_anything_is_created() {
    for port in ["0", "65536", "http"] {
        let run = run(&[&format!("CONTROLLER_PORT={port}")]);
        assert!(
            !run.passed,
            "the port {port:?} was accepted\n{}",
            run.output
        );
        assert!(
            run.output.contains("CONTROLLER_PORT must be a port number"),
            "{port:?}: the refusal does not name the variable\n{}",
            run.output
        );
        run.assert_nothing_created();
        assert!(
            run.calls.is_empty(),
            "{port:?}: docker was called: {:?}",
            run.calls
        );
    }
}

/// The identity directory and the agent config are bound read-only at their own absolute paths.
#[test]
fn the_same_path_bind_mounts_are_read_only() {
    let run = completed(&[]);
    let create = run.agent_create();
    for mount in [
        format!("{0}:{0}:ro", run.identity_dir),
        format!("{0}:{0}:ro", run.agent_config),
    ] {
        let bound = create
            .windows(2)
            .any(|pair| pair[0] == "-v" && pair[1] == mount);
        assert!(bound, "no -v {mount} in {create:?}");
    }
}

/// Whether make reads the Makefile with `setting`, and its stderr: docker-run.mk's image checks
/// run when the Makefile is read, whatever the goal, so a dry run of `help` is enough.
fn reads_with(setting: &str) -> (bool, String) {
    let output = Command::new("make")
        .current_dir(meta::repo().path("."))
        .args(["--no-print-directory", "-n", "help", setting])
        .env_remove("MAKEFLAGS")
        .env_remove("MFLAGS")
        .env_remove("MAKELEVEL")
        .env_remove("MAKEOVERRIDES")
        .output()
        .unwrap_or_else(|error| panic!("run make with {setting}: {error}"));
    (
        output.status.success(),
        String::from_utf8_lossy(&output.stderr).into_owned(),
    )
}

/// docker-run.mk takes the one controller image and the two agent images, and refuses the Rust
/// port's former names, a list and an empty value, each with the variable's own error.
#[test]
fn docker_run_takes_exactly_the_three_images() {
    for setting in [
        "DOCKER_RUN_CONTROLLER_IMAGE=controller",
        "DOCKER_RUN_AGENT_IMAGE=agent",
        "DOCKER_RUN_AGENT_IMAGE=agent-compose",
    ] {
        let (read, stderr) = reads_with(setting);
        assert!(read, "{setting} is refused: {stderr}");
    }
    for (variable, value) in [
        ("DOCKER_RUN_CONTROLLER_IMAGE", "rust-controller"),
        ("DOCKER_RUN_CONTROLLER_IMAGE", "agent"),
        ("DOCKER_RUN_CONTROLLER_IMAGE", ""),
        ("DOCKER_RUN_AGENT_IMAGE", "rust-agent"),
        ("DOCKER_RUN_AGENT_IMAGE", "rust-agent-compose"),
        ("DOCKER_RUN_AGENT_IMAGE", "agent agent-compose"),
        ("DOCKER_RUN_AGENT_IMAGE", "controller"),
    ] {
        let (read, stderr) = reads_with(&format!("{variable}={value}"));
        assert!(!read, "{variable}={value:?} is accepted");
        assert!(
            stderr.contains(&format!("{variable} must be exactly")),
            "{variable}={value:?}: refused, but not by its check: {stderr}"
        );
    }
}
