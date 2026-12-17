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
 *
 * Adapted from swarm-scheduler-exporter/meta/tests/release.rs at f37392751afd, originally MIT, Copyright (c) 2026 Roberto Leinardi.
 */

//! What keeps the release's write access away from a build: `release.yaml` compiles the binaries,
//! and the SPA the controller embeds, in a job that can write nothing and holds no secret, and the
//! one job that publishes runs no build of its own, nor does a script it runs. A build runs the
//! dependencies' build scripts, procedural macros and npm packages, so whatever they carry would
//! otherwise hold the release's token, its OIDC identity and its registry login. The shape is
//! shared with swarm-scheduler-exporter's `meta/tests/release.rs`; the several binaries, the
//! packaging script and the toolchain record are Runhold's.
//!
//! The rules read the parsed workflow, and each has a negative control on an altered copy of the
//! real file. The steps that choose, assemble and record the binaries are run as they are written,
//! in every state a fresh release or a recovery can leave them, with a fake `gh`.

use std::collections::{BTreeMap, BTreeSet};
use std::os::unix::fs::PermissionsExt;
use std::path::Path;
use std::process::Command;

use repo_meta::scratch::ScratchRepo;
use repo_meta::yaml::{self, Value};

const RELEASE_WORKFLOW: &str = ".github/workflows/release.yaml";
/// The job that compiles the binaries.
const BUILD: &str = "build";
/// What it compiles them with.
const BUILD_COMMAND: &str = "make rust-release-binaries ";
/// The job that publishes.
const PUBLISHER: &str = "release";
/// The jobs the publisher's condition requires the success of.
const GATES: &[&str] = &["guard", "ci-green"];
/// Every binary of every shipped platform, in the order `checksums.txt` lists them.
const ASSETS: [&str; 4] = [
    "controller-linux-amd64",
    "controller-linux-arm64",
    "agent-linux-amd64",
    "agent-linux-arm64",
];

/// The steps the rules read by name.
const COMPILE: &str = "Build the release binaries";
const RECORD: &str = "Record the sha256 of each binary";
const UPLOAD: &str = "Upload the built binaries";
const CHOOSE: &str = "Decide which binaries to take from the build";
const DOWNLOAD: &str = "Download the built binaries";
const ASSEMBLE: &str = "Assemble the release binaries";
const CREATE_TAG: &str = "Create the tag locally";
const AUDIT_WAIT: &str = "Require the audit to have passed";
const PUSH_TAG: &str = "Push the Git tag";

/// A compiler or a build tool as a whole word, a path before it included: what a shell line of a
/// privileged job may not hold.
const BUILD_TOOL: &str = r"(?:^|[^\w.-])((?:cargo(?:-\w+)*|rustc|cross|zig|make|npm|npx|pnpm|yarn)|docker\s+(?:buildx\s+|compose\s+)?(?:build|bake))(?:$|[^\w-])";
/// The text of a privileged job, or of a script it runs, that names a build tool and runs none.
const BUILD_TOOL_TEXT: &[&str] = &[
    "zig and cargo-zigbuild as the repository pins them",
    "does not exist (make rust-release-binaries)",
];
/// The image target that compiles nothing: it COPYs the binaries.
const COPYING_TARGET: &str = "--target prebuilt ";
/// The image tests, whose other tiers build: a privileged job runs only the smoke tier.
const IMAGE_TEST: &str = "scripts/image-test.sh";
/// The actions a build needs and a publisher does not.
const BUILD_ACTIONS: &[&str] = &[
    "/setup-zigbuild@",
    "swatinem/rust-cache@",
    "actions/cache@",
    "actions/cache/",
    "actions/setup-node@",
    "actions/setup-go@",
    "/toolchain-recover@",
    "/toolchain-record@",
    "dtolnay/rust-toolchain@",
];
/// The actions that restore from the Actions cache unless an input turns it off, with that input. A
/// job that runs third-party code can write the cache, so a privileged job restores nothing.
const DEFAULT_CACHES: &[(&str, &str)] = &[
    ("docker/setup-qemu-action@", "cache-image"),
    ("docker/setup-buildx-action@", "cache-binary"),
];
/// The inputs that turn a cache on.
const CACHE_INPUTS: &[&str] = &["cache", "cache-from", "cache-to"];

/// An edit of the parsed workflow.
type Edit<'edit> = &'edit dyn Fn(&mut Value);
/// A change of the files the assembling step finds.
type Tamper<'tamper> = &'tamper dyn Fn(&ScratchRepo);
/// The text of a repository file.
type Read<'read> = &'read dyn Fn(&str) -> String;

fn read(file: &str) -> String {
    meta::repo().read(file)
}

fn release() -> Value {
    yaml::parse(RELEASE_WORKFLOW, &read(RELEASE_WORKFLOW))
        .unwrap_or_else(|problem| panic!("{problem}"))
}

fn steps(job: &Value) -> &[Value] {
    job["steps"].as_array().map_or(&[], Vec::as_slice)
}

fn name_of(step: &Value) -> &str {
    step["name"].as_str().unwrap_or("a step with no name")
}

/// Where the step `name` is in the job `job` of `workflow`.
fn position(workflow: &Value, job: &str, name: &str) -> usize {
    steps(&workflow["jobs"][job])
        .iter()
        .position(|step| name_of(step) == name)
        .unwrap_or_else(|| panic!("the {job} job has no step {name:?}"))
}

/// Whether `job` of `workflow` holds anything worth stealing: a token that can write or mint an
/// identity (its own permissions, else the workflow's, else a default that may be either), an
/// environment, or a secret.
fn privileged(workflow: &Value, job: &Value) -> bool {
    let permissions = match (&job["permissions"], &workflow["permissions"]) {
        (Value::Null, inherited) => inherited,
        (own, _) => own,
    };
    let writes = match permissions {
        Value::Object(scopes) => scopes.values().any(|access| access == "write"),
        Value::String(all) => all != "read-all",
        Value::Null | Value::Bool(_) | Value::Number(_) | Value::Array(_) => true,
    };
    writes || !job["environment"].is_null() || holds_a_secret(workflow, job)
}

/// Whether a secret reaches `job` of `workflow`: one its own text or the workflow's `env` names, or
/// the ones it passes to a reusable workflow. The read-only token a step gets by itself is none.
fn holds_a_secret(workflow: &Value, job: &Value) -> bool {
    !job["secrets"].is_null() || names_secrets(job) || names_secrets(&workflow["env"])
}

/// Whether an expression anywhere in `node` reads the `secrets` context, whole or in part; GitHub
/// ignores the case of a context's name.
fn names_secrets(node: &Value) -> bool {
    match node {
        Value::Object(map) => map.values().any(names_secrets),
        Value::Array(items) => items.iter().any(names_secrets),
        Value::String(text) => {
            repo_meta::pattern(r"(?is)\$\{\{(?:[^}]|\}[^}])*?\bsecrets\b").is_match(text)
        }
        Value::Null | Value::Bool(_) | Value::Number(_) => false,
    }
}

/// The script of the step `name` of the job `job`.
fn script_of(workflow: &Value, job: &str, name: &str) -> String {
    steps(&workflow["jobs"][job])[position(workflow, job, name)]["run"]
        .as_str()
        .unwrap_or_else(|| panic!("{name:?} runs nothing"))
        .to_owned()
}

/// The commands of a shell `script`, one per line: the comments dropped, and each line that ends
/// in a backslash joined to the next.
fn commands(script: &str) -> Vec<String> {
    let code: Vec<&str> = script
        .lines()
        .filter(|line| !line.trim_start().starts_with('#'))
        .collect();
    code.join("\n")
        .replace("\\\n", " ")
        .lines()
        .map(str::to_owned)
        .collect()
}

