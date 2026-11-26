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

//! The workflows, as M6 phase 9 writes them (docs/rust-port.md, M6 decisions 5 to 8), the Rust
//! side of Go's `test/toolchain` checks plus the CI aggregator's:
//!
//! - `ci-result` needs every other job of `ci.yaml`, and every hook `pre-commit-all` skips
//!   is run by a job it needs (rust-common's `repo_meta::ci::CiGates`);
//! - every action and reusable workflow from another repository is pinned by a full commit SHA;
//! - `ShellCheck`, golangci-lint and the Go line are one value each, as Go's `pins_test.go` holds
//!   them while the Go jobs exist;
//! - every job that runs `make audit-deps` installs what it needs (Go, Node, Rust and cargo-deny);
//! - the rust job's sqlx-cli is the sqlx release `Cargo.lock` resolves;
//! - `release.yaml` and the rehearsal drive the same `scripts/release-images.sh` steps, in the
//!   release's order, and the script refuses each step run before the one it needs;
//! - `release.yaml` starts its job-local registries before any of those steps, and reads the
//!   script's `final` in its own assignment, so a failing final fails its step.
//!
//! Each rule is a function of the parsed text, so each also runs on a copy built to break it.

use std::collections::BTreeMap;
use std::fs;
use std::os::unix::fs::PermissionsExt;
use std::path::Path;
use std::process::Command;

use repo_meta::ci::CiGates;
use repo_meta::toolchain::{self, PinSource, PinValue};
use repo_meta::yaml::{self, ActionStep, Job, Value};
use repo_meta::{Problem, report};

const CI: &str = ".github/workflows/ci.yaml";
const RELEASE: &str = ".github/workflows/release.yaml";
const PRE_COMMIT: &str = ".pre-commit-config.yaml";
const RELEASE_IMAGES: &str = "scripts/release-images.sh";
const REHEARSAL: &str = "scripts/release-rehearsal.sh";

/// The hooks `pre-commit-all` skips, each with the job that runs it instead.
const SKIPPED_HOOK_RUNNERS: &[(&str, &str)] = &[
    ("go-test-product", "go-test"),
    ("meta-tests", "repo-gates"),
    ("audit-deps-go", "audit"),
    ("audit-deps-web", "audit"),
    ("sqlc-generate", "go-build"),
    ("api-types-generate", "web"),
    ("web-eslint", "web"),
    ("web-typecheck", "web"),
    ("web-test", "web"),
    ("cargo-test", "rust"),
    ("cargo-deny", "rust"),
    ("cargo-deny-shipped", "rust"),
    ("rust-meta-tests", "rust"),
    ("sqlx-prepare-check", "rust"),
];

/// Runhold's `ci-result` needs the review-comment jobs too, so nothing is annotation-only.
const GATES: CiGates<'static> = CiGates {
    result_job: "ci-result",
    pre_commit_job: "pre-commit-all",
    annotate_only: &[],
    skipped_hook_runners: SKIPPED_HOOK_RUNNERS,
};

/// The packaging steps, in the order the release runs them.
const RELEASE_STEPS: [&str; 8] = [
    "mode",
    "build",
    "scan",
    "git-tag",
    "copy",
    "verify",
    "attest-sign",
    "tag",
];

fn read(file: &str) -> String {
    meta::repo().read(file)
}

fn parse(file: &str, content: &str) -> Value {
    yaml::parse(file, content).unwrap_or_else(|problem| panic!("{problem}"))
}

fn ci_jobs() -> BTreeMap<String, Job> {
    yaml::jobs(&parse(CI, &read(CI)))
}

fn hooks() -> Vec<(String, Value)> {
    yaml::pre_commit_hooks(PRE_COMMIT, &parse(PRE_COMMIT, &read(PRE_COMMIT)))
        .unwrap_or_else(|problem| panic!("{problem}"))
}

/// Every YAML file under `.github` with its parsed document.
fn github_documents() -> Vec<(String, Value)> {
    let repo = meta::repo();
    let files = repo.files_under(".github", &[".yaml", ".yml"]);
    assert!(
        !files.is_empty(),
        "no YAML under .github; the checks would read nothing"
    );
    files
        .into_iter()
        .map(|file| {
            let document = parse(&file, &repo.read(&file));
            (file, document)
        })
        .collect()
}

