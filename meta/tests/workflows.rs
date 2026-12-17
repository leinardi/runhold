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

//! The workflows, as M6 phase 9 writes them (docs/internal/history/rust-port.md, M6 decisions 5 to
//! 8), the Rust checks Go's `test/toolchain` held until the cutover, plus the CI aggregator's:
//!
//! - `ci-result` needs every other job of `ci.yaml`, and every hook `pre-commit-all` skips
//!   is run by a job it needs (rust-common's `repo_meta::ci::CiGates`);
//! - every action and reusable workflow from another repository is pinned by a full commit SHA;
//! - no rust-cache step names a `key` the action ignores beside its `shared-key`;
//! - the required checks are `ci.yaml`'s `ci-result` and `integration.yaml`'s `integration`, which
//!   needs that file's other jobs, and each gives its verdict with `scripts/ci-result.sh`;
//! - `scripts/ci-changes.sh` lets a pull request skip only the jobs its changes cannot affect, and
//!   fails closed on a diff it cannot judge;
//! - `scripts/ci-result.sh` accepts exactly the skips the event and the `changes` job ask for;
//! - `ShellCheck` is one value (Go's `TestShellCheckIsOneVersion`), and so is the Python release the
//!   pre-commit cache is keyed by;
//! - every job that runs `make audit-deps` installs what it needs (Node, Rust and cargo-deny);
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
use std::process::{Command, Output};

use repo_meta::ci::CiGates;
use repo_meta::scratch::ScratchRepo;
use repo_meta::toolchain::{self, PinSource, PinValue};
use repo_meta::yaml::{self, ActionStep, Job, Value};
use repo_meta::{Problem, report};

const CI: &str = ".github/workflows/ci.yaml";
const INTEGRATION: &str = ".github/workflows/integration.yaml";
const RELEASE: &str = ".github/workflows/release.yaml";
const PRE_COMMIT: &str = ".pre-commit-config.yaml";
const RELEASE_IMAGES: &str = "scripts/release-images.sh";
const REHEARSAL: &str = "scripts/release-rehearsal.sh";
const CHANGES: &str = "scripts/ci-changes.sh";
const RESULT: &str = "scripts/ci-result.sh";