/// Whether the docker command `rest` starts with builds the target that COPYs the binaries, and no
/// other: the one `--target` up to the end of the line is its own.
fn copies_only(rest: &str) -> bool {
    let own = rest.split([';', '&', '|', ')', '`']).next().unwrap_or(rest);
    own.contains(COPYING_TARGET) && rest.matches("--target").count() == 1
}

/// Every build tool a command of `script` names, but an image build of the target that COPYs the
/// binaries, and every run of the image tests that builds: in another tier than smoke, or from
/// source.
fn script_problems(at: &str, script: &str) -> Vec<String> {
    let tool = repo_meta::pattern(BUILD_TOOL);
    let mut problems = Vec::new();
    for command in commands(script) {
        let code = BUILD_TOOL_TEXT
            .iter()
            .fold(command.clone(), |code, text| code.replace(text, ""));
        // Each search starts at the end of the last name, not of its match, which holds the
        // separator the next name may need.
        let mut from = 0;
        while let Some(found) = tool.captures_at(&code, from).and_then(|all| all.get(1)) {
            let name = found.as_str();
            if !(name.starts_with("docker")
                && name.ends_with("build")
                && copies_only(&code[found.start()..]))
            {
                problems.push(format!("{at} runs {name}"));
            }
            from = found.end();
        }
        let runs = code.matches("image-test.sh").count();
        if runs > 0
            && (code.matches("--tier").count() != runs
                || code.matches("--tier smoke ").count() != runs
                || code.contains("--source-build"))
        {
            problems.push(format!("{at} runs {IMAGE_TEST} in a tier that builds"));
        }
    }
    problems
}

/// Every build step in a privileged job of `workflow`: a command that names a build tool, in the
/// step or in a repository script it runs (`read` gives its text), an action only a build needs, an
/// image build of any target but the one that COPYs the binaries, or a cache, which would hand it
/// what another job's build wrote.
fn build_step_problems(workflow: &Value, read: Read) -> Vec<String> {
    let repository_script = repo_meta::pattern(r"\bscripts/[\w./-]+\.sh\b");
    let mut problems = Vec::new();
    for (job_name, job) in workflow["jobs"].as_object().into_iter().flatten() {
        if !privileged(workflow, job) {
            continue;
        }
        let mut scripts = BTreeSet::new();
        for step in steps(job) {
            let at = format!("the privileged {job_name} job's step {:?}", name_of(step));
            let script = step["run"].as_str().unwrap_or_default();
            problems.extend(script_problems(&at, script));
            scripts.extend(
                repository_script
                    .find_iter(&commands(script).join("\n"))
                    .map(|found| found.as_str().to_owned()),
            );
            problems.extend(action_problems(&at, step));
        }
        scripts.remove(IMAGE_TEST);
        for script in scripts {
            let at = format!("the privileged {job_name} job's script {script}");
            let text = read(&script);
            problems.extend(script_problems(&at, &text));
            for called in repository_script.find_iter(&commands(&text).join("\n")) {
                if called.as_str() != IMAGE_TEST {
                    problems.push(format!("{at} runs {}, unread", called.as_str()));
                }
            }
        }
    }
    problems
}

/// What is wrong with the action a privileged `step` uses, if any.
fn action_problems(at: &str, step: &Value) -> Vec<String> {
    let mut problems = Vec::new();
    let uses = step["uses"].as_str().unwrap_or_default().to_lowercase();
    if BUILD_ACTIONS.iter().any(|action| {
        uses.starts_with(action) || (action.starts_with('/') && uses.contains(action))
    }) {
        problems.push(format!("{at} uses {uses}"));
    }
    if uses.starts_with("docker/build-push-action@")
        && step["with"]["target"].as_str() != Some("prebuilt")
    {
        problems.push(format!(
            "{at} builds the image target {}, want prebuilt, which compiles nothing",
            step["with"]["target"]
        ));
    }
    for (action, input) in DEFAULT_CACHES {
        if uses.starts_with(action) && yaml::scalar_text(&step["with"][input]) != "false" {
            problems.push(format!("{at} does not set {input}: false"));
        }
    }
    for input in CACHE_INPUTS {
        let value = &step["with"][input];
        if !value.is_null() && yaml::scalar_text(value) != "false" {
            problems.push(format!("{at} sets {input}"));
        }
    }
    problems
}

/// What is wrong with the job that compiles the binaries: it may read the contents and nothing
/// else, holds no environment, secret or registry login, leaves no token in its checkout, and its
/// only cache is the release's own.
fn build_job_problems(workflow: &Value) -> Vec<String> {
    let job = &workflow["jobs"][BUILD];
    let mut problems = Vec::new();
    let permissions: BTreeMap<&str, &str> = job["permissions"]
        .as_object()
        .into_iter()
        .flatten()
        .map(|(scope, access)| (scope.as_str(), access.as_str().unwrap_or_default()))
        .collect();
    if permissions != BTreeMap::from([("contents", "read")]) {
        problems.push(format!("{BUILD} has permissions {permissions:?}"));
    }
    if !job["environment"].is_null() {
        problems.push(format!("{BUILD} runs in an environment"));
    }
    if holds_a_secret(workflow, job) {
        problems.push(format!("{BUILD} holds a secret"));
    }
    let mut compiles = false;
    for step in steps(job) {
        let uses = step["uses"].as_str().unwrap_or_default().to_lowercase();
        let script = step["run"].as_str().unwrap_or_default();
        compiles |= script.contains(BUILD_COMMAND);
        if uses.starts_with("docker/login-action@") || script.contains("docker login") {
            problems.push(format!("{BUILD} logs in to a registry"));
        }
        if uses.starts_with("actions/checkout@")
            && step["with"]["persist-credentials"] != Value::Bool(false)
        {
            problems.push(format!("{BUILD} keeps its token in the checkout"));
        }
        if uses.starts_with("actions/cache")
            || (uses.starts_with("swatinem/rust-cache@")
                && (step["with"]["prefix-key"] != "release"
                    || !step["with"]["shared-key"].is_null()))
        {
            problems.push(format!(
                "{BUILD} uses a cache that is not the release's own"
            ));
        }
    }
    if !compiles {
        problems.push(format!("{BUILD} does not run {BUILD_COMMAND}"));
    }
    problems
}

/// The parts of the GitHub expression `condition` (its `${{ }}` wrapper removed) joined by
/// `operator` outside parentheses and quotes.
fn top_level<'condition>(condition: &'condition str, operator: &str) -> Vec<&'condition str> {
    let expression = condition.trim();
    let expression = expression
        .strip_prefix("${{")
        .and_then(|inner| inner.strip_suffix("}}"))
        .unwrap_or(expression);
    let mut parts = Vec::new();
    let (mut depth, mut quoted, mut start) = (0_i32, false, 0);
    for (at, character) in expression.char_indices() {
        match character {
            '\'' => quoted = !quoted,
            '(' if !quoted => depth += 1,
            ')' if !quoted => depth -= 1,
            _ if !quoted && depth == 0 && expression[at..].starts_with(operator) && at >= start => {
                parts.push(expression[start..at].trim());
                start = at + operator.len();
            }
            _ => {}
        }
    }
    parts.push(expression[start..].trim());
    parts
}

/// The terms `condition` requires all of: none when a top-level `||` lets it pass without them.
fn required(condition: &str) -> Vec<&str> {
    if top_level(condition, "||").len() > 1 {
        return Vec::new();
    }
    top_level(condition, "&&")
}