fn github_steps() -> Vec<ActionStep> {
    github_documents()
        .iter()
        .flat_map(|(file, document)| yaml::action_steps(file, document))
        .collect()
}

/// Each step's `uses:` that is neither local nor pinned by a full commit SHA, as `file: uses`.
fn unpinned(steps: &[ActionStep]) -> Vec<String> {
    let sha = repo_meta::pattern(r"^[0-9a-f]{40}$");
    steps
        .iter()
        .filter(|step| !step.action.starts_with("./") && !sha.is_match(&step.reference))
        .map(|step| format!("{}: {}@{}", step.file, step.action, step.reference))
        .collect()
}

/// The values of input `input` of every step using `action`, and a problem per step without it.
fn input_values(steps: &[ActionStep], action: &str, input: &str) -> (Vec<PinValue>, Vec<Problem>) {
    let mut values = Vec::new();
    let mut problems = Vec::new();
    for step in steps.iter().filter(|step| step.action == action) {
        match step.with.get(input) {
            Some(value) if !value.is_empty() => values.push(PinValue::new(value, &step.file)),
            _ => problems.push(Problem::at(
                step.file.clone(),
                format!("{action} must name its {input}"),
            )),
        }
    }
    (values, problems)
}

#[test]
fn ci_result_needs_every_job() {
    let problems = GATES.result_problems(&ci_jobs());
    assert!(problems.is_empty(), "{}", report(&problems));
}

#[test]
fn every_skipped_hook_runs_in_a_needed_job() {
    let problems = GATES.skip_problems(&ci_jobs(), &hooks());
    assert!(problems.is_empty(), "{}", report(&problems));
}

/// The controls: a job `ci-result` does not need, the rust job dropped from its needs, and a
/// skipped hook no job is recorded to run are each found.
#[test]
fn the_gate_controls_fail() {
    let jobs = ci_jobs();
    let mut extra = jobs.clone();
    extra.insert("unneeded".to_owned(), Job::default());
    assert_eq!(
        GATES.result_problems(&extra).len(),
        1,
        "a job ci-result does not need"
    );
    let mut dropped = jobs.clone();
    dropped
        .get_mut("ci-result")
        .expect("ci.yaml has ci-result")
        .needs
        .retain(|need| need != "rust");
    assert!(
        !GATES.result_problems(&dropped).is_empty(),
        "ci-result without the rust job"
    );
    assert!(
        !GATES.skip_problems(&dropped, &hooks()).is_empty(),
        "cargo-test skipped while the rust job is not needed"
    );
    let unrecorded = CiGates {
        skipped_hook_runners: &SKIPPED_HOOK_RUNNERS[1..],
        ..GATES
    };
    assert_eq!(
        unrecorded.skip_problems(&jobs, &hooks()).len(),
        1,
        "go-test-product skipped with no job recorded to run it"
    );
}

#[test]
fn actions_are_pinned_by_sha() {
    let steps = github_steps();
    assert!(!steps.is_empty(), "no step under .github uses an action");
    let found = unpinned(&steps);
    assert!(
        found.is_empty(),
        "not pinned by a full commit SHA:\n{}",
        found.join("\n")
    );
}

#[test]
fn the_pin_control_fails() {
    let sample = parse(
        "sample.yaml",
        "jobs:\n  a:\n    steps:\n      - uses: actions/checkout@v7\n      - uses: actions/checkout@0123456\n      - uses: actions/checkout@0123456789abcdef0123456789abcdef01234567\n      - uses: ./.github/workflows/web.yaml\n",
    );
    let found = unpinned(&yaml::action_steps("sample.yaml", &sample));
    assert_eq!(
        found.len(),
        2,
        "a tag and a short SHA, and nothing else: {found:?}"
    );
}

/// `ShellCheck`: every setup-shellcheck step names the release the shellcheck-py hook wraps.
fn shellcheck_problems(steps: &[ActionStep], pre_commit: &str) -> Vec<Problem> {
    let (values, mut problems) = input_values(
        steps,
        "leinardi/gh-composite-actions/setup-shellcheck",
        "version",
    );
    if values.is_empty() {
        problems.push(Problem::new(
            "no step sets up ShellCheck; the check would compare nothing",
        ));
    }
    problems.extend(toolchain::one_value(
        "ShellCheck",
        &[PinSource::new(
            PRE_COMMIT,
            pre_commit,
            r"repo: https://github\.com/shellcheck-py/shellcheck-py\s+rev:\s*(v\d+\.\d+\.\d+)",
        )],
        &values,
    ));
    problems
}

