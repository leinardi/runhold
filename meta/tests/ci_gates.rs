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

//! Which CI jobs a change may skip, and the required checks that stand for them: the rules that
//! decide it (`.github/ci-changes.rules`), and the wiring of `ci.yaml` and `integration.yaml` to
//! gh-composite-actions' `ci-changes` and `ci-result`. A skip is allowed only on an explicit
//! `false`; anything that cannot be judged runs every job. The checks are `repo_meta::ci`'s, which
//! holds their negative controls; the one here shows that each reads this repository's own files.
//! The fork explanation is this repository's own.

use repo_meta::ci::{
    AuditSplit, ChangeRules, CiGates, CiWiring, JobSkip, Output, cache_problems, python_problems,
};
use repo_meta::yaml::{self, Value};
use repo_meta::{Problem, report, strings};

const CI: &str = ".github/workflows/ci.yaml";
const INTEGRATION: &str = ".github/workflows/integration.yaml";
const RULES: &str = ".github/ci-changes.rules";
const HOOKS: &str = ".pre-commit-config.yaml";

/// The hooks `pre-commit-all` skips, each with the job that runs it instead. cargo-deny's other
/// half, every check but the advisories, is the rust job's ([`AUDIT`]).
const GATES: CiGates<'static> = CiGates {
    result_job: "ci-result",
    pre_commit_job: "pre-commit-all",
    annotate_only: &[],
    skipped_hook_runners: &[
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
    ],
};

/// `ci-result` needs the review-comment jobs too, so nothing is annotation-only.
const CI_WIRING: CiWiring<'static> = CiWiring {
    file: CI,
    result_job: "ci-result",
    changes_job: "changes",
    annotate_only: &[],
    skips: &[
        JobSkip::non_pr("actionlint"),
        JobSkip::non_pr("pre-commit-hooks"),
        JobSkip::non_pr("markdownlint"),
        JobSkip::non_pr("shellcheck"),
        JobSkip::non_pr("yamllint"),
        JobSkip::non_pr("conventional-commits"),
        JobSkip::unneeded("rust", Output::Code),
        JobSkip::unneeded("web", Output::Code),
        // A fork's pull request has no dhi.io credentials: the skip then fails ci-result.
        JobSkip::unneeded("image", Output::Heavy).and("needs.credentials.outputs.pull == 'true'"),
        JobSkip::unneeded("compose-tool-pins", Output::Heavy),
        JobSkip::unneeded("audit", Output::Deps),
    ],
};

/// The other required check: `integration` gives the verdict of the suite's shards.
const INTEGRATION_WIRING: CiWiring<'static> = CiWiring {
    file: INTEGRATION,
    result_job: "integration",
    changes_job: "changes",
    annotate_only: &[],
    skips: &[JobSkip::unneeded("suite", Output::Heavy)],
};

const AUDIT: AuditSplit<'static> = AuditSplit {
    file: CI,
    offline_job: "rust",
    audit_job: "audit",
    audit_command: "make audit-deps",
};

/// What `make audit-deps` reads beside cargo-deny's own inputs, and the workflow that runs it.
const AUDIT_INPUTS: &[&str] = &[
    CI,
    "web/package.json",
    "web/package-lock.json",
    "web/.npmrc",
    ".npm-audit-exceptions",
    "scripts/npm-audit.mjs",
];

fn parse(file: &str, content: &str) -> Value {
    yaml::parse(file, content).unwrap_or_else(|problem| panic!("{problem}"))
}

/// `ci-result` says why a fork's pull request fails: the verdict itself only knows that the image
/// job was skipped. The step only prints, so the verdict still runs after it.
fn fork_problems(ci: &Value) -> Vec<Problem> {
    let condition =
        "needs.changes.outputs.heavy != 'false' && needs.credentials.outputs.pull == 'false'";
    let jobs = yaml::jobs(ci);
    let explained = jobs.get("ci-result").is_some_and(|job| {
        job.steps.iter().any(|step| {
            let text = |key: &str| step.get(key).and_then(Value::as_str).unwrap_or_default();
            text("if") == condition
                && text("run").starts_with("echo \"::error title=Fork pull request::")
                && text("run").lines().count() == 1
        })
    });
    if explained {
        return Vec::new();
    }
    vec![Problem::at(
        CI,
        "ci-result does not explain a fork's skipped image job",
    )]
}