/// What is wrong with the conditions: every job after one that can be skipped or fail without
/// stopping the release (the build, and any job with a condition of its own) writes its condition
/// instead of the implicit `success()`; the publisher requires its gates and waits for the build
/// without requiring its success, which a recovery that rebuilds nothing does not need; and it
/// downloads only from a build that succeeded, by the attempt that ran it.
fn condition_problems(workflow: &Value) -> Vec<String> {
    let mut problems = Vec::new();
    let jobs = yaml::jobs(workflow);
    let mut skippable: BTreeSet<&str> = jobs
        .keys()
        .map(String::as_str)
        .filter(|name| *name == BUILD || !workflow["jobs"][*name]["if"].is_null())
        .collect();
    let mut after = BTreeSet::new();
    loop {
        let before = after.len();
        for (name, job) in &jobs {
            if job
                .needs
                .iter()
                .any(|need| skippable.contains(need.as_str()))
            {
                after.insert(name.as_str());
            }
        }
        skippable.extend(&after);
        if after.len() == before {
            break;
        }
    }
    for name in after {
        let condition = workflow["jobs"][name]["if"].as_str().unwrap_or_default();
        let terms = required(condition);
        if !terms.contains(&"always()") && !terms.contains(&"!cancelled()") {
            problems.push(format!(
                "{name} is skipped with a job before it: if: {condition:?}"
            ));
        }
    }

    let publisher = &workflow["jobs"][PUBLISHER];
    let condition = publisher["if"].as_str().unwrap_or_default();
    let needs = jobs.get(PUBLISHER).map_or(&[][..], |job| &job.needs);
    for gate in GATES {
        if !needs.iter().any(|need| need == gate)
            || !required(condition).contains(&format!("needs.{gate}.result == 'success'").as_str())
        {
            problems.push(format!(
                "{PUBLISHER} does not require the success of {gate}"
            ));
        }
    }
    if !needs.iter().any(|need| need == BUILD) {
        problems.push(format!("{PUBLISHER} does not wait for {BUILD}"));
    }
    if condition.contains(&format!("needs.{BUILD}.")) {
        problems.push(format!(
            "{PUBLISHER} depends on the result of {BUILD}, which a recovery that rebuilds nothing \
             must survive"
        ));
    }
    let download = &steps(publisher)[position(workflow, PUBLISHER, DOWNLOAD)];
    let terms = required(download["if"].as_str().unwrap_or_default());
    if !terms.contains(&format!("needs.{BUILD}.result == 'success'").as_str()) {
        problems.push(format!(
            "{DOWNLOAD:?} takes the artifact of a build that failed"
        ));
    }
    if !download["with"]["name"]
        .as_str()
        .is_some_and(|name| name.ends_with(&format!("-${{{{ needs.{BUILD}.outputs.attempt }}}}")))
    {
        problems.push(format!("{DOWNLOAD:?} may take another attempt's artifact"));
    }
    problems
}

/// Whether `step` changes anything outside the run.
fn publishes(step: &Value) -> bool {
    let script = step["run"].as_str().unwrap_or_default();
    step["uses"]
        .as_str()
        .is_some_and(|uses| uses.starts_with("actions/attest"))
        || [
            "release-images.sh git-tag",
            "release-images.sh copy",
            "release-images.sh attest-sign",
            "release-images.sh tag",
            "push origin",
            "cosign sign",
            "imagetools create",
            "gh release create",
            "gh release upload",
            "gh release edit",
        ]
        .iter()
        .any(|command| script.contains(command))
}

/// What is wrong with the publisher's last checks: the wait for the audit, which nothing may skip,
/// comes first, and the step right after it, the first that publishes, is the push of the Git tag,
/// whose own first act is the look at the remote's tags ([`tag_gate_problems`]).
fn order_problems(workflow: &Value) -> Vec<String> {
    let publisher = steps(&workflow["jobs"][PUBLISHER]);
    let audit = position(workflow, PUBLISHER, AUDIT_WAIT);
    let push = position(workflow, PUBLISHER, PUSH_TAG);
    let first = publisher
        .iter()
        .position(publishes)
        .unwrap_or_else(|| panic!("the {PUBLISHER} job publishes nothing"));
    let mut problems = Vec::new();
    let wait = &publisher[audit];
    if !wait["uses"]
        .as_str()
        .is_some_and(|uses| uses.contains("/require-job-success@"))
        || wait["with"]["job"] != "audit"
    {
        problems.push(format!("{AUDIT_WAIT:?} does not wait for the audit"));
    }
    for tolerance in ["if", "continue-on-error"] {
        if !wait[tolerance].is_null() {
            problems.push(format!("the wait for the audit has {tolerance}"));
        }
    }
    if first < audit {
        problems.push(format!(
            "{:?} publishes before the wait for the audit",
            name_of(&publisher[first])
        ));
    } else if first != push || push != audit + 1 {
        problems.push(format!(
            "{PUSH_TAG:?} is not the step right after the wait for the audit and the first to \
             publish"
        ));
    }
    problems
}

/// What is wrong with `release-images.sh git-tag` in the script's text: before it pushes the tag,
/// it reads the remote's release tags, the tag itself and each image's version tag again, in this
/// order.
fn tag_gate_problems(script: &str) -> Vec<String> {
    let body = script
        .split_once("\nstep_git_tag() {\n")
        .and_then(|(_, rest)| rest.split_once("\n}\n"))
        .map(|(body, _)| body)
        .unwrap_or_default();
    let mut at = 0;
    let mut problems = Vec::new();
    // The recovery's own answer comes first and returns, so the last of each is the fresh path's.
    for look in [
        "remote_release_tags",
        "-z \"$(remote_tag_commit ",
        "-z \"$(dest_tag_digest ",
        "push_git_tag ",
    ] {
        match body.rfind(look) {
            Some(found) if found >= at => at = found,
            Some(_) => problems.push(format!("{look} comes too early")),
            None => problems.push(format!("{look} is missing")),
        }
    }
    problems
}

/// What is wrong with the toolchains the tag records: they are recovered, then read, before the
/// build in the job that runs it, and the publisher takes them from there and nowhere else.
fn toolchain_problems(workflow: &Value) -> Vec<String> {
    let job = steps(&workflow["jobs"][BUILD]);
    let compile = position(workflow, BUILD, COMPILE);
    let uses = |action: &str| {
        job.iter().position(|step| {
            step["uses"]
                .as_str()
                .is_some_and(|uses| uses.contains(action))
        })
    };
    let mut problems = Vec::new();
    match (uses("/toolchain-recover@"), uses("/toolchain-record@")) {
        (Some(recover), Some(record)) if recover < record && record < compile => {
            for (at, step) in [("recovers", &job[recover]), ("records", &job[record])] {
                if step["with"]["toolchains"] != "rust,node" || !step["if"].is_null() {
                    problems.push(format!("{BUILD} {at} not always both toolchains"));
                }
            }
        }
        order => problems.push(format!(
            "{BUILD} does not recover and record the toolchains before it compiles: {order:?}"
        )),
    }
    if workflow["jobs"][BUILD]["outputs"]["toolchains"] != "${{ steps.toolchains.outputs.lines }}" {
        problems.push(format!("{BUILD} does not hand its toolchains over"));
    }
    let wanted = "${{ needs.build.outputs.toolchains }}";
    let readers: Vec<&Value> = steps(&workflow["jobs"][PUBLISHER])
        .iter()
        .filter(|step| !step["env"]["TOOLCHAINS"].is_null())
        .collect();
    if !readers.iter().any(|step| name_of(step) == CREATE_TAG) {
        problems.push(format!("{CREATE_TAG:?} records no toolchain"));
    }
    for step in readers {
        if step["env"]["TOOLCHAINS"] != wanted {
            problems.push(format!(
                "{:?} takes its toolchains from {}",
                name_of(step),
                step["env"]["TOOLCHAINS"]
            ));
        }
    }
    problems
}