/// golangci-lint: every golangci-lint-action step, the pre-commit hook and verify.mk's install.
fn golangci_lint_problems(steps: &[ActionStep], pre_commit: &str, verify: &str) -> Vec<Problem> {
    let (values, mut problems) = input_values(steps, "golangci/golangci-lint-action", "version");
    problems.extend(toolchain::one_value(
        "golangci-lint",
        &[
            PinSource::new(
                PRE_COMMIT,
                pre_commit,
                r"repo: https://github\.com/golangci/golangci-lint\s+rev:\s*(v[\d.]+)",
            ),
            PinSource::new(
                ".mk/verify.mk",
                verify,
                r"GOLANGCI_LINT_VERSION \?= (v[\d.]+)",
            ),
        ],
        &values,
    ));
    problems
}

/// The Go line: `.go-version`, the go directive and the Go Dockerfiles' builder are one value,
/// and every setup-go step reads `.go-version`.
fn go_line_problems(steps: &[ActionStep], files: &[(&str, String)]) -> Vec<Problem> {
    let mut sources = Vec::new();
    for (file, content) in files {
        let pattern = match *file {
            ".go-version" => r"^(\d+\.\d+)\s*$",
            "go.mod" => r"(?m)^go (\d+\.\d+)(?:\.\d+)?$",
            _ => r"dhi\.io/golang:(\d+\.\d+)-",
        };
        sources.push(PinSource::new(file, content, pattern));
    }
    let mut problems = toolchain::one_value("Go line", &sources, &[]);
    for step in steps
        .iter()
        .filter(|step| step.action == "actions/setup-go")
    {
        if step.with.get("go-version-file").map(String::as_str) != Some(".go-version")
            || step.with.contains_key("go-version")
        {
            problems.push(Problem::at(
                step.file.clone(),
                "setup-go must read go-version-file: .go-version",
            ));
        }
    }
    problems
}

fn go_line_files() -> Vec<(&'static str, String)> {
    [
        ".go-version",
        "go.mod",
        "deployments/docker/controller.Dockerfile",
        "deployments/docker/agent.Dockerfile",
        "deployments/docker/agent-compose.Dockerfile",
    ]
    .into_iter()
    .map(|file| (file, read(file)))
    .collect()
}

#[test]
fn tool_pins_are_one_value() {
    let steps = github_steps();
    let pre_commit = read(PRE_COMMIT);
    let mut problems = shellcheck_problems(&steps, &pre_commit);
    problems.extend(golangci_lint_problems(
        &steps,
        &pre_commit,
        &read(".mk/verify.mk"),
    ));
    problems.extend(go_line_problems(&steps, &go_line_files()));
    assert!(problems.is_empty(), "{}", report(&problems));
}

/// The controls: another `ShellCheck`, another golangci-lint, a setup-go with its own version and a
/// Dockerfile on another Go line are each found.
#[test]
fn the_tool_pin_controls_fail() {
    let steps = github_steps();
    let pre_commit = read(PRE_COMMIT);
    let verify = read(".mk/verify.mk");
    let mut other_shellcheck = steps.clone();
    let shellcheck = other_shellcheck
        .iter_mut()
        .find(|step| step.action.ends_with("/setup-shellcheck"))
        .expect("a setup-shellcheck step");
    shellcheck
        .with
        .insert("version".to_owned(), "v0.9.0".to_owned());
    assert!(
        !shellcheck_problems(&other_shellcheck, &pre_commit).is_empty(),
        "another ShellCheck"
    );
    assert!(
        !golangci_lint_problems(
            &steps,
            &pre_commit,
            &verify.replacen("?= v", "?= v1.0.0-", 1)
        )
        .is_empty(),
        "another golangci-lint"
    );
    let mut own_go = steps.clone();
    own_go
        .iter_mut()
        .find(|step| step.action == "actions/setup-go")
        .expect("a setup-go step")
        .with
        .insert("go-version".to_owned(), "1.25".to_owned());
    assert!(
        !go_line_problems(&own_go, &go_line_files()).is_empty(),
        "a setup-go with a version"
    );
    let mut files = go_line_files();
    files[2].1 = files[2]
        .1
        .replacen("dhi.io/golang:", "dhi.io/golang:1.20-x ", 1);
    assert!(
        !go_line_problems(&steps, &files).is_empty(),
        "a Dockerfile on another Go line"
    );
}

