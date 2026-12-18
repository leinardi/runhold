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
//! otherwise hold the release's token, its OIDC identity and its registry login.
//!
//! The shared rules are rust-common's `repo_meta::release`, which holds their negative controls:
//! the split of the build from the publisher, the conditions, the last checks before publishing,
//! the scan of the scripts a privileged job runs, and the hand-over of the binaries. This file runs
//! them on the live workflow with Runhold's settings, beside the rules that are Runhold's own: the
//! image tests' tier, the packaging script's look at the remote before its push, the toolchain
//! record, the list of binaries, the attestation of the published ones, the checksum order, the
//! reused-image match and the tag's guard and record, each with a negative control on an altered
//! copy of the real file. The steps that choose, assemble and record the binaries are run as they
//! are written, with a fake `gh`.

use std::collections::BTreeSet;
use std::path::Path;
use std::process::Command;

use repo_meta::release::{
    Assembly, ConditionModel, ReleaseSplit, commands, privileged, repository_scripts,
};
use repo_meta::scratch::ScratchRepo;
use repo_meta::yaml::{self, Value};
use repo_meta::{report, strings};

const RELEASE_WORKFLOW: &str = ".github/workflows/release.yaml";
/// The job that compiles the binaries.
const BUILD: &str = "build";
/// The job that publishes.
const PUBLISHER: &str = "release";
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

/// The image tests, whose other tiers build: a privileged job runs only the smoke tier, so the
/// shared scan does not read the script and [`image_test_problems`] holds the calls to it.
const IMAGE_TEST: &str = "scripts/image-test.sh";

/// Runhold's release: the jobs after a skippable one write their own condition, the packaging
/// script's subcommands publish, the push of the tag reads the remote's tags first, and the
/// publisher sets up no toolchain.
const SPLIT: ReleaseSplit<'static> = ReleaseSplit {
    file: RELEASE_WORKFLOW,
    build: BUILD,
    build_command: "make rust-release-binaries ",
    publisher: PUBLISHER,
    gates: &["guard", "ci-green"],
    download: DOWNLOAD,
    audit_job: "audit",
    audit_wait: AUDIT_WAIT,
    tag_gate: PUSH_TAG,
    tag_gate_pushes: true,
    extra_build_actions: &[],
    extra_tool_text: &["does not exist (make rust-release-binaries)"],
    extra_publish_commands: &[
        "release-images.sh git-tag",
        "release-images.sh copy",
        "release-images.sh attest-sign",
        "release-images.sh tag",
    ],
    conditions: ConditionModel::AfterSkippable,
    publisher_toolchain: false,
};

/// An edit of the parsed workflow.
type Edit<'edit> = &'edit dyn Fn(&mut Value);
/// A change of the files the assembling step finds.
type Tamper<'tamper> = &'tamper dyn Fn(&ScratchRepo);
/// The text of a repository file, or `None` when it cannot be read.
type Read<'read> = &'read dyn Fn(&str) -> Option<String>;

fn read(file: &str) -> String {
    meta::repo().read(file)
}