/// Each list of files in `workflow` that is not every binary of every platform its `env` names:
/// what the build job uploads, what the publisher keeps for debugging (with `checksums.txt`), and
/// what it attests.
fn asset_list_problems(workflow: &Value) -> Vec<String> {
    let words = |name: &str, separator: char| -> Vec<String> {
        workflow["env"][name]
            .as_str()
            .unwrap_or_default()
            .split(separator)
            .map(str::to_owned)
            .collect()
    };
    let wanted: Vec<String> = words("BINARIES", ' ')
        .iter()
        .flat_map(|binary| {
            words("PLATFORMS", ',')
                .into_iter()
                .map(move |platform| format!("dist/{binary}-{}", platform.replace('/', "-")))
        })
        .collect();
    let mut problems = Vec::new();
    if wanted != ASSETS.map(|asset| format!("dist/{asset}")) {
        problems.push(format!("the workflow's env names the binaries {wanted:?}"));
    }
    let with_checksums = [&wanted[..], &["dist/checksums.txt".to_owned()]].concat();
    for (job, step, input, wanted) in [
        (BUILD, UPLOAD, "path", &wanted),
        (
            PUBLISHER,
            "Upload build artifacts (for debugging)",
            "path",
            &with_checksums,
        ),
        (
            PUBLISHER,
            "Check which binaries need an attestation",
            "files",
            &wanted,
        ),
    ] {
        let found: Vec<&str> = steps(&workflow["jobs"][job])[position(workflow, job, step)]["with"]
            [input]
            .as_str()
            .unwrap_or_default()
            .split_whitespace()
            .collect();
        if found != *wanted {
            problems.push(format!("{step:?} lists {found:?}"));
        }
    }
    problems
}

#[test]
fn no_privileged_job_builds() {
    let workflow = release();
    assert!(
        privileged(&workflow, &workflow["jobs"][PUBLISHER]),
        "the {PUBLISHER} job is not read as privileged; the scan would check nothing"
    );
    assert!(
        !privileged(&workflow, &workflow["jobs"][BUILD]),
        "the {BUILD} job is privileged"
    );
    let problems = build_step_problems(&workflow, &read);
    assert!(problems.is_empty(), "{problems:#?}");
}

/// The negative control: each way to build in the publisher, added to the real workflow, is one
/// problem.
#[test]
fn a_build_step_in_the_publisher_is_refused() {
    let run = |script: &str| Value::from_iter([("run", script)]);
    let uses = |action: &str| Value::from_iter([("uses", action)]);
    let configured = |action: &str, input: &str, value: Value| {
        Value::from_iter([
            ("uses", action.into()),
            ("with", Value::from_iter([(input, value)])),
        ])
    };
    let with = |input: &str, value| configured("docker/setup-qemu-action@0", input, value);
    let with_any = |input: &str, value| configured("owner/action@0", input, value);
    for (step, want) in [
        (run("make rust-release-checksums"), "runs make"),
        (run("set -e\nif true; then make -C . x; fi"), "runs make"),
        (run("/usr/bin/make all"), "runs make"),
        (
            run("CARGO_TERM_COLOR=never cargo build --release"),
            "runs cargo",
        ),
        (run("bash -c 'cargo zigbuild'"), "runs cargo"),
        (run("cargo-zigbuild zigbuild"), "runs cargo-zigbuild"),
        (run("zig cc main.c"), "runs zig"),
        (run("npm ci"), "runs npm"),
        (run("docker build ."), "runs docker build"),
        (run("docker buildx build ."), "runs docker buildx build"),
        (
            uses("leinardi/gh-composite-actions/setup-zigbuild@0"),
            "uses leinardi/gh-composite-actions/setup-zigbuild@0",
        ),
        (uses("Swatinem/rust-cache@0"), "uses swatinem/rust-cache@0"),
        (
            uses("actions/cache/restore@0"),
            "uses actions/cache/restore@0",
        ),
        (
            uses("leinardi/gh-composite-actions/toolchain-recover@0"),
            "uses leinardi/gh-composite-actions/toolchain-recover@0",
        ),
        (uses("docker/build-push-action@0"), "want prebuilt"),
        (
            uses("docker/setup-qemu-action@0"),
            "does not set cache-image: false",
        ),
        (
            uses("docker/setup-buildx-action@0"),
            "does not set cache-binary: false",
        ),
        (
            with("cache-image", true.into()),
            "does not set cache-image: false",
        ),
        (with_any("cache-from", "type=gha".into()), "sets cache-from"),
        (with_any("cache", true.into()), "sets cache"),
    ] {
        let mut workflow = release();
        push_step(&mut workflow, PUBLISHER, step.clone());
        let problems = build_step_problems(&workflow, &read);
        assert_eq!(problems.len(), 1, "{step}: {problems:#?}");
        assert!(problems[0].contains(want), "{step}: {problems:#?}");
    }
    // A comment and a message that only name a tool are no build.
    let mut workflow = release();
    push_step(
        &mut workflow,
        PUBLISHER,
        run("# make would fetch code\ndocker buildx imagetools inspect x"),
    );
    assert_eq!(build_step_problems(&workflow, &read), Vec::<String>::new());
}

/// The negative control of the two exemptions, the image build that COPYs the binaries and the smoke
/// tier: what else the line does, another target and a build from source are each one problem.
#[test]
fn a_build_beside_an_exempt_command_is_refused() {
    for (script, want) in [
        (
            "docker buildx build \\\n  --target runtime .",
            "runs docker buildx build",
        ),
        (
            "scripts/image-test.sh --tier full --image x",
            "in a tier that builds",
        ),
        (
            "scripts/image-test.sh --tier smoke --tier full --image x",
            "in a tier that builds",
        ),
        (
            "scripts/image-test.sh --tier smoke --source-build \
                 deployments/docker/controller.Dockerfile --image x",
            "in a tier that builds",
        ),
        (
            "docker buildx build --target prebuilt . && cargo build --release",
            "runs cargo",
        ),
        (
            "docker buildx build --target prebuilt . ; make rust-release-binaries",
            "runs make",
        ),
        (
            "docker buildx build --target prebuilt .;make all",
            "runs make",
        ),
        (
            "docker buildx build --target prebuilt --target build .",
            "runs docker buildx build",
        ),
        (
            "docker buildx build . && echo --target prebuilt .",
            "runs docker buildx build",
        ),
    ] {
        let mut workflow = release();
        push_step(
            &mut workflow,
            PUBLISHER,
            Value::from_iter([("run", script)]),
        );
        let problems = build_step_problems(&workflow, &read);
        assert_eq!(problems.len(), 1, "{script}: {problems:#?}");
        assert!(problems[0].contains(want), "{script}: {problems:#?}");
    }
}

/// The negative control of the scripts a privileged job runs, on altered copies of the real
/// packaging script: an image build of another target, the image tests in another tier, a build
/// tool, and another script, which the check would not read.
#[test]
fn a_build_in_the_packaging_script_is_refused() {
    let workflow = release();
    for (from, to, want) in [
        (
            "--target prebuilt ",
            "--target runtime ",
            "runs docker buildx build",
        ),
        ("--tier smoke ", "--tier full ", "in a tier that builds"),
        (
            "\nstep_scan() {\n",
            "\nstep_scan() {\n  cargo build --release\n",
            "runs cargo",
        ),
        (
            "\nstep_scan() {\n",
            "\nstep_scan() {\n  scripts/sqlx-prepare.sh\n",
            "runs scripts/sqlx-prepare.sh, unread",
        ),
    ] {
        let problems = build_step_problems(&workflow, &|file| {
            let text = read(file);
            let altered = text.replacen(from, to, 1);
            assert_ne!(altered, text, "{from:?} is gone from {file}");
            altered
        });
        assert_eq!(problems.len(), 1, "{to:?}: {problems:#?}");
        assert!(problems[0].contains(want), "{to:?}: {problems:#?}");
    }
}