fn job_runs(job: &Job, needle: &str) -> bool {
    job.steps.iter().any(|step| {
        step.get("run")
            .and_then(Value::as_str)
            .is_some_and(|run| run.contains(needle))
    })
}

fn job_uses(job: &Job, action: &str) -> bool {
    job.steps.iter().any(|step| {
        step.get("uses")
            .and_then(Value::as_str)
            .is_some_and(|uses| uses.starts_with(&format!("{action}@")))
    })
}

/// What a job running `make audit-deps` misses of what the target runs: govulncheck (Go), npm
/// audit (Node) and cargo deny (Rust and cargo-deny).
fn audit_problems(file: &str, jobs: &BTreeMap<String, Job>) -> Vec<Problem> {
    let mut problems = Vec::new();
    for (name, job) in jobs
        .iter()
        .filter(|(_, job)| job_runs(job, "make audit-deps"))
    {
        for (what, present) in [
            ("Go (setup-go)", job_uses(job, "actions/setup-go")),
            ("Node (setup-node)", job_uses(job, "actions/setup-node")),
            (
                "Rust (rustup toolchain install)",
                job_runs(job, "rustup toolchain install"),
            ),
            (
                "cargo-deny (setup-cargo-deny)",
                job_uses(job, "leinardi/gh-composite-actions/setup-cargo-deny"),
            ),
        ] {
            if !present {
                problems.push(Problem::at(
                    format!("{file}: {name}"),
                    format!("runs make audit-deps without {what}"),
                ));
            }
        }
    }
    problems
}

#[test]
fn audit_jobs_set_up_every_tool() {
    let mut problems = Vec::new();
    let mut audited = 0;
    for (file, document) in github_documents() {
        let jobs = yaml::jobs(&document);
        audited += jobs
            .values()
            .filter(|job| job_runs(job, "make audit-deps"))
            .count();
        problems.extend(audit_problems(&file, &jobs));
    }
    assert!(
        audited >= 3,
        "only {audited} jobs run make audit-deps (ci, release, scheduled scan)"
    );
    assert!(problems.is_empty(), "{}", report(&problems));
}

#[test]
fn the_audit_control_fails() {
    let sample = parse(
        "sample.yaml",
        "jobs:\n  audit:\n    steps:\n      - uses: actions/setup-go@0123456789abcdef0123456789abcdef01234567\n      - uses: actions/setup-node@0123456789abcdef0123456789abcdef01234567\n      - run: make audit-deps\n",
    );
    assert_eq!(
        audit_problems("sample.yaml", &yaml::jobs(&sample)).len(),
        2,
        "an audit job without Rust and cargo-deny"
    );
}