/// Every problem of the two workflows, given their text, with the repository's other files.
fn problems(ci: &str, integration: &str) -> Vec<Problem> {
    let repo = meta::repo();
    let workflows: Vec<(String, Value)> = repo
        .files_under(".github/workflows", &[".yaml", ".yml"])
        .into_iter()
        .map(|file| {
            let document = match file.as_str() {
                CI => parse(CI, ci),
                INTEGRATION => parse(INTEGRATION, integration),
                other => parse(other, &repo.read(other)),
            };
            (file, document)
        })
        .collect();
    let workflows: Vec<(&str, &Value)> = workflows
        .iter()
        .map(|(file, document)| (file.as_str(), document))
        .collect();
    let workflow = |name: &str| {
        workflows
            .iter()
            .find(|(file, _)| *file == name)
            .map_or_else(|| panic!("no {name}"), |(_, document)| *document)
    };
    let hooks = yaml::pre_commit_hooks(HOOKS, &parse(HOOKS, &repo.read(HOOKS)))
        .unwrap_or_else(|problem| panic!("{problem}"));

    let mut problems = CI_WIRING.problems(workflow(CI));
    problems.extend(GATES.skip_problems(&yaml::jobs(workflow(CI)), &hooks));
    problems.extend(AUDIT.problems(workflow(CI)));
    problems.extend(fork_problems(workflow(CI)));
    problems.extend(INTEGRATION_WIRING.problems(workflow(INTEGRATION)));
    problems.extend(cache_problems(&workflows));
    problems.extend(python_problems(&workflows));
    problems
}

#[test]
fn the_workflows_skip_only_on_the_decision() {
    let repo = meta::repo();
    let problems = problems(&repo.read(CI), &repo.read(INTEGRATION));
    assert!(problems.is_empty(), "{}", report(&problems));
}

#[test]
fn every_tracked_file_has_a_rule() {
    let repo = meta::repo();
    let rules =
        ChangeRules::parse(RULES, &repo.read(RULES)).unwrap_or_else(|problem| panic!("{problem}"));
    let problems = rules.problems(&repo.tracked(&[]), AUDIT_INPUTS);
    assert!(problems.is_empty(), "{}", report(&problems));
    let (none, code, web_audit): (&[Output], &[Output], &[Output]) =
        (&[], &[Output::Code], &[Output::Code, Output::Deps]);
    let heavy: &[Output] = &[Output::Code, Output::Heavy];
    let all: &[Output] = &[Output::Code, Output::Heavy, Output::Deps];
    for (path, needed) in [
        ("docs/README.md", none),
        ("docs/assets/favicon.svg", none),
        ("README.md", none),
        // The web tests read the design snapshot, and a crate can embed its own documents.
        ("docs/design_system/README.md", code),
        ("crates/runhold-agent/README.md", code),
        ("web/src/App.vue", code),
        ("web/src/demo/README.md", code),
        ("web/package-lock.json", web_audit),
        ("web/npm-shrinkwrap.json", web_audit),
        ("crates/runhold-agent/src/main.rs", heavy),
        ("deployments/docker/agent.Dockerfile", heavy),
        (INTEGRATION, heavy),
        (CI, all),
        ("deny-shipped-agent.toml", all),
        (".npm-audit-exceptions", all),
    ] {
        assert_eq!(rules.outputs(path), Some(needed), "{path}");
    }
    assert_eq!(rules.outputs("a/file/nobody/knows"), None);
}

/// Negative control: one alteration of the real workflows per check, each found for its own reason.
#[test]
fn the_checks_read_the_real_workflows() {
    let repo = meta::repo();
    let (ci, integration) = (repo.read(CI), repo.read(INTEGRATION));
    for (from, to, want) in [
        (
            "image,compose-tool-pins:heavy",
            "image:heavy",
            "ci-result accepts the skips",
        ),
        (
            " && needs.credentials.outputs.pull == 'true' }}",
            " }}",
            "image does not run if:",
        ),
        (
            "SKIP: audit-deps-web",
            "SKIP: cargo-nothing,audit-deps-web",
            "skips cargo-nothing, which is no hook",
        ),
        (
            "run: make rust-deny-offline",
            "run: make rust-deny",
            "rust reads the advisories, which only audit may",
        ),
        (
            "pull == 'false'",
            "pull == 'no'",
            "does not explain a fork's skipped image job",
        ),
        (
            "skips: suite:heavy",
            "skips: suite:code",
            "integration accepts the skips",
        ),
        (
            "shared-key: ci-integration-dist-local",
            "shared-key: ci",
            "the Rust cache ci has more than one writer",
        ),
        (
            "python-version: \"",
            "python-version: \"9",
            "Python is not one value",
        ),
    ] {
        let altered = [&ci, &integration].map(|text| text.replacen(from, to, 1));
        assert_ne!(
            altered,
            [ci.clone(), integration.clone()],
            "{from:?} is gone"
        );
        let problems = strings(&problems(&altered[0], &altered[1]));
        assert!(
            problems.iter().any(|problem| problem.contains(want)),
            "{from:?} -> {to:?}: {problems:#?}"
        );
    }
}