/// The negative control of what counts as privileged: the build job, given any one thing worth
/// stealing, is refused its own build.
#[test]
fn a_build_job_with_access_is_refused() {
    let edits: [(&str, Edit); 5] = [
        ("a write", &|workflow| {
            workflow["jobs"][BUILD]["permissions"]["packages"] = "write".into();
        }),
        ("an identity", &|workflow| {
            workflow["jobs"][BUILD]["permissions"]["id-token"] = "write".into();
        }),
        ("every write", &|workflow| {
            workflow["jobs"][BUILD]["permissions"] = "write-all".into();
        }),
        ("an environment", &|workflow| {
            workflow["jobs"][BUILD]["environment"] = "release".into();
        }),
        ("inherited secrets", &|workflow| {
            workflow["jobs"][BUILD]["secrets"] = "inherit".into();
        }),
    ];
    for (name, edit) in edits {
        let mut workflow = release();
        edit(&mut workflow);
        assert_privileged_build(name, &workflow);
    }
    for expression in [
        "${{ secrets.TOKEN }}",
        "${{ Secrets.TOKEN }}",
        "${{ secrets['TOKEN'] }}",
        "${{ toJSON(secrets) }}",
        "${{ format('{0}',\nsecrets.TOKEN) }}",
    ] {
        let mut workflow = release();
        workflow["jobs"][BUILD]["env"]["TOKEN"] = expression.into();
        assert_privileged_build(expression, &workflow);
        let mut workflow = release();
        workflow["env"]["TOKEN"] = expression.into();
        assert_privileged_build(&format!("{expression} for every job"), &workflow);
    }
    // Text that only says the word reads no secret.
    let mut workflow = release();
    workflow["env"]["NOTE"] = "${{ github.sha }} holds no secrets".into();
    assert!(!privileged(&workflow, &workflow["jobs"][BUILD]));
}

/// The build job of `workflow` is read as privileged, and that is its one problem.
fn assert_privileged_build(name: &str, workflow: &Value) {
    assert!(
        build_step_problems(workflow, &read)
            .iter()
            .any(|problem| problem.contains("the privileged build job")
                && problem.ends_with("runs make")),
        "{name} is not read as privileged"
    );
    let problems = build_job_problems(workflow);
    assert_eq!(problems.len(), 1, "{name}: {problems:#?}");
}

#[test]
fn the_build_job_holds_nothing() {
    let problems = build_job_problems(&release());
    assert!(problems.is_empty(), "{problems:#?}");
}

/// The negative control of the rest of the build job's rules.
#[test]
fn a_build_job_that_shares_state_is_refused() {
    let step = |workflow: &mut Value, action: &str| -> usize {
        steps(&workflow["jobs"][BUILD])
            .iter()
            .position(|step| {
                step["uses"]
                    .as_str()
                    .is_some_and(|uses| uses.starts_with(action))
            })
            .unwrap_or_else(|| panic!("the {BUILD} job has no {action} step"))
    };
    let edits: [(&str, Edit); 5] = [
        ("has permissions {}", &|workflow| {
            workflow["jobs"][BUILD]["permissions"] = Value::Null;
        }),
        ("logs in to a registry", &|workflow| {
            let login = Value::from_iter([("uses", "docker/login-action@0")]);
            push_step(workflow, BUILD, login);
        }),
        ("keeps its token in the checkout", &|workflow| {
            let at = step(workflow, "actions/checkout@");
            workflow["jobs"][BUILD]["steps"][at]["with"]["persist-credentials"] = Value::Null;
        }),
        ("a cache that is not the release's own", &|workflow| {
            let at = step(workflow, "Swatinem/rust-cache@");
            workflow["jobs"][BUILD]["steps"][at]["with"] =
                Value::from_iter([("shared-key", "ci-static")]);
        }),
        ("does not run make rust-release-binaries", &|workflow| {
            let at = position(workflow, BUILD, COMPILE);
            workflow["jobs"][BUILD]["steps"][at]["run"] = "true".into();
        }),
    ];
    for (want, edit) in edits {
        let mut workflow = release();
        edit(&mut workflow);
        let problems = build_job_problems(&workflow);
        assert_eq!(problems.len(), 1, "{want}: {problems:#?}");
        assert!(problems[0].contains(want), "{want}: {problems:#?}");
    }
}

#[test]
fn the_conditions_hold_for_every_trigger_and_recovery() {
    let problems = condition_problems(&release());
    assert!(problems.is_empty(), "{problems:#?}");
}

/// The negative control: each altered condition is one problem, but for the top-level `||`, which
/// voids every term of the publisher's, and a condition on the first job, which the two after it
/// with none of their own miss.
#[test]
fn a_condition_that_skips_or_publishes_too_much_is_refused() {
    let replace = |value: &mut Value, from: &str, to: &str| {
        let text = value.as_str().unwrap_or_default().to_owned();
        assert!(text.contains(from), "{from:?} is gone from {text:?}");
        *value = text.replacen(from, to, 1).into();
    };
    let edits: [(&str, usize, Edit); 9] = [
        ("build is skipped with a job before it", 1, &|workflow| {
            workflow["jobs"]["ci-green"]["if"] = "inputs.version != ''".into();
        }),
        ("ci-green is skipped with a job before it", 2, &|workflow| {
            workflow["jobs"]["guard"]["if"] = "inputs.version != ''".into();
        }),
        ("release is skipped with a job before it", 1, &|workflow| {
            replace(
                &mut workflow["jobs"][PUBLISHER]["if"],
                "!cancelled() && ",
                "",
            );
        }),
        ("does not require the success of ci-green", 1, &|workflow| {
            replace(
                &mut workflow["jobs"][PUBLISHER]["if"],
                " && needs.ci-green.result == 'success'",
                "",
            );
        }),
        ("does not require the success of guard", 3, &|workflow| {
            replace(
                &mut workflow["jobs"][PUBLISHER]["if"],
                "${{ ",
                "${{ github.event_name == 'push' || ",
            );
        }),
        ("depends on the result of build", 1, &|workflow| {
            replace(
                &mut workflow["jobs"][PUBLISHER]["if"],
                " }}",
                " && needs.build.result == 'success' }}",
            );
        }),
        ("does not wait for build", 1, &|workflow| {
            workflow["jobs"][PUBLISHER]["needs"] = GATES.iter().copied().collect();
        }),
        (
            "takes the artifact of a build that failed",
            1,
            &|workflow| {
                let at = position(workflow, PUBLISHER, DOWNLOAD);
                replace(
                    &mut workflow["jobs"][PUBLISHER]["steps"][at]["if"],
                    " && needs.build.result == 'success'",
                    "",
                );
            },
        ),
        ("may take another attempt's artifact", 1, &|workflow| {
            let at = position(workflow, PUBLISHER, DOWNLOAD);
            replace(
                &mut workflow["jobs"][PUBLISHER]["steps"][at]["with"]["name"],
                "-${{ needs.build.outputs.attempt }}",
                "",
            );
        }),
    ];
    for (want, count, edit) in edits {
        let mut workflow = release();
        edit(&mut workflow);
        let problems = condition_problems(&workflow);
        assert_eq!(problems.len(), count, "{want}: {problems:#?}");
        assert!(
            problems.iter().any(|problem| problem.contains(want)),
            "{want}: {problems:#?}"
        );
    }
}

#[test]
fn the_last_checks_come_right_before_publishing() {
    let problems = order_problems(&release());
    assert!(problems.is_empty(), "{problems:#?}");
    let problems = tag_gate_problems(&read("scripts/release-images.sh"));
    assert!(problems.is_empty(), "{problems:#?}");
}