/// The hooks `pre-commit-all` skips, each with the job that runs it instead.
const SKIPPED_HOOK_RUNNERS: &[(&str, &str)] = &[
    ("audit-deps-web", "audit"),
    ("api-types-generate", "web"),
    ("web-eslint", "web"),
    ("web-typecheck", "web"),
    ("web-test", "web"),
    ("cargo-test", "rust"),
    ("cargo-deny", "audit"),
    ("cargo-deny-shipped", "rust"),
    ("rust-meta-tests", "repo-gates"),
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
        "audit-deps-web skipped with no job recorded to run it"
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

/// Python: the jobs that use the pre-commit cache and the warm-up that saves it name one exact
/// release. It is part of the cache's key, so a range or another release would miss every time.
fn python_problems(steps: &[ActionStep]) -> Vec<Problem> {
    let mut problems = Vec::new();
    let mut values = Vec::new();
    for (action, input) in [
        ("actions/setup-python", "python-version"),
        (
            "leinardi/gh-reusable-workflows/.github/workflows/pre-commit-warmup.yaml",
            "python_version",
        ),
    ] {
        let (found, missing) = input_values(steps, action, input);
        if found.is_empty() && missing.is_empty() {
            problems.push(Problem::new(format!("no step uses {action}")));
        }
        values.extend(found);
        problems.extend(missing);
    }
    let exact = repo_meta::pattern(r"^\d+\.\d+\.\d+$");
    for value in values.iter().filter(|value| !exact.is_match(&value.value)) {
        problems.push(Problem::at(
            value.file.clone(),
            format!("Python {} is no exact release", value.value),
        ));
    }
    problems.extend(toolchain::one_value("Python", &[], &values));
    problems
}

#[test]
fn tool_pins_are_one_value() {
    let mut problems = shellcheck_problems(&github_steps(), &read(PRE_COMMIT));
    problems.extend(python_problems(&github_steps()));
    assert!(problems.is_empty(), "{}", report(&problems));
}

/// The controls: another `ShellCheck`, and another, a ranged and a missing Python, are found.
#[test]
fn the_tool_pin_controls_fail() {
    let mut steps = github_steps();
    let pre_commit = read(PRE_COMMIT);
    steps
        .iter_mut()
        .find(|step| step.action.ends_with("/setup-shellcheck"))
        .expect("a setup-shellcheck step")
        .with
        .insert("version".to_owned(), "v0.9.0".to_owned());
    assert!(
        !shellcheck_problems(&steps, &pre_commit).is_empty(),
        "another ShellCheck"
    );
    for python in ["3.15.0", "3.x", ""] {
        let mut steps = github_steps();
        steps
            .iter_mut()
            .find(|step| step.action == "actions/setup-python")
            .expect("a setup-python step")
            .with
            .insert("python-version".to_owned(), python.to_owned());
        assert!(!python_problems(&steps).is_empty(), "Python {python:?}");
    }
}

/// What keeps `job`, a required check, from standing for every other job of its workflow: a rename
/// moves the check the ruleset names, a job it does not need can fail unseen, and without
/// `always()` a failed need skips it, which GitHub counts as passing.
fn required_check_problems(file: &str, text: &str, job: &str) -> Vec<Problem> {
    let document = parse(file, text);
    let jobs = yaml::jobs(&document);
    let gates = CiGates {
        result_job: job,
        ..GATES
    };
    let mut problems = gates.result_problems(&jobs);
    if let Some(check) = jobs.get(job)
        && !job_runs(check, RESULT)
    {
        problems.push(Problem::at(
            file,
            format!("{job} gives no verdict with {RESULT}"),
        ));
    }
    let always = document
        .get("jobs")
        .and_then(|all| all.get(job))
        .and_then(|check| check.get("if"))
        .map(yaml::scalar_text);
    if jobs.contains_key(job) && always.as_deref() != Some("always()") {
        problems.push(Problem::at(file, format!("{job} does not always run")));
    }
    problems
}

fn integration_jobs() -> BTreeMap<String, Job> {
    yaml::jobs(&parse(INTEGRATION, &read(INTEGRATION)))
}

#[test]
fn the_required_checks_are_ci_result_and_integration() {
    let mut problems = required_check_problems(CI, &read(CI), "ci-result");
    problems.extend(required_check_problems(
        INTEGRATION,
        &read(INTEGRATION),
        "integration",
    ));
    assert!(problems.is_empty(), "{}", report(&problems));
}

/// The controls: the job renamed, a job it does not need, no verdict, and a check that a failed need
/// skips.
#[test]
fn the_required_check_controls_fail() {
    let integration = read(INTEGRATION);
    for (why, from, to) in [
        (
            "a renamed job",
            "\n  integration:\n",
            "\n  rust-integration:\n",
        ),
        (
            "a job it does not need",
            "\njobs:\n",
            "\njobs:\n  unneeded:\n    runs-on: ubuntu-latest\n",
        ),
        ("no verdict", "run: scripts/ci-result.sh", "run: date"),
        ("no always()", "    if: always()\n", ""),
        (
            "another condition",
            "if: always()",
            "if: needs.suite.result == 'success'",
        ),
    ] {
        let broken = integration.replacen(from, to, 1);
        assert_ne!(broken, integration, "{why}: the control changed nothing");
        assert_eq!(
            required_check_problems(INTEGRATION, &broken, "integration").len(),
            1,
            "{why}"
        );
    }
}

/// Every rust-cache step that names a `key` beside its `shared-key`: the action reads `key` only
/// without a `shared-key`, so the step would share the cache it means to be apart from.
fn cache_key_problems(steps: &[ActionStep]) -> Vec<Problem> {
    steps
        .iter()
        .filter(|step| {
            step.action == "Swatinem/rust-cache"
                && step.with.contains_key("shared-key")
                && step.with.contains_key("key")
        })
        .map(|step| {
            Problem::at(
                step.file.clone(),
                "rust-cache ignores key beside shared-key",
            )
        })
        .collect()
}

#[test]
fn rust_caches_name_their_whole_key() {
    let steps = github_steps();
    assert!(
        steps
            .iter()
            .any(|step| step.action == "Swatinem/rust-cache"),
        "no step uses rust-cache; the check would read nothing"
    );
    let problems = cache_key_problems(&steps);
    assert!(problems.is_empty(), "{}", report(&problems));
}

#[test]
fn the_cache_key_control_fails() {
    let sample = parse(
        "sample.yaml",
        "jobs:\n  a:\n    steps:\n      - uses: Swatinem/rust-cache@0123456\n        with:\n          shared-key: ci\n          key: static\n      - uses: Swatinem/rust-cache@0123456\n        with:\n          shared-key: ci-static\n",
    );
    assert_eq!(
        cache_key_problems(&yaml::action_steps("sample.yaml", &sample)).len(),
        1,
        "a key beside a shared-key, and nothing else"
    );
}

const EVERYTHING: [&str; 3] = ["heavy=true", "code=true", "deps=true"];

/// What `ci-changes.sh` prints in `scratch` for `args`: its three output lines.
fn decided(scratch: &ScratchRepo, args: &[&str]) -> Vec<String> {
    let (passed, output) = scratch.run(&meta::repo().path(CHANGES), args);
    assert!(passed, "{CHANGES} {args:?}: {output}");
    // Standard output comes first: the three lines, before any reason on standard error.
    output.lines().take(3).map(str::to_owned).collect()
}

fn commit(scratch: &ScratchRepo, message: &str) -> String {
    scratch.git(&["add", "--all"]);
    scratch.git(&["commit", "-q", "--allow-empty", "-m", message]);
    let (passed, sha) = scratch.run(Path::new("git"), &["rev-parse", "HEAD"]);
    assert!(passed, "git rev-parse HEAD: {sha}");
    sha.trim().to_owned()
}

/// A repository with one file of each kind, and its commit.
fn changes_repo() -> (ScratchRepo, String) {
    let scratch = ScratchRepo::new();
    for file in ["web/src/App.vue", "crates/a/src/lib.rs", "docs/a.md"] {
        scratch.write(file, &format!("the content of {file}\n"));
    }
    let base = commit(&scratch, "base");
    (scratch, base)
}

/// What a pull request that writes `paths` needs.
fn decided_for(paths: &[&str]) -> Vec<String> {
    let (scratch, base) = changes_repo();
    for path in paths {
        scratch.write(path, "changed\n");
    }
    let head = commit(&scratch, "change");
    decided(&scratch, &["pull_request", &base, &head])
}

#[test]
fn a_pull_request_skips_what_it_cannot_affect() {
    for (paths, wanted) in [
        (
            &["docs/a.md", "docs/assets/a.png", "README.md"][..],
            ["heavy=false", "code=false", "deps=false"],
        ),
        (
            &["docs/a\nb.md"],
            ["heavy=false", "code=false", "deps=false"],
        ),
        (
            &["docs/a.md", "web/src/App.vue"],
            ["heavy=false", "code=true", "deps=false"],
        ),
        // The web tests read the design snapshot, and a crate can embed its own documents.
        (
            &["docs/design_system/README.md"],
            ["heavy=false", "code=true", "deps=false"],
        ),
        (
            &["crates/a/README.md"],
            ["heavy=false", "code=true", "deps=false"],
        ),
        (
            &["docs/a.md", "crates/a/src/lib.rs"],
            ["heavy=true", "code=true", "deps=false"],
        ),
        (
            &["a/file/nobody/knows"],
            ["heavy=true", "code=true", "deps=false"],
        ),
    ] {
        assert_eq!(decided_for(paths), wanted, "{paths:?}");
    }
}

#[test]
fn a_dependency_change_is_audited() {
    for path in [
        "Cargo.toml",
        "crates/a/Cargo.toml",
        "Cargo.lock",
        "deny.toml",
        "deny-shipped-agent.toml",
        "rust-toolchain.toml",
        ".cargo/config",
        ".cargo/config.toml",
        "web/package.json",
        "web/package-lock.json",
        "web/npm-shrinkwrap.json",
        "web/.npmrc",
        ".npm-audit-exceptions",
        "scripts/npm-audit.mjs",
        "Makefile",
        ".mk/rust.mk",
        "scripts/bootstrap-mk-common.sh",
        CI,
        CHANGES,
    ] {
        assert_eq!(
            decided_for(&["docs/a.md", path]).last().map(String::as_str),
            Some("deps=true"),
            "{path}"
        );
    }
}

/// A rename counts by both its paths, and a deletion by the one it had.
#[test]
fn moved_and_deleted_files_count() {
    for args in [
        &["mv", "web/src/App.vue", "docs/App.vue"][..],
        &["rm", "-q", "web/src/App.vue"],
    ] {
        let (scratch, base) = changes_repo();
        scratch.git(args);
        let head = commit(&scratch, "change");
        assert_eq!(
            decided(&scratch, &["pull_request", &base, &head]),
            ["heavy=false", "code=true", "deps=false"],
            "{args:?}"
        );
    }
}

/// What `main` gained since the branch was cut is not the pull request's change.
#[test]
fn a_base_that_moved_on_does_not_count() {
    let (scratch, _) = changes_repo();
    scratch.git(&["switch", "-q", "-c", "docs"]);
    scratch.write("docs/a.md", "changed\n");
    let head = commit(&scratch, "docs");
    scratch.git(&["switch", "-q", "main"]);
    scratch.write("Cargo.lock", "changed\n");
    let base = commit(&scratch, "dependencies");
    assert_eq!(
        decided(&scratch, &["pull_request", &base, &head]),
        ["heavy=false", "code=false", "deps=false"]
    );
}

/// A push runs everything but the audit; whatever the script cannot judge runs everything.
#[test]
fn what_cannot_be_judged_runs_everything() {
    let (scratch, base) = changes_repo();
    let unknown = "1".repeat(40);
    for event in ["push", "workflow_dispatch"] {
        assert_eq!(
            decided(&scratch, &[event, "", ""]),
            ["heavy=true", "code=true", "deps=false"],
            "{event}"
        );
    }
    for args in [
        &[][..],
        &["schedule", &base, &base],
        &["pull_request"],
        &["pull_request", &base, ""],
        &["pull_request", "main", "main"],
        &["pull_request", &base, &base],
        &["pull_request", &unknown, &base],
        &["pull_request", &base, &unknown],
    ] {
        assert_eq!(decided(&scratch, args), EVERYTHING, "{args:?}");
    }
}

/// `ci-result`'s verdict on `event`, with every job it needs successful but `results`, and the
/// outputs `changes` (heavy, code, deps) and `pull`.
fn verdict(event: &str, changes: [&str; 3], pull: &str, results: &[(&str, &str)]) -> Output {
    verdict_of(&ci_jobs()["ci-result"], event, changes, pull, results)
}

/// The verdict of the required check `check`, as [`verdict`].
fn verdict_of(
    check: &Job,
    event: &str,
    changes: [&str; 3],
    pull: &str,
    results: &[(&str, &str)],
) -> Output {
    let mut needs: BTreeMap<String, serde_json::Value> = check
        .needs
        .iter()
        .map(|job| {
            (
                job.clone(),
                serde_json::json!({"result": "success", "outputs": {}}),
            )
        })
        .collect();
    for (job, result) in results {
        let need = needs
            .get_mut(*job)
            .unwrap_or_else(|| panic!("the required check does not need {job}"));
        need["result"] = (*result).into();
    }
    let [heavy, code, deps] = changes;
    if let Some(need) = needs.get_mut("changes") {
        need["outputs"] = serde_json::json!({"heavy": heavy, "code": code, "deps": deps});
    }
    if let Some(need) = needs.get_mut("credentials") {
        need["outputs"] = serde_json::json!({"pull": pull});
    }
    judge(event, &serde_json::json!(needs).to_string())
}

fn judge(event: &str, needs: &str) -> Output {
    must(
        Command::new(meta::repo().path(RESULT))
            .env("EVENT", event)
            .env("NEEDS", needs)
            .output(),
        "run ci-result.sh",
    )
}

const PR_ONLY: [(&str, &str); 6] = [
    ("actionlint", "skipped"),
    ("pre-commit-hooks", "skipped"),
    ("markdownlint", "skipped"),
    ("shellcheck", "skipped"),
    ("yamllint", "skipped"),
    ("conventional-commits", "skipped"),
];
const IMAGES: [(&str, &str); 2] = [("image", "skipped"), ("compose-tool-pins", "skipped")];
const CODE: [(&str, &str); 2] = [("rust", "skipped"), ("web", "skipped")];
const AUDIT: [(&str, &str); 1] = [("audit", "skipped")];

#[test]
fn ci_result_accepts_the_skips_a_run_asked_for() {
    let docs = [&IMAGES[..], &CODE, &AUDIT].concat();
    let push = [&PR_ONLY[..], &AUDIT].concat();
    for (why, event, changes, pull, results) in [
        (
            "everything ran",
            "pull_request",
            ["true"; 3],
            "true",
            &[][..],
        ),
        (
            "documentation only",
            "pull_request",
            ["false"; 3],
            "true",
            &docs,
        ),
        (
            "a fork's documentation",
            "pull_request",
            ["false"; 3],
            "false",
            &docs,
        ),
        (
            "the web UI only",
            "pull_request",
            ["false", "true", "true"],
            "true",
            &IMAGES,
        ),
        (
            "no dependency",
            "pull_request",
            ["true", "true", "false"],
            "true",
            &AUDIT,
        ),
        ("a push", "push", ["true", "true", "false"], "true", &push),
        (
            "a dispatch",
            "workflow_dispatch",
            ["true", "true", "false"],
            "true",
            &push,
        ),
    ] {
        let output = verdict(event, changes, pull, results);
        assert!(output.status.success(), "{why}: {output:?}");
    }
}

#[test]
fn ci_result_refuses_everything_else() {
    let full = ["true"; 3];
    let light = ["false"; 3];
    for (why, event, changes, results, named) in [
        (
            "images needed",
            "pull_request",
            full,
            &IMAGES[..],
            "image: skipped",
        ),
        (
            "rust and web needed",
            "pull_request",
            full,
            &CODE,
            "rust: skipped",
        ),
        (
            "the audit needed",
            "pull_request",
            full,
            &AUDIT,
            "audit: skipped",
        ),
        (
            "a push that skips the code",
            "push",
            light,
            &CODE,
            "web: skipped",
        ),
        (
            "a push that skips the images",
            "push",
            light,
            &IMAGES,
            "compose-tool-pins: skipped",
        ),
        (
            "a pull request's own jobs",
            "pull_request",
            light,
            &PR_ONLY,
            "shellcheck: skipped",
        ),
        (
            "a job no rule skips",
            "pull_request",
            light,
            &[("repo-gates", "skipped")],
            "repo-gates: skipped",
        ),
        (
            "a failure",
            "pull_request",
            light,
            &[("rust", "failure")],
            "rust: failure",
        ),
        (
            "a cancellation",
            "pull_request",
            light,
            &[("audit", "cancelled")],
            "audit: cancelled",
        ),
        (
            "no outputs",
            "pull_request",
            [""; 3],
            &CODE,
            "rust: skipped",
        ),
        (
            "changes failed",
            "pull_request",
            [""; 3],
            &[("changes", "failure")],
            "changes: failure",
        ),
    ] {
        let output = verdict(event, changes, "true", results);
        let text = String::from_utf8_lossy(&output.stdout);
        assert!(!output.status.success(), "{why}: passed");
        assert!(text.contains(named), "{why}: {named} is not named\n{text}");
    }
    // A fork that needs the images is told why, and no needs context passes on nothing.
    let fork = verdict("pull_request", full, "false", &[("image", "skipped")]);
    assert!(!fork.status.success(), "a fork's code change passed");
    assert!(
        String::from_utf8_lossy(&fork.stdout).contains("title=Fork pull request"),
        "{fork:?}"
    );
    for needs in ["{}", "", "not JSON"] {
        assert!(!judge("push", needs).status.success(), "needs {needs:?}");
    }
}

/// `integration` stands for the suite's shards: skipped only where the changes job said so.
#[test]
fn integration_passes_only_with_its_suite() {
    let check = &integration_jobs()["integration"];
    let full = ["true"; 3];
    let light = ["false"; 3];
    for (why, event, changes, suite, passes) in [
        ("the suite passed", "pull_request", full, "success", true),
        (
            "a pull request without it",
            "pull_request",
            light,
            "skipped",
            true,
        ),
        (
            "a needed suite skipped",
            "pull_request",
            full,
            "skipped",
            false,
        ),
        ("a push without it", "push", light, "skipped", false),
        ("a failed shard", "pull_request", light, "failure", false),
        ("a cancelled shard", "push", full, "cancelled", false),
        ("no outputs", "pull_request", [""; 3], "skipped", false),
    ] {
        let output = verdict_of(check, event, changes, "", &[("suite", suite)]);
        assert_eq!(output.status.success(), passes, "{why}: {output:?}");
    }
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

/// What a job running `make audit-deps` misses of what the target runs: npm audit (Node) and cargo
/// deny (Rust and cargo-deny).
fn audit_problems(file: &str, jobs: &BTreeMap<String, Job>) -> Vec<Problem> {
    let mut problems = Vec::new();
    for (name, job) in jobs
        .iter()
        .filter(|(_, job)| job_runs(job, "make audit-deps"))
    {
        for (what, present) in [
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
        "jobs:\n  partial:\n    steps:\n      - uses: actions/setup-node@0123456789abcdef0123456789abcdef01234567\n      - run: make audit-deps\n  complete:\n    steps:\n      - uses: actions/setup-node@0123456789abcdef0123456789abcdef01234567\n      - run: rustup toolchain install --no-self-update\n      - uses: leinardi/gh-composite-actions/setup-cargo-deny@0123456789abcdef0123456789abcdef01234567\n      - run: make audit-deps\n  unrelated:\n    steps:\n      - run: make build\n",
    );
    assert_eq!(
        audit_problems("sample.yaml", &yaml::jobs(&sample)).len(),
        2,
        "an audit job without Rust and cargo-deny, beside a complete one"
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