fn try_read(file: &str) -> Option<String> {
    meta::repo().try_read(file).ok()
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

fn push_step(workflow: &mut Value, job: &str, step: Value) {
    workflow["jobs"][job]["steps"]
        .as_array_mut()
        .unwrap_or_else(|| panic!("the {job} job has no steps"))
        .push(step);
}

/// Every run of the image tests in a command of `script` that builds: in another tier than smoke,
/// or from source.
fn tier_problems(at: &str, script: &str) -> Vec<String> {
    let mut problems = Vec::new();
    for code in commands(script) {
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

/// Every run of the image tests that builds in a privileged job of `workflow`: in its steps, and
/// in the repository scripts they run, however deep (`read` gives a script's text). A script that
/// cannot be read is skipped here: [`ReleaseSplit::script_scan_problems`] refuses it. Scripts are
/// read from the repository root, so a step that runs in another working directory (its own, its
/// job's or the workflow's default) is refused: this rule does not resolve its scripts.
fn image_test_problems(workflow: &Value, read: Read) -> Vec<String> {
    let mut problems = Vec::new();
    for (job_name, job) in workflow["jobs"].as_object().into_iter().flatten() {
        if !privileged(workflow, job) {
            continue;
        }
        let mut queue = Vec::new();
        for step in steps(job) {
            let script = step["run"].as_str().unwrap_or_default();
            let at = format!("the privileged {job_name} job's step {:?}", name_of(step));
            if let Some(directory) = [
                &step["working-directory"],
                &job["defaults"]["run"]["working-directory"],
                &workflow["defaults"]["run"]["working-directory"],
            ]
            .into_iter()
            .find(|directory| !directory.is_null())
            {
                problems.push(format!(
                    "{at} runs in the working directory {directory}, which this rule does not \
                     resolve"
                ));
                continue;
            }
            problems.extend(tier_problems(&at, script));
            queue.extend(repository_scripts(script));
        }
        let mut seen = BTreeSet::new();
        while let Some(script) = queue.pop() {
            if script == IMAGE_TEST || !seen.insert(script.clone()) {
                continue;
            }
            let Some(text) = read(&script) else {
                continue;
            };
            let at = format!("the privileged {job_name} job's script {script}");
            problems.extend(tier_problems(&at, &text));
            queue.extend(repository_scripts(&text));
        }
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
    let problems = SPLIT.problems(&release());
    assert!(problems.is_empty(), "{}", report(&problems));
}

/// The repository scripts a privileged job runs build nothing either; the image tests are held to
/// their own rule instead.
#[test]
fn no_script_a_privileged_job_runs_builds() {
    let problems = SPLIT.script_scan_problems(&release(), &try_read, &[IMAGE_TEST]);
    assert!(problems.is_empty(), "{}", report(&problems));
}

#[test]
fn a_privileged_job_runs_only_the_smoke_tier() {
    let problems = image_test_problems(&release(), &try_read);
    assert!(problems.is_empty(), "{problems:#?}");
}

/// The negative control of the tier rule: another tier, a second tier and a build from source, in
/// a step of the publisher or in the real packaging script, are each one problem.
#[test]
fn an_image_test_tier_that_builds_is_refused() {
    for script in [
        "scripts/image-test.sh --tier full --image x",
        "scripts/image-test.sh --tier smoke --tier full --image x",
        "scripts/image-test.sh --tier smoke --source-build \
             deployments/docker/controller.Dockerfile --image x",
    ] {
        let mut workflow = release();
        push_step(
            &mut workflow,
            PUBLISHER,
            Value::from_iter([("run", script)]),
        );
        let problems = image_test_problems(&workflow, &try_read);
        assert_eq!(problems.len(), 1, "{script}: {problems:#?}");
        assert!(
            problems[0].contains("in a tier that builds"),
            "{script}: {problems:#?}"
        );
    }
    let mut workflow = release();
    push_step(
        &mut workflow,
        PUBLISHER,
        Value::from_iter([
            ("run", "scripts/image-test.sh --tier smoke --image x"),
            ("working-directory", "web"),
        ]),
    );
    let problems = image_test_problems(&workflow, &try_read);
    assert_eq!(problems.len(), 1, "{problems:#?}");
    assert!(problems[0].contains("working directory"), "{problems:#?}");
    let problems = image_test_problems(&release(), &|file| {
        let text = try_read(file)?;
        if file != "scripts/release-images.sh" {
            return Some(text);
        }
        let altered = text.replacen("--tier smoke ", "--tier full ", 1);
        assert_ne!(altered, text, "the smoke tier is gone from {file}");
        Some(altered)
    });
    assert_eq!(problems.len(), 1, "{problems:#?}");
    assert!(
        problems[0].contains("script scripts/release-images.sh runs"),
        "{problems:#?}"
    );
}

/// The push of the tag, the step right after the wait for the audit, reads the remote's tags in
/// the packaging script before it pushes.
#[test]
fn the_push_reads_the_remote_first() {
    let problems = tag_gate_problems(&read("scripts/release-images.sh"));
    assert!(problems.is_empty(), "{problems:#?}");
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

const TAG: &str = "v1.2.3";
const COMMIT: &str = "0123456789abcdef0123456789abcdef01234567";
/// What every step of the publisher finds beside the workflow's settings.
const SHARED: [(&str, &str); 3] = [
    ("PUBLISHED", "published"),
    ("TAG", TAG),
    ("GITHUB_SHA", COMMIT),
];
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

/// The hand-over of the binaries as the live workflow writes it.
fn assembly(workflow: &Value) -> Assembly<'_> {
    Assembly {
        workflow,
        split: &SPLIT,
        record: RECORD,
        assemble: ASSEMBLE,
        assets: &ASSETS,
        settings: &["BINARIES", "PLATFORMS", "SIGNER_WORKFLOW"],
    }
}

/// Runs the steps that record, choose and assemble the binaries in `state`, where a built binary
/// reads "built ASSET" and a published one "published ASSET". The built ones are there however the
/// build job ended, as an earlier attempt's could be, and `tamper` changes the files before the
/// publisher's steps run. The directory they ran in with what was chosen for a rebuild, or the
/// output of the step that failed.
fn assemble(state: &State, tamper: Tamper) -> Result<(ScratchRepo, String), String> {
    let workflow = release();
    let assembly = assembly(&workflow);
    let dir = ScratchRepo::new();
    dir.write("bin/gh", FAKE_GH);
    let (passed, output) = dir.run(Path::new("chmod"), &["0755", "bin/gh"]);
    assert!(passed, "{output}");
    if let Some(published) = state.published {
        dir.write("assets/checksums.txt", "");
        for asset in published {
            dir.write(&format!("assets/{asset}"), &format!("published {asset}\n"));
        }
    }
    // The digests are the build job's output: recorded by its own step, and empty unless it passed.
    let digests = assembly
        .record(&dir)
        .unwrap_or_else(|output| panic!("{output}"));
    let digests = if state.build_result == "success" {
        digests
    } else {
        String::new()
    };
    tamper(&dir);
    let dry_run = state.dry_run.to_string();
    let mut choose = vec![("MODE", state.mode), ("DRY_RUN", dry_run.as_str())];
    choose.extend(SHARED);
    let chosen = assembly.run_step(&dir, PUBLISHER, CHOOSE, &choose)?;
    let rebuild = chosen
        .trim_end()
        .strip_prefix("rebuild=")
        .unwrap_or_else(|| panic!("the output is not one rebuild value: {chosen}"))
        .to_owned();
    let mut environment = vec![("REBUILD", rebuild.as_str())];
    environment.extend(SHARED);
    assembly.assemble(&dir, state.build_result, &digests, &environment)?;
    Ok((dir, rebuild))
}

/// Every state a run can publish from: a fresh release and a dry run, which take every binary from
/// the build and ask GitHub nothing; a recovery with images still to publish; one that lacks any
/// single binary, where the published ones win over those just built; and one that rebuilds
/// nothing, however the build job ended. Its negative control is
/// [`a_binary_the_build_job_did_not_hand_over_is_refused`].
#[test]
fn every_recoverable_state_assembles_the_binaries() {
    let workflow = release();
    let assembly = assembly(&workflow);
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
    let mut cases = vec![
        (state("fresh", None, "success"), ASSETS.to_vec()),
        (dry_run, ASSETS.to_vec()),
        (state("publish", None, "success"), ASSETS.to_vec()),
        (state("publish", Some(&[]), "success"), ASSETS.to_vec()),
        (state("reuse", None, "success"), ASSETS.to_vec()),
    ];
    let others: Vec<Vec<&str>> = ASSETS
        .iter()
        .map(|missing| {
            ASSETS
                .into_iter()
                .filter(|asset| asset != missing)
                .collect()
        })
        .collect();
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
        let (dir, rebuild) =
            assemble(&state, &|_| ()).unwrap_or_else(|output| panic!("{state:?}: {output}"));
        assert_eq!(rebuild, from_build.join(" "), "{state:?}");
        assert_eq!(
            strings(&assembly.dist_problems(&dir, &from_build)),
            Vec::<String>::new(),
            "{state:?}"
        );
        if state.mode == "fresh" {
            assert!(!dir.path().join("gh-calls").exists(), "{state:?} ran gh");
        }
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

/// Runs the publisher's step `step` in `dir` with `environment` beside what every step finds:
/// whether it passed, and its output.
fn run_publisher_step(
    dir: &ScratchRepo,
    step: &str,
    environment: &[(&str, &str)],
) -> (bool, String) {
    let workflow = release();
    let mut all = environment.to_vec();
    all.extend(SHARED);
    match assembly(&workflow).run_step(dir, PUBLISHER, step, &all) {
        Ok(output) => (true, output),
        Err(output) => (false, output),
    }
}

/// The new tag's annotation carries both toolchains under its title, and a record that a recovery
/// could not read back makes no tag.
#[test]
fn the_tag_is_made_only_with_a_readable_record() {
    let create = |toolchains: &str| {
        let dir = ScratchRepo::new();
        dir.git(&["commit", "-q", "--allow-empty", "-m", "test(meta): scratch"]);
        let (passed, output) = run_publisher_step(
            &dir,
            CREATE_TAG,
            &[("RUNNER_TEMP", "."), ("TOOLCHAINS", toolchains)],
        );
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
    let guard = "Refuse a tag the build did not see";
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
            let dry_run_text = dry_run.to_string();
            let (passed, output) = run_publisher_step(
                &dir,
                guard,
                &[
                    ("RUNNER_TEMP", "."),
                    ("MODE", step_mode),
                    ("DRY_RUN", &dry_run_text),
                    ("RECOVERY", recovery),
                ],
            );
            assert_eq!(passed, want, "{mode} {recovery:?} {dry_run}: {output}");
        }
    }
    // It comes before anything is chosen from the build.
    let workflow = release();
    assert!(position(&workflow, PUBLISHER, guard) < position(&workflow, PUBLISHER, CHOOSE));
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