/// The negative control: a step that publishes moved before the wait for the audit, one moved
/// before the tag, a step between the wait and the tag, and a wait a condition can skip, a failure
/// passes, or another job satisfies.
#[test]
fn a_late_or_optional_last_check_is_refused() {
    let before = |workflow: &mut Value, name: &str, anchor: &str| {
        let at = position(workflow, PUBLISHER, name);
        let to = position(workflow, PUBLISHER, anchor);
        let list = workflow["jobs"][PUBLISHER]["steps"]
            .as_array_mut()
            .unwrap_or_else(|| panic!("the {PUBLISHER} job has no steps"));
        let step = list.remove(at);
        list.insert(to, step);
    };
    let edits: [(&str, Edit); 7] = [
        ("\"Push the Git tag\" publishes before", &|workflow| {
            before(workflow, PUSH_TAG, AUDIT_WAIT);
        }),
        (
            "\"Attest the release binaries\" publishes before",
            &|workflow| {
                before(workflow, "Attest the release binaries", AUDIT_WAIT);
            },
        ),
        ("is not the step right after", &|workflow| {
            before(workflow, "Copy the new images by digest", PUSH_TAG);
        }),
        ("is not the step right after", &|workflow| {
            before(workflow, "Scan the reused images", PUSH_TAG);
        }),
        ("the wait for the audit has if", &|workflow| {
            let at = position(workflow, PUBLISHER, AUDIT_WAIT);
            workflow["jobs"][PUBLISHER]["steps"][at]["if"] = "inputs.dry_run".into();
        }),
        (
            "the wait for the audit has continue-on-error",
            &|workflow| {
                let at = position(workflow, PUBLISHER, AUDIT_WAIT);
                workflow["jobs"][PUBLISHER]["steps"][at]["continue-on-error"] = true.into();
            },
        ),
        ("does not wait for the audit", &|workflow| {
            let at = position(workflow, PUBLISHER, AUDIT_WAIT);
            workflow["jobs"][PUBLISHER]["steps"][at]["with"]["job"] = "guard".into();
        }),
    ];
    for (want, edit) in edits {
        let mut workflow = release();
        edit(&mut workflow);
        let problems = order_problems(&workflow);
        assert_eq!(problems.len(), 1, "{want}: {problems:#?}");
        assert!(problems[0].contains(want), "{want}: {problems:#?}");
    }
}

/// The negative control of the script's own gate: the push before the last look at the remote, and
/// a look that is gone.
#[test]
fn a_tag_pushed_before_the_last_look_is_refused() {
    let script = read("scripts/release-images.sh");
    let push = "  push_git_tag \"${version}\"\n";
    let look = "  highest=\"$( (remote_release_tags";
    for text in [push, look] {
        assert_eq!(script.matches(text).count(), 1, "{text:?}");
    }
    let early = script
        .replace(push, "")
        .replace(look, &format!("{push}{look}"));
    assert_eq!(tag_gate_problems(&early).len(), 1);
    let blind = script.replace("remote_release_tags &&", "true &&");
    assert_eq!(tag_gate_problems(&blind).len(), 1);
}

#[test]
fn the_tag_records_the_toolchains_of_the_build() {
    let problems = toolchain_problems(&release());
    assert!(problems.is_empty(), "{problems:#?}");
}

/// The negative control: toolchains recorded after the build, or only one of them, and a tag that
/// takes its record from its own job, which another runner image may give another Node patch.
#[test]
fn another_jobs_toolchains_are_refused() {
    let edits: [(&str, Edit); 4] = [
        ("before it compiles", &|workflow| {
            let at = position(workflow, BUILD, "Record the toolchains");
            let list = workflow["jobs"][BUILD]["steps"]
                .as_array_mut()
                .unwrap_or_else(|| panic!("the {BUILD} job has no steps"));
            let step = list.remove(at);
            list.push(step);
        }),
        ("recovers not always both toolchains", &|workflow| {
            let at = position(workflow, BUILD, "Recover the recorded toolchains");
            workflow["jobs"][BUILD]["steps"][at]["with"]["toolchains"] = "rust".into();
        }),
        ("does not hand its toolchains over", &|workflow| {
            workflow["jobs"][BUILD]["outputs"]["toolchains"] = Value::Null;
        }),
        ("takes its toolchains from", &|workflow| {
            let at = position(workflow, PUBLISHER, CREATE_TAG);
            workflow["jobs"][PUBLISHER]["steps"][at]["env"]["TOOLCHAINS"] =
                "${{ steps.toolchains.outputs.lines }}".into();
        }),
    ];
    for (want, edit) in edits {
        let mut workflow = release();
        edit(&mut workflow);
        let problems = toolchain_problems(&workflow);
        assert_eq!(problems.len(), 1, "{want}: {problems:#?}");
        assert!(problems[0].contains(want), "{want}: {problems:#?}");
    }
}

#[test]
fn every_binary_of_every_platform_is_handed_over() {
    let problems = asset_list_problems(&release());
    assert!(problems.is_empty(), "{problems:#?}");
}

/// The negative control: a binary missing from each list, and one the lists do not know.
#[test]
fn a_list_without_a_binary_is_refused() {
    for (job, step, input) in [
        (BUILD, UPLOAD, "path"),
        (PUBLISHER, "Upload build artifacts (for debugging)", "path"),
        (
            PUBLISHER,
            "Check which binaries need an attestation",
            "files",
        ),
    ] {
        let mut workflow = release();
        let at = position(&workflow, job, step);
        let list = &mut workflow["jobs"][job]["steps"][at]["with"][input];
        let shorter = list
            .as_str()
            .unwrap_or_default()
            .replace("dist/agent-linux-arm64\n", "");
        *list = shorter.into();
        assert_eq!(asset_list_problems(&workflow).len(), 1, "{step}");
    }
    let mut workflow = release();
    workflow["env"]["BINARIES"] = "controller agent helper".into();
    assert_eq!(asset_list_problems(&workflow).len(), 4);
}

fn push_step(workflow: &mut Value, job: &str, step: Value) {
    workflow["jobs"][job]["steps"]
        .as_array_mut()
        .unwrap_or_else(|| panic!("the {job} job has no steps"))
        .push(step);
}

const TAG: &str = "v1.2.3";
const COMMIT: &str = "0123456789abcdef0123456789abcdef01234567";
/// The `gh` the steps find: the assets of the release are the files of `assets/`, no directory is
/// no release, `gh-error` holds what any other failed lookup says, and `unattested` names an asset
/// without this workflow's attestation for this commit.
const FAKE_GH: &str = r#"#!/usr/bin/env bash
set -euo pipefail
echo "$*" >> gh-calls
case "$1 $2" in
  "release view")
    if [ -f gh-error ]; then cat gh-error >&2; exit 1; fi
    if [ ! -d assets ]; then echo "release not found" >&2; exit 1; fi
    ls assets
    ;;
  "release download")
    [ "$3 $4 $6" = "$TAG --pattern --dir" ]
    cp "assets/$5" "$7/"
    ;;
  "attestation verify")
    [ "${*:4}" = "--repo leinardi/runhold --signer-workflow $SIGNER_WORKFLOW --source-ref refs/heads/main --source-digest $GITHUB_SHA" ]
    [ ! -f unattested ] || [ "$(basename "$3")" != "$(cat unattested)" ]
    ;;
  *) exit 2 ;;
esac
"#;

/// What the publisher finds: the mode `release-images.sh` decided, whether this is a dry run, the
/// assets of the GitHub release, when there is one, and how the build job ended.
#[derive(Clone, Copy, Debug)]
struct State<'state> {
    mode: &'state str,
    dry_run: bool,
    published: Option<&'state [&'state str]>,
    build_result: &'state str,
}