/// The sqlx release `Cargo.lock` resolves, against the sqlx-cli version the workflow installs.
fn sqlx_problems(lock: &str, workflow: &str) -> Vec<Problem> {
    let Some(locked) = repo_meta::pattern(r#"(?m)^name = "sqlx"\nversion = "([^"]+)""#)
        .captures(lock)
        .map(|captures| captures[1].to_owned())
    else {
        return vec![Problem::new("Cargo.lock resolves no sqlx")];
    };
    let installed: Vec<String> =
        repo_meta::pattern(r"cargo install --locked sqlx-cli --version (\S+)")
            .captures_iter(workflow)
            .map(|captures| captures[1].to_owned())
            .collect();
    let mut problems = Vec::new();
    if installed.is_empty() {
        problems.push(Problem::new(format!(
            "{CI} installs no sqlx-cli for sqlx-prepare-check"
        )));
    }
    for version in installed.into_iter().filter(|version| *version != locked) {
        problems.push(Problem::new(format!(
            "{CI} installs sqlx-cli {version}, Cargo.lock resolves sqlx {locked}"
        )));
    }
    problems
}

#[test]
fn sqlx_cli_is_the_locked_sqlx() {
    let problems = sqlx_problems(&read("Cargo.lock"), &read(CI));
    assert!(problems.is_empty(), "{}", report(&problems));
}

#[test]
fn the_sqlx_control_fails() {
    let other = read(CI).replacen("sqlx-cli --version ", "sqlx-cli --version 0.0.1-", 1);
    assert_eq!(
        sqlx_problems(&read("Cargo.lock"), &other).len(),
        1,
        "another sqlx-cli"
    );
}

/// The release steps `text` runs through `command` (a word before the step), in the order they
/// first appear.
fn steps_in_order(text: &str, command: &str) -> Vec<String> {
    let pattern = repo_meta::pattern(&format!(r"(?m){command}\s+([a-z-]+)"));
    let mut seen: Vec<String> = Vec::new();
    for captures in pattern.captures_iter(text) {
        let step = captures[1].to_owned();
        if RELEASE_STEPS.contains(&step.as_str()) && !seen.contains(&step) {
            seen.push(step);
        }
    }
    seen
}

#[test]
fn release_and_rehearsal_run_the_same_steps_in_order() {
    let wanted: Vec<String> = RELEASE_STEPS.map(str::to_owned).into();
    let release = read(RELEASE);
    assert_eq!(
        steps_in_order(&release, r"scripts/release-images\.sh"),
        wanted,
        "{RELEASE}"
    );
    // The rehearsal runs the steps through its step wrapper, at the start of a line.
    let rehearsal = read(REHEARSAL);
    assert_eq!(steps_in_order(&rehearsal, "^step"), wanted, "{REHEARSAL}");
    assert!(
        rehearsal.contains("script=\"${repo_root}/scripts/release-images.sh\""),
        "{REHEARSAL} does not run {RELEASE_IMAGES}"
    );
    // The control: release.yaml with a copy before its scan is out of order.
    let reordered = release.replacen(
        "run: scripts/release-images.sh scan",
        "run: scripts/release-images.sh copy",
        1,
    );
    assert_ne!(
        steps_in_order(&reordered, r"scripts/release-images\.sh"),
        wanted,
        "the reordered control"
    );
}

/// `result`'s value, or a panic naming `what` failed and why.
fn must<T, E: std::fmt::Display>(result: Result<T, E>, what: &str) -> T {
    result.unwrap_or_else(|error| panic!("{what}: {error}"))
}

/// Runs `release-images.sh` with `state` as its ledger directory, a `docker` on PATH that
/// records any call and fails, and no release settings: its exit code, and whether docker ran.
fn run_script(state: &Path, arguments: &[&str]) -> (Option<i32>, bool) {
    let fake = state.join("fake-bin");
    must(fs::create_dir_all(&fake), "create the fake bin directory");
    let called = state.join("docker-called");
    let docker = fake.join("docker");
    let script = format!("#!/bin/sh\ntouch '{}'\nexit 97\n", called.display());
    must(fs::write(&docker, script), "write the fake docker");
    must(
        fs::set_permissions(&docker, fs::Permissions::from_mode(0o755)),
        "make the fake docker executable",
    );
    let path = format!(
        "{}:{}",
        fake.display(),
        std::env::var("PATH").unwrap_or_default()
    );
    let output = must(
        Command::new(meta::repo().path(RELEASE_IMAGES))
            .args(arguments)
            .env("RELEASE_STATE_DIR", state)
            .env("PATH", path)
            .env_remove("RELEASE_VERSION")
            .env_remove("GITHUB_OUTPUT")
            .output(),
        "run release-images.sh",
    );
    (output.status.code(), called.exists())
}

/// A ledger directory with `mode`, a plan (the controller and agent-compose new, the agent
/// reused), the controller built, and `ledger`'s lines.
fn state_with(mode: &str, ledger: &[&str]) -> tempfile::TempDir {
    let state = must(tempfile::tempdir(), "make a scratch ledger directory");
    let files = [
        ("mode", format!("{mode}\n")),
        (
            "plan.tsv",
            "controller\tnew\t\nagent\treuse\tsha256:bb\nagent-compose\tnew\t\n".to_owned(),
        ),
        ("built.tsv", "controller\tsha256:aa\n".to_owned()),
        (
            "ledger.tsv",
            ledger
                .iter()
                .map(|line| format!("{line}\n"))
                .collect::<Vec<_>>()
                .concat(),
        ),
    ];
    for (name, content) in files {
        must(fs::write(state.path().join(name), content), name);
    }
    state
}

/// The script's exit status for a step refused as out of order.
const REFUSED: Option<i32> = Some(3);

#[test]
fn release_images_refuses_steps_out_of_order() {
    let empty = tempfile::tempdir().expect("a scratch ledger directory");
    for step in RELEASE_STEPS.iter().skip(1).chain(&["final"]) {
        let (code, docker) = run_script(empty.path(), &[step]);
        assert_eq!(code, REFUSED, "{step} before mode");
        assert!(!docker, "{step} before mode reached docker");
    }
    let scanned = "scan\tcontroller\tsha256:aa\tpassed";
    let cases: [(&str, &[&str], &[&str]); 10] = [
        ("fresh", &[], &["mode"]),
        ("fresh", &[], &["scan", "agent-compose"]),
        ("fresh", &[], &["copy", "controller"]),
        ("fresh", &[scanned], &["copy", "controller"]),
        ("fresh", &[scanned], &["git-tag"]),
        ("fresh", &[scanned], &["verify", "controller"]),
        (
            "fresh",
            &["copy\tcontroller\tsha256:aa\tpassed"],
            &["attest-sign", "controller"],
        ),
        (
            "fresh",
            &["verify\tcontroller\tsha256:aa\tpassed"],
            &["tag", "controller"],
        ),
        ("publish", &[], &["build", "agent"]),
        ("reuse", &[], &["build"]),
    ];
    for (mode, ledger, arguments) in cases {
        let state = state_with(mode, ledger);
        let before = fs::read_to_string(state.path().join("ledger.tsv")).expect("read the ledger");
        let (code, docker) = run_script(state.path(), arguments);
        assert_eq!(
            code, REFUSED,
            "{arguments:?} in mode {mode} after {ledger:?}"
        );
        assert!(
            !docker,
            "{arguments:?} reached docker before it was refused"
        );
        let after = fs::read_to_string(state.path().join("ledger.tsv")).expect("read the ledger");
        assert_eq!(before, after, "{arguments:?} wrote to the ledger");
    }
}

/// The control: a step whose prerequisites are in the ledger passes the order check and goes on
/// to its settings, where the missing version stops it (exit 1, not the refusal's 3).
#[test]
fn release_images_runs_a_step_in_order() {
    let state = state_with(
        "fresh",
        &[
            "scan\tcontroller\tsha256:aa\tpassed",
            "git-tag\t-\tabc\tpassed",
        ],
    );
    let (code, docker) = run_script(state.path(), &["copy", "controller"]);
    assert_eq!(
        code,
        Some(1),
        "copy after scan and git-tag fails on the missing RELEASE_VERSION"
    );
    assert!(!docker, "the settings fail before docker");
}

/// The step that starts the job-local registries: the one whose run starts the dry run's
/// destination, the registry a dry run's mode reads.
const REGISTRY_START: &str = "docker run -d --name copy-registry";

/// Where `release.yaml`'s release job starts the job-local registries against the steps that
/// run `release-images.sh`: the start comes first and unconditionally, since a dry run's mode
/// reads the local destination and a registry that is not up is an error, not "not found".
/// `make release-rehearsal` starts its own registries, so only this sees the workflow's order.
fn registry_order_problems(file: &str, text: &str) -> Vec<Problem> {
    let jobs = yaml::jobs(&parse(file, text));
    let Some(job) = jobs.get("release") else {
        return vec![Problem::new(format!("{file} has no release job"))];
    };
    let run_of = |step: &Value| {
        step.get("run")
            .and_then(Value::as_str)
            .unwrap_or_default()
            .to_owned()
    };
    let name_of = |step: &Value| {
        step.get("name")
            .and_then(Value::as_str)
            .unwrap_or("an unnamed step")
            .to_owned()
    };
    let Some(start) = job
        .steps
        .iter()
        .position(|step| run_of(step).contains(REGISTRY_START))
    else {
        return vec![Problem::new(format!(
            "{file}: the release job starts no job-local destination registry"
        ))];
    };
    let mut problems = Vec::new();
    if let Some(condition) = job.steps[start].get("if") {
        problems.push(Problem::new(format!(
            "{file}: {} runs only if {}, but a dry run's mode always reads its registry",
            name_of(&job.steps[start]),
            yaml::scalar_text(condition)
        )));
    }
    for step in &job.steps[..start] {
        if run_of(step).contains(RELEASE_IMAGES) {
            problems.push(Problem::new(format!(
                "{file}: {} runs {RELEASE_IMAGES} before {} starts the job-local registries",
                name_of(step),
                name_of(&job.steps[start])
            )));
        }
    }
    problems
}

#[test]
fn the_registries_start_before_the_release_steps() {
    let problems = registry_order_problems(RELEASE, &read(RELEASE));
    assert!(problems.is_empty(), "{}", report(&problems));
}

#[test]
fn the_registry_order_controls_fail() {
    let release = read(RELEASE);
    // The start step made conditional on the mode it must precede.
    let conditional = release.replacen(
        "      - name: Start the job-local registries\n",
        "      - name: Start the job-local registries\n        if: steps.mode.outputs.build == 'true'\n",
        1,
    );
    assert_ne!(
        conditional, release,
        "the conditional control changed nothing"
    );
    assert_eq!(
        registry_order_problems(RELEASE, &conditional).len(),
        1,
        "a start step that a reuse decision skips"
    );
    // The order phase 9 first shipped: mode decided before the registries start.
    let late = "jobs:\n  release:\n    steps:\n      - name: Decide the release mode\n        run: scripts/release-images.sh mode\n      - name: Start the job-local registries\n        run: docker run -d --name copy-registry -p 5001:5000 registry\n      - name: Build\n        run: scripts/release-images.sh build\n";
    assert_eq!(
        registry_order_problems("sample.yaml", late).len(),
        1,
        "mode before the registries start"
    );
    let missing = "jobs:\n  release:\n    steps:\n      - run: scripts/release-images.sh mode\n";
    assert_eq!(
        registry_order_problems("sample.yaml", missing).len(),
        1,
        "no registry start at all"
    );
}

/// How `text` reads `release-images.sh final`: in its own assignment only, so a failing final
/// fails the step under set -e. A process substitution (`done < <(...)`), or a command
/// substitution inside another command, would hand its loop an empty list and let the step go on.
fn final_problems(file: &str, text: &str) -> Vec<Problem> {
    let substitution = repo_meta::pattern(r"<\s*<\(\s*scripts/release-images\.sh");
    let assignment = repo_meta::pattern(r"^\s*FINAL=\$\(scripts/release-images\.sh final\)\s*$");
    let mut problems = Vec::new();
    let mut reads = 0;
    for (number, line) in text.lines().enumerate() {
        let line_number = number + 1;
        if substitution.is_match(line) {
            problems.push(Problem::new(format!(
                "{file}:{line_number}: a process substitution of {RELEASE_IMAGES} hides its exit status"
            )));
        } else if line.contains("scripts/release-images.sh final") {
            reads += 1;
            if !assignment.is_match(line) {
                problems.push(Problem::new(format!(
                    "{file}:{line_number}: {RELEASE_IMAGES} final outside its own FINAL=$(...) assignment"
                )));
            }
        }
    }
    if reads == 0 && problems.is_empty() {
        problems.push(Problem::new(format!(
            "{file} reads no {RELEASE_IMAGES} final: the check would read nothing"
        )));
    }
    problems
}

#[test]
fn release_reads_final_in_its_own_assignment() {
    let problems = final_problems(RELEASE, &read(RELEASE));
    assert!(problems.is_empty(), "{}", report(&problems));
}

#[test]
fn the_final_controls_fail() {
    let release = read(RELEASE);
    let substituted = release.replacen(
        "done <<<\"$FINAL\"",
        "done < <(scripts/release-images.sh final)",
        1,
    );
    assert_ne!(
        substituted, release,
        "the substitution control changed nothing"
    );
    assert_eq!(
        final_problems(RELEASE, &substituted).len(),
        1,
        "a loop over a process substitution"
    );
    let inline = release.replacen(
        "FINAL=$(scripts/release-images.sh final)",
        "FINAL=\"$(scripts/release-images.sh final)\" || true",
        1,
    );
    assert_ne!(inline, release, "the inline control changed nothing");
    assert_eq!(
        final_problems(RELEASE, &inline).len(),
        1,
        "a final whose failure is swallowed"
    );
}