/// Runs `script`, a step of the workflow, as `name` in `dir` with the workflow's own settings and
/// `environment`: whether it passed, and its output.
fn run_step(dir: &ScratchRepo, name: &str, environment: &str, script: &str) -> (bool, String) {
    let workflow = release();
    let setting = |name: &str| {
        workflow["env"][name]
            .as_str()
            .unwrap_or_default()
            .to_owned()
    };
    dir.write(
        &format!("{name}.sh"),
        &format!(
            "export BINARIES='{}' PLATFORMS='{}' SIGNER_WORKFLOW='{}' TAG={TAG} GITHUB_SHA={COMMIT}\n\
             export PUBLISHED=published BUILT=built GITHUB_OUTPUT={name}-output LC_ALL=C\n\
             export PATH=\"$PWD/bin:$PATH\" {environment}\n{script}",
            setting("BINARIES"),
            setting("PLATFORMS"),
            setting("SIGNER_WORKFLOW"),
        ),
    );
    dir.run(Path::new("bash"), &[&format!("{name}.sh")])
}

/// Runs the steps that choose and assemble the binaries in `state`, where a built binary reads
/// "built ASSET" and a published one "published ASSET". The built ones are there however the build
/// job ended, as an earlier attempt's could be, and `tamper` changes the files before the steps
/// run. The directory they ran in, or the output of the one that failed.
fn assemble(state: &State, tamper: Tamper) -> Result<ScratchRepo, String> {
    let workflow = release();
    let dir = ScratchRepo::new();
    dir.write("bin/gh", FAKE_GH);
    let (passed, output) = dir.run(Path::new("chmod"), &["0755", "bin/gh"]);
    assert!(passed, "{output}");
    for asset in ASSETS {
        dir.write(&format!("dist/{asset}"), &format!("built {asset}\n"));
    }
    if let Some(published) = state.published {
        dir.write("assets/checksums.txt", "");
        for asset in published {
            dir.write(&format!("assets/{asset}"), &format!("published {asset}\n"));
        }
    }
    // The digests are the build job's output: recorded by its own step, and empty unless it passed.
    let (passed, output) = run_step(&dir, "record", "", &script_of(&workflow, BUILD, RECORD));
    assert!(passed, "{output}");
    let (passed, output) = dir.run(Path::new("mv"), &["dist", "built"]);
    assert!(passed, "{output}");
    let recorded = dir.read("record-output");
    let sums = recorded
        .strip_prefix("sha256sums<<EOF\n")
        .and_then(|text| text.strip_suffix("\nEOF\n"))
        .unwrap_or_else(|| panic!("the output is not one sha256sums value: {recorded}"));
    let sums = if state.build_result == "success" {
        sums
    } else {
        ""
    };
    tamper(&dir);

    let environment = format!("MODE={} DRY_RUN={}", state.mode, state.dry_run);
    let choose = script_of(&workflow, PUBLISHER, CHOOSE);
    let (passed, output) = run_step(&dir, "choose", &environment, &choose);
    if !passed {
        return Err(output);
    }
    let chosen = dir.read("choose-output");
    let rebuild = chosen
        .trim_end()
        .strip_prefix("rebuild=")
        .unwrap_or_else(|| panic!("the output is not one rebuild value: {chosen}"));
    let environment = format!(
        "REBUILD='{rebuild}' BUILD_RESULT='{}' BUILT_SHA256SUMS='{sums}'",
        state.build_result
    );
    let script = script_of(&workflow, PUBLISHER, ASSEMBLE);
    let (passed, output) = run_step(&dir, "assemble", &environment, &script);
    if passed { Ok(dir) } else { Err(output) }
}

/// `dist/` in `dir` holds `from_build` as built and every other binary as published, each
/// executable, and the checksums of all of them.
fn assert_assembled(state: &State, dir: &ScratchRepo, from_build: &[&str]) {
    assert_eq!(
        dir.read("choose-output"),
        format!("rebuild={}\n", from_build.join(" ")),
        "{state:?}"
    );
    for asset in ASSETS {
        let path = format!("dist/{asset}");
        let source = if from_build.contains(&asset) {
            "built"
        } else {
            "published"
        };
        assert_eq!(dir.read(&path), format!("{source} {asset}\n"), "{state:?}");
        let mode = std::fs::metadata(dir.path().join(&path))
            .unwrap_or_else(|error| panic!("{path}: {error}"))
            .permissions()
            .mode();
        assert_eq!(mode & 0o777, 0o755, "{path}");
    }
    let command = format!("cd dist && sha256sum {}", ASSETS.join(" "));
    let (passed, checksums) = dir.run(Path::new("bash"), &["-c", &command]);
    assert!(passed, "{checksums}");
    assert_eq!(dir.read("dist/checksums.txt"), checksums, "{state:?}");
}

/// Every state a run can publish from: a fresh release and a dry run, which take every binary from
/// the build and ask GitHub nothing; a recovery with images still to publish; one that lacks any
/// single binary, where the published ones win over those just built; and one that rebuilds
/// nothing, however the build job ended.
#[test]
fn every_recoverable_state_assembles_the_binaries() {
    let state = |mode, published, build_result| State {
        mode,
        dry_run: false,
        published,
        build_result,
    };
    let dry_run = State {
        dry_run: true,
        ..state("fresh", Some(&ASSETS[..]), "success")
    };
    for state in [state("fresh", None, "success"), dry_run] {
        let dir = assemble(&state, &|_| ()).unwrap_or_else(|output| panic!("{state:?}: {output}"));
        assert_assembled(&state, &dir, &ASSETS);
        assert!(!dir.path().join("gh-calls").exists(), "{state:?} ran gh");
    }
    let mut cases = vec![
        (state("publish", None, "success"), ASSETS.to_vec()),
        (state("publish", Some(&[]), "success"), ASSETS.to_vec()),
        (state("reuse", None, "success"), ASSETS.to_vec()),
    ];
    let others =
        ASSETS.map(|missing| ASSETS.map(|asset| if asset == missing { "" } else { asset }));
    let others = others.map(|assets| {
        assets
            .into_iter()
            .filter(|asset| !asset.is_empty())
            .collect()
    });
    let others: [Vec<&str>; 4] = others;
    for (missing, published) in ASSETS.iter().zip(&others) {
        for mode in ["publish", "reuse"] {
            cases.push((state(mode, Some(published), "success"), vec![*missing]));
        }
    }
    for build_result in ["success", "failure", "cancelled", "skipped"] {
        for mode in ["publish", "reuse"] {
            cases.push((state(mode, Some(&ASSETS), build_result), Vec::new()));
        }
    }
    for (state, from_build) in cases {
        let dir = assemble(&state, &|_| ()).unwrap_or_else(|output| panic!("{state:?}: {output}"));
        assert_assembled(&state, &dir, &from_build);
    }
}

/// The negative control: a binary that must come from the build stops the run when that job did not
/// succeed, even beside an earlier attempt's, and when it is not the one the job recorded, or is
/// missing.
#[test]
fn a_binary_the_build_job_did_not_hand_over_is_refused() {
    for build_result in ["failure", "cancelled", "skipped", ""] {
        for (mode, published) in [("fresh", None), ("reuse", Some(&ASSETS[..3]))] {
            let state = State {
                mode,
                dry_run: false,
                published,
                build_result,
            };
            let output = assemble(&state, &|_| ()).expect_err("an earlier attempt's binary passed");
            let want = format!("which ended '{build_result}'");
            assert!(output.contains(&want), "{state:?}: {output}");
        }
    }
    let fresh = State {
        mode: "fresh",
        dry_run: false,
        published: None,
        build_result: "success",
    };
    for asset in ASSETS {
        let file = format!("built/{asset}");
        let tampers: [(&str, Tamper); 2] = [
            ("is not the one the build job recorded", &|dir| {
                dir.write(&file, "other bytes\n");
            }),
            ("No such file or directory", &|dir| {
                std::fs::remove_file(dir.path().join(&file))
                    .unwrap_or_else(|error| panic!("{file}: {error}"));
            }),
        ];
        for (want, tamper) in tampers {
            let output = assemble(&fresh, tamper).expect_err("a binary nobody recorded passed");
            assert!(output.contains(want), "{asset}: {want}: {output}");
        }
    }
}

/// The negative control of the published binaries: one without this workflow's attestation for this
/// commit stops the run, and so does a lookup that failed, which never reads as "nothing
/// published".
#[test]
fn a_published_binary_that_cannot_be_trusted_is_refused() {
    for mode in ["publish", "reuse"] {
        let state = State {
            mode,
            dry_run: false,
            published: Some(&ASSETS),
            build_result: "success",
        };
        for asset in ASSETS {
            let result = assemble(&state, &|dir| dir.write("unattested", asset));
            assert!(result.is_err(), "{mode}: {asset} has no attestation");
        }
        let output = assemble(&state, &|dir| dir.write("gh-error", "HTTP 502"))
            .expect_err("a failed lookup passed");
        assert!(output.contains("Could not tell whether"), "{output}");
    }
}

/// `checksums.txt` lists the binaries in the order make-common writes them, so a recovery of a
/// release made with `make rust-release-checksums` finds the published file byte for byte.
#[test]
fn the_checksums_keep_make_commons_order() {
    let output = Command::new("make")
        .current_dir(meta::repo().path("."))
        .args(["--no-print-directory", "-n", "rust-release-checksums"])
        .env_remove("MAKEFLAGS")
        .env_remove("MFLAGS")
        .env_remove("MAKELEVEL")
        .env_remove("MAKEOVERRIDES")
        .output()
        .unwrap_or_else(|error| panic!("run make: {error}"));
    let recipe = String::from_utf8_lossy(&output.stdout);
    let wanted = format!(
        "sha256sum {} > checksums.txt",
        ASSETS.map(|asset| format!("\"{asset}\"")).join(" ")
    );
    assert!(
        output.status.success() && recipe.contains(&wanted),
        "{recipe}{}",
        String::from_utf8_lossy(&output.stderr)
    );
}

/// The new tag's annotation carries both toolchains under its title, and a record that a recovery
/// could not read back makes no tag.
#[test]
fn the_tag_is_made_only_with_a_readable_record() {
    let script = script_of(&release(), PUBLISHER, CREATE_TAG);
    let create = |toolchains: &str| {
        let dir = ScratchRepo::new();
        dir.git(&["commit", "-q", "--allow-empty", "-m", "test(meta): scratch"]);
        let environment = format!("RUNNER_TEMP=. TOOLCHAINS='{toolchains}'");
        let (passed, output) = run_step(&dir, "tag", &environment, &script);
        let (_, annotation) = dir.run(
            Path::new("git"),
            &["tag", "-l", "--format=%(contents)", TAG],
        );
        (passed, output, annotation.trim().to_owned())
    };
    let record = "Rust: 1.98.1\nNode: v24.1.0";
    let (passed, output, annotation) = create(record);
    assert!(passed, "{output}");
    assert_eq!(annotation, format!("runhold {TAG}\n\n{record}"));
    for record in [
        "",
        "Rust: 1.98.1",
        "Node: v24.1.0",
        "Rust: 1.98.1\nNode: 24",
        "Rust: 1.98.1\nNode: v24.1.0\nNode: v24.2.0",
    ] {
        let (passed, output, annotation) = create(record);
        assert!(!passed && annotation.is_empty(), "{record:?}: {output}");
        assert!(
            output.contains("Nothing was tagged"),
            "{record:?}: {output}"
        );
    }
}

/// A tag the guard did not see stops the run: the build did not use the toolchains it records. A
/// fresh release and a recovery the guard resolved go on, and a dry run judges the real mode.
#[test]
fn a_tag_the_build_did_not_see_is_refused() {
    let script = script_of(&release(), PUBLISHER, "Refuse a tag the build did not see");
    for (mode, recovery, want) in [
        ("fresh", "false", true),
        ("publish", "true", true),
        ("reuse", "true", true),
        ("publish", "false", false),
        ("reuse", "false", false),
        ("reuse", "", false),
    ] {
        for dry_run in [false, true] {
            let dir = ScratchRepo::new();
            dir.write("real-mode/mode", &format!("{mode}\n"));
            let step_mode = if dry_run { "fresh" } else { mode };
            let environment =
                format!("RUNNER_TEMP=. MODE={step_mode} DRY_RUN={dry_run} RECOVERY='{recovery}'");
            let (passed, output) = run_step(&dir, "guard-tag", &environment, &script);
            assert_eq!(passed, want, "{mode} {recovery:?} {dry_run}: {output}");
        }
    }
    // It comes before anything is chosen from the build.
    let workflow = release();
    assert!(
        position(&workflow, PUBLISHER, "Refuse a tag the build did not see")
            < position(&workflow, PUBLISHER, CHOOSE)
    );
}

/// The `docker` of `release-images.sh match`: skopeo serves `index.json`, and the container of the
/// image `sha256:ARCH` holds `image/ARCH`.
const FAKE_DOCKER: &str = r#"#!/usr/bin/env bash
set -euo pipefail
case "$1" in
  run) cat index.json ;;
  create) echo "${!###*@sha256:}" ;;
  cp) cp "image/${2%%:*}" "$3" ;;
  pull | rm | image) ;;
  *) exit 2 ;;
esac
"#;

/// An asset that is not the binary of a reused image stops the run for a human, on either platform;
/// the same bytes pass, and are recorded for the steps that need it.
#[test]
fn a_reused_image_with_another_binary_stops_the_run() {
    let script = meta::repo().path("scripts/release-images.sh");
    let script = script
        .canonicalize()
        .unwrap_or_else(|error| panic!("the packaging script: {error}"));
    for (other, want) in [(None, true), (Some("amd64"), false), (Some("arm64"), false)] {
        let dir = ScratchRepo::new();
        dir.write("bin/docker", FAKE_DOCKER);
        dir.write(
            "index.json",
            r#"{"manifests":[{"digest":"sha256:amd64","platform":{"os":"linux","architecture":"amd64"}},{"digest":"sha256:arm64","platform":{"os":"linux","architecture":"arm64"}}]}"#,
        );
        for arch in ["amd64", "arm64"] {
            dir.write(&format!("image/{arch}"), &format!("agent {arch}\n"));
            let built = if other == Some(arch) {
                "other"
            } else {
                "agent"
            };
            dir.write(
                &format!("dist/agent-linux-{arch}"),
                &format!("{built} {arch}\n"),
            );
        }
        dir.write("state/mode", "publish\n");
        let command = format!(
            "chmod 0755 bin/docker\n\
             digest=sha256:$(sha256sum < index.json | cut -d' ' -f1)\n\
             printf 'controller\\tnew\\t\\nagent\\treuse\\t%s\\nagent-compose\\tnew\\t\\n' \
             \"$digest\" > state/plan.tsv\n\
             PATH=\"$PWD/bin:$PATH\" RELEASE_STATE_DIR=state RELEASE_DIST=dist \
             RELEASE_VERSION={TAG} RELEASE_COMMIT=0123456 RELEASE_DATE=now '{}' match || \
             {{ echo \"exit $?\"; exit 1; }}",
            script.display()
        );
        let (passed, output) = dir.run(Path::new("bash"), &["-c", &command]);
        assert_eq!(passed, want, "{other:?}: {output}");
        let recorded = dir
            .read("state/ledger.tsv")
            .contains("match\tagent\tsha256:");
        assert_eq!(recorded, want, "{other:?}: {output}");
        if !want {
            assert!(output.contains("exit 4"), "{other:?}: {output}");
            assert!(output.contains("runs another agent"), "{other:?}: {output}");
        }
    }
}
