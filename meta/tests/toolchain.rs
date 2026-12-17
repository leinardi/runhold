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
 * Adapted from bitgauge/meta/tests/toolchain.rs at 9be3b0d20765, originally GPL-3.0-or-later, Copyright (c) 2026 Roberto Leinardi.
 */

//! The toolchain pins, each one value everywhere it is written, so a bump in one file cannot leave
//! another building, linting or testing with the old one:
//!
//! - the Rust release: `rust-toolchain.toml`'s channel, the root `Cargo.toml`'s
//!   `workspace.package.rust-version`, and in every Dockerfile the `dhi.io/rust` builder's tag and
//!   the `RUST_VERSION` each builder stage fetches the musl standard libraries for (dhi.io/rust has
//!   no rustup and ignores the toolchain file); the toolchain also lists both musl targets the
//!   static release binaries are built for;
//! - the Node line: the controller's web stage, the Node types, `release.yaml`'s `NODE_LINE` and
//!   every setup-node step, with Dependabot's caps on the node image and the Node types one line
//!   above it;
//! - zig and cargo-zigbuild, each one version and one `x86_64` archive digest (the archive a
//!   runner downloads): `.mk/rust-release.mk`'s (make-common's, read and never edited here), every
//!   Dockerfile's build stage and every setup-zigbuild step of `ci.yaml` and `release.yaml`, each
//!   written out there, so the static binaries CI, the release and the images build link the same
//!   bytes and a bump of the action cannot move them.
//!
//! `ShellCheck` is `workflows.rs`'s. The pin is rust-common's `repo_meta::toolchain::one_value`;
//! each check is a function of the text, so each is also run on an in-memory copy built to break
//! it.

use repo_meta::dockerfile;
use repo_meta::toolchain::{self, PinSource, PinValue};
use repo_meta::yaml::{self, ActionStep};
use repo_meta::{Problem, report};

const RUST_TOOLCHAIN: &str = "rust-toolchain.toml";
const ROOT_MANIFEST: &str = "Cargo.toml";
/// The images' Dockerfiles, each with a `dhi.io/rust` build stage.
const DOCKERFILES: [&str; 3] = [
    "deployments/docker/controller.Dockerfile",
    "deployments/docker/agent.Dockerfile",
    "deployments/docker/agent-compose.Dockerfile",
];
/// The Dockerfile whose web stage builds the SPA on the Node line.
const WEB_DOCKERFILE: &str = "deployments/docker/controller.Dockerfile";
const RELEASE: &str = ".github/workflows/release.yaml";
const CI: &str = ".github/workflows/ci.yaml";
const DEPENDABOT: &str = ".github/dependabot.yml";
const WEB_MANIFEST: &str = "web/package.json";
/// `release.yaml`'s Node line.
const NODE_LINE: &str = r#"(?m)^\s*NODE_LINE:\s*"?(\d+)"?\s*$"#;
/// How `release.yaml` writes its Node line into a step.
const NODE_LINE_REF: &str = "${{ env.NODE_LINE }}";
/// The release binaries' targets (docs/features/technical-stack/rust.md, difference 12).
const MUSL_TARGETS: [&str; 2] = ["x86_64-unknown-linux-musl", "aarch64-unknown-linux-musl"];

fn read(file: &str) -> String {
    meta::repo().read(file)
}

/// The Rust release problems of a toolchain file and a root manifest.
fn rust_line_problems(toolchain_file: &str, manifest: &str) -> Vec<Problem> {
    toolchain::one_value(
        "Rust release",
        &[
            PinSource::rust_channel(RUST_TOOLCHAIN, toolchain_file),
            PinSource::rust_version(ROOT_MANIFEST, manifest),
        ],
        &[],
    )
}

/// The musl targets a toolchain file does not list.
fn missing_targets(toolchain_file: &str) -> Vec<&'static str> {
    let targets = toolchain::toolchain_targets(toolchain_file);
    MUSL_TARGETS
        .into_iter()
        .filter(|target| !targets.iter().any(|listed| listed == target))
        .collect()
}

/// `text` with its first `from` replaced by `to`; panics when `from` is absent, so a control
/// cannot pass because its mutation missed.
fn mutated(text: &str, from: &str, to: &str) -> String {
    assert!(
        text.contains(from),
        "the control's input does not contain {from:?}"
    );
    text.replacen(from, to, 1)
}

#[test]
fn rust_release_is_one_value() {
    let problems = rust_line_problems(&read(RUST_TOOLCHAIN), &read(ROOT_MANIFEST));
    assert!(problems.is_empty(), "{}", report(&problems));
}

#[test]
fn toolchain_lists_both_musl_targets() {
    let missing = missing_targets(&read(RUST_TOOLCHAIN));
    assert!(
        missing.is_empty(),
        "{RUST_TOOLCHAIN} does not list {missing:?}"
    );
}

/// The controls: another release in either file, a channel that is not an exact release, and a
/// dropped musl target are each found.
#[test]
fn the_controls_break_each_rule() {
    let toolchain_file = read(RUST_TOOLCHAIN);
    let manifest = read(ROOT_MANIFEST);
    let release = toolchain::rust_release(RUST_TOOLCHAIN, &toolchain_file)
        .unwrap_or_else(|problem| panic!("{problem}"));
    let channel = format!("channel = \"{release}\"");
    let rust_version = format!("rust-version = \"{release}\"");

    for (what, toolchain_text, manifest_text) in [
        (
            "another channel",
            mutated(&toolchain_file, &channel, "channel = \"1.97.0\""),
            manifest.clone(),
        ),
        (
            "a channel that is not an exact release",
            mutated(&toolchain_file, &channel, "channel = \"stable\""),
            manifest.clone(),
        ),
        (
            "another rust-version",
            toolchain_file.clone(),
            mutated(&manifest, &rust_version, "rust-version = \"1.97.0\""),
        ),
        (
            "a rust-version of the language line only",
            toolchain_file.clone(),
            mutated(&manifest, &rust_version, "rust-version = \"1.98\""),
        ),
    ] {
        assert!(
            !rust_line_problems(&toolchain_text, &manifest_text).is_empty(),
            "the control with {what} found nothing"
        );
    }

    for target in MUSL_TARGETS {
        let dropped = mutated(
            &toolchain_file,
            &format!("\"{target}\""),
            "\"x86_64-unknown-linux-gnu\"",
        );
        assert_eq!(missing_targets(&dropped), [target], "dropping {target}");
    }
}

/// What is wrong with the Rust builders of one Dockerfile (`file`, its text `content`) against
/// `release`, the toolchain's: each `dhi.io/rust` stage's tag starts with `<release>-` and the
/// stage declares `ARG RUST_VERSION=<release>` exactly once, and the file has such a stage, or the
/// check would cover nothing.
fn builder_problems(release: &str, file: &str, content: &str) -> Vec<Problem> {
    let stages = match dockerfile::parse(content) {
        Ok(stages) => stages,
        Err(error) => return vec![Problem::at(file, error.to_string())],
    };
    let builders: Vec<_> = stages
        .iter()
        .filter(|stage| dockerfile::repository(&stage.image) == "dhi.io/rust")
        .collect();
    if builders.is_empty() {
        return vec![Problem::at(
            file,
            "no stage builds on dhi.io/rust; the release check covers nothing",
        )];
    }
    let mut problems = Vec::new();
    for stage in builders {
        let tag = dockerfile::tag(&stage.image);
        if tag
            .strip_prefix(release)
            .is_none_or(|rest| !rest.starts_with('-'))
        {
            problems.push(Problem::at(
                file,
                format!(
                    "stage {:?} builds on {}, want the release {release} of {RUST_TOOLCHAIN}",
                    stage.name, stage.image
                ),
            ));
        }
        let declared: Vec<&str> = stage
            .instructions
            .iter()
            .filter(|instruction| instruction.keyword == "ARG")
            .filter_map(|instruction| instruction.args.strip_prefix("RUST_VERSION="))
            .collect();
        if declared != [release] {
            problems.push(Problem::at(
                file,
                format!(
                    "stage {:?} declares RUST_VERSION as {declared:?}, want once, as {release}",
                    stage.name
                ),
            ));
        }
    }
    problems
}

/// The toolchain's exact release.
fn release() -> String {
    toolchain::rust_release(RUST_TOOLCHAIN, &read(RUST_TOOLCHAIN))
        .unwrap_or_else(|problem| panic!("{problem}"))
}

/// Every step under `.github` that uses an action.
fn github_steps() -> Vec<ActionStep> {
    let repo = meta::repo();
    let files = repo.files_under(".github", &[".yaml", ".yml"]);
    assert!(
        !files.is_empty(),
        "no YAML under .github; the checks would read nothing"
    );
    files
        .iter()
        .flat_map(|file| {
            let document =
                yaml::parse(file, &repo.read(file)).unwrap_or_else(|problem| panic!("{problem}"));
            yaml::action_steps(file, &document)
        })
        .collect()
}

/// The texts the Node line is written in, beside the workflow steps.
struct NodeFiles {
    web_dockerfile: String,
    web_manifest: String,
    release: String,
    dependabot: String,
}

impl NodeFiles {
    fn read() -> Self {
        Self {
            web_dockerfile: read(WEB_DOCKERFILE),
            web_manifest: read(WEB_MANIFEST),
            release: read(RELEASE),
            dependabot: read(DEPENDABOT),
        }
    }
}

/// What is wrong with the Node line: the web stage's `dhi.io/node` major, the Node types' major,
/// `NODE_LINE` and every setup-node step's `node-version` (a literal major, or in `release.yaml`
/// its `NODE_LINE`) are one value, and Dependabot caps the node image and the Node types at the
/// next major.
fn node_line_problems(files: &NodeFiles, steps: &[ActionStep]) -> Vec<Problem> {
    let Some(line) = repo_meta::pattern(NODE_LINE)
        .captures(&files.release)
        .map(|captures| captures[1].to_owned())
    else {
        return vec![Problem::at(RELEASE, "sets no NODE_LINE")];
    };
    let major = repo_meta::pattern(r"^\d+$");
    let mut problems = Vec::new();
    let mut values = Vec::new();
    for step in steps
        .iter()
        .filter(|step| step.action == "actions/setup-node")
    {
        let written = step.with.get("node-version").map_or("", String::as_str);
        let version = if step.file == RELEASE && written == NODE_LINE_REF {
            line.as_str()
        } else {
            written
        };
        if major.is_match(version) {
            values.push(PinValue::new(version, &step.file));
        } else {
            problems.push(Problem::at(
                step.file.clone(),
                format!(
                    "setup-node must get node-version as a literal Node major, got {written:?}"
                ),
            ));
        }
    }
    if values.is_empty() {
        problems.push(Problem::new(
            "no step sets up Node; the check would compare no workflow",
        ));
    }
    problems.extend(toolchain::one_value(
        "Node line",
        &[
            PinSource::new(
                WEB_DOCKERFILE,
                &files.web_dockerfile,
                r"dhi\.io/node:(\d+)-",
            ),
            PinSource::new(
                WEB_MANIFEST,
                &files.web_manifest,
                r#""@types/node":\s*"[\^~]?(\d+)\."#,
            ),
            PinSource::new(RELEASE, &files.release, NODE_LINE),
        ],
        &values,
    ));
    let next = line.parse::<u32>().map(|line| line + 1);
    for name in ["node", "@types/node"] {
        let cap = repo_meta::pattern(&format!(
            r#"dependency-name: "{}"\s+versions: \[">= (\d+)"\]"#,
            regex::escape(name)
        ))
        .captures(&files.dependabot)
        .map(|captures| captures[1].to_owned());
        match (cap, &next) {
            (Some(cap), Ok(next)) if cap == next.to_string() => {}
            (Some(cap), _) => problems.push(Problem::at(
                DEPENDABOT,
                format!("caps {name} at >= {cap}, want one above the Node line {line}"),
            )),
            (None, _) => problems.push(Problem::at(
                DEPENDABOT,
                format!("does not cap {name}, so it can move off the Node line"),
            )),
        }
    }
    problems
}

/// Go: `TestRustReleaseIsOneValue` (`test/dockerfiles`). Every Dockerfile's Rust builders are
/// on the toolchain's release.
#[test]
fn dockerfile_builders_are_the_rust_release() {
    let release = release();
    let problems: Vec<Problem> = DOCKERFILES
        .iter()
        .flat_map(|file| builder_problems(&release, file, &read(file)))
        .collect();
    assert!(problems.is_empty(), "{}", report(&problems));
}

/// The controls: a builder on another release, a stage fetching another `RUST_VERSION`, one
/// declaring it twice or not at all, and a Dockerfile with no Rust builder are each found.
#[test]
fn the_builder_controls_fail() {
    let release = release();
    let file = DOCKERFILES[1];
    let agent = read(file);
    let from = format!("dhi.io/rust:{release}-");
    let argument = format!("ARG RUST_VERSION={release}\n");
    for (what, broken) in [
        (
            "a builder on another release",
            mutated(&agent, &from, "dhi.io/rust:1.97.0-"),
        ),
        (
            "another RUST_VERSION",
            mutated(&agent, &argument, "ARG RUST_VERSION=1.97.0\n"),
        ),
        (
            "RUST_VERSION twice",
            mutated(&agent, &argument, &format!("{argument}{argument}")),
        ),
        ("no RUST_VERSION", mutated(&agent, &argument, "")),
        (
            "no Rust builder",
            mutated(&agent, &from, "dhi.io/debian-base:trixie-"),
        ),
    ] {
        assert_eq!(
            builder_problems(&release, file, &broken).len(),
            1,
            "the control with {what}"
        );
    }
}

/// Go: `TestNodeLineIsOneValue`. The Node line is one value, and Dependabot caps it.
#[test]
fn node_line_is_one_value() {
    let problems = node_line_problems(&NodeFiles::read(), &github_steps());
    assert!(problems.is_empty(), "{}", report(&problems));
}

/// The controls: another web stage, Node types or `NODE_LINE`, a setup-node step on another
/// major, on an alias or on `NODE_LINE` outside `release.yaml`, and a cap moved or dropped are
/// each found.
#[test]
fn the_node_line_controls_fail() {
    let files = NodeFiles::read();
    let steps = github_steps();
    assert!(
        node_line_problems(&files, &steps).is_empty(),
        "the baseline"
    );
    let edited = |edit: &dyn Fn(&mut NodeFiles)| {
        let mut copy = NodeFiles::read();
        edit(&mut copy);
        node_line_problems(&copy, &steps)
    };
    let line = repo_meta::pattern(NODE_LINE)
        .captures(&files.release)
        .map(|captures| captures[1].to_owned())
        .expect("release.yaml sets NODE_LINE");
    let other: u32 = line.parse::<u32>().expect("a numeric Node line") + 2;
    let image = format!("dhi.io/node:{line}-");
    let types = format!("\"@types/node\": \"^{line}.");
    let cap = format!(
        "versions: [\">= {}\"]",
        line.parse::<u32>().expect("a numeric Node line") + 1
    );
    let cases: [(&str, Vec<Problem>); 5] = [
        (
            "another web stage",
            edited(&|copy| {
                copy.web_dockerfile = mutated(
                    &copy.web_dockerfile,
                    &image,
                    &format!("dhi.io/node:{other}-"),
                );
            }),
        ),
        (
            "other Node types",
            edited(&|copy| {
                copy.web_manifest = mutated(
                    &copy.web_manifest,
                    &types,
                    &format!("\"@types/node\": \"^{other}."),
                );
            }),
        ),
        (
            "another NODE_LINE",
            edited(&|copy| {
                copy.release = mutated(
                    &copy.release,
                    &format!("NODE_LINE: \"{line}\""),
                    &format!("NODE_LINE: \"{other}\""),
                );
            }),
        ),
        (
            "a moved cap",
            edited(&|copy| {
                copy.dependabot = mutated(&copy.dependabot, &cap, "versions: [\">= 99\"]");
            }),
        ),
        (
            "a dropped cap",
            edited(&|copy| {
                copy.dependabot = mutated(
                    &copy.dependabot,
                    "dependency-name: \"@types/node\"",
                    "dependency-name: \"@types/other\"",
                );
            }),
        ),
    ];
    for (what, problems) in cases {
        assert!(
            !problems.is_empty(),
            "the control with {what} found nothing"
        );
    }
    for (what, file, version) in [
        (
            "another major",
            ".github/workflows/ci.yaml",
            other.to_string(),
        ),
        ("an alias", ".github/workflows/ci.yaml", "lts/*".to_owned()),
        (
            "NODE_LINE outside release.yaml",
            ".github/workflows/ci.yaml",
            NODE_LINE_REF.to_owned(),
        ),
    ] {
        let mut broken = steps.clone();
        let step = broken
            .iter_mut()
            .find(|step| step.action == "actions/setup-node" && step.file == file)
            .unwrap_or_else(|| panic!("{file} has no setup-node step"));
        step.with.insert("node-version".to_owned(), version);
        assert!(
            !node_line_problems(&files, &broken).is_empty(),
            "a setup-node step on {what}"
        );
    }
}

/// make-common's release make file, which pins zig and cargo-zigbuild for every static build.
const RUST_RELEASE_MK: &str = ".mk/rust-release.mk";
/// The workflows that install zig and cargo-zigbuild for the static builds.
const ZIGBUILD_WORKFLOWS: [&str; 2] = [CI, RELEASE];
/// The composite action those workflows install both tools with.
const SETUP_ZIGBUILD: &str = "leinardi/gh-composite-actions/setup-zigbuild";

/// One pin of the static builds' tools, a version or the digest of an archive, by the name each
/// source gives it.
#[derive(Clone, Copy, Debug)]
struct ZigbuildPin {
    name: &'static str,
    make_variable: &'static str,
    /// What a Dockerfile's build stage writes right before the value, and right after it.
    dockerfile: (&'static str, &'static str),
    action_input: &'static str,
}

const ZIGBUILD_PINS: [ZigbuildPin; 4] = [
    ZigbuildPin {
        name: "zig",
        make_variable: "RUST_RELEASE_ZIG_VERSION",
        dockerfile: ("\nARG ZIG_VERSION=", "\n"),
        action_input: "zig-version",
    },
    ZigbuildPin {
        name: "the zig x86_64 digest",
        make_variable: "RUST_RELEASE_ZIG_SHA256_x86_64",
        dockerfile: ("\n\t\tamd64) zig_arch=x86_64; zig_sha256=", " ;;"),
        action_input: "zig-sha256",
    },
    ZigbuildPin {
        name: "cargo-zigbuild",
        make_variable: "RUST_RELEASE_CARGO_ZIGBUILD_VERSION",
        dockerfile: ("\nARG CARGO_ZIGBUILD_VERSION=", "\n"),
        action_input: "cargo-zigbuild-version",
    },
    ZigbuildPin {
        name: "the cargo-zigbuild x86_64 digest",
        make_variable: "RUST_RELEASE_CARGO_ZIGBUILD_SHA256_x86_64-unknown-linux-musl",
        dockerfile: (
            "\n\t\tamd64) zigbuild_asset=x86_64-unknown-linux-musl; zigbuild_sha256=",
            " ;;",
        ),
        action_input: "cargo-zigbuild-sha256",
    },
];

/// The texts zig and cargo-zigbuild are pinned in.
#[derive(Clone)]
struct ZigbuildFiles {
    make: String,
    dockerfiles: Vec<(&'static str, String)>,
    workflows: Vec<(&'static str, String)>,
}

impl ZigbuildFiles {
    fn read() -> Self {
        Self {
            make: read(RUST_RELEASE_MK),
            dockerfiles: DOCKERFILES.iter().map(|file| (*file, read(file))).collect(),
            workflows: ZIGBUILD_WORKFLOWS
                .iter()
                .map(|file| (*file, read(file)))
                .collect(),
        }
    }
}

/// What is wrong with one pin: `rust-release.mk` sets it, every Dockerfile's build stage writes
/// it, each workflow has a setup-zigbuild step and every such step passes it, and all of them are
/// one value.
fn zigbuild_problems(tool: ZigbuildPin, files: &ZigbuildFiles) -> Vec<Problem> {
    let mut problems = Vec::new();
    let mut values = Vec::new();
    match toolchain::make_value(&files.make, tool.make_variable) {
        Some(value) => values.push(PinValue::new(&value, RUST_RELEASE_MK)),
        None => problems.push(Problem::at(
            RUST_RELEASE_MK,
            format!("does not set {}", tool.make_variable),
        )),
    }
    for (file, text) in &files.workflows {
        let document = match yaml::parse(file, text) {
            Ok(document) => document,
            Err(problem) => {
                problems.push(problem);
                continue;
            }
        };
        let steps: Vec<ActionStep> = yaml::action_steps(file, &document)
            .into_iter()
            .filter(|step| step.action == SETUP_ZIGBUILD)
            .collect();
        if steps.is_empty() {
            problems.push(Problem::at(
                *file,
                format!("has no {SETUP_ZIGBUILD} step; the check would compare nothing there"),
            ));
        }
        for step in steps {
            match step.with.get(tool.action_input) {
                Some(value) => values.push(PinValue::new(value, file)),
                None => problems.push(Problem::at(
                    *file,
                    format!("a {SETUP_ZIGBUILD} step passes no {}", tool.action_input),
                )),
            }
        }
    }
    let (before, after) = tool.dockerfile;
    let written = format!(r"{}(\S+){}", regex::escape(before), regex::escape(after));
    let sources: Vec<PinSource> = files
        .dockerfiles
        .iter()
        .map(|(file, text)| PinSource::new(file, text, &written))
        .collect();
    problems.extend(toolchain::one_value(tool.name, &sources, &values));
    problems
}

/// The version `rust-release.mk` pins for `tool`.
fn zigbuild_pin(tool: ZigbuildPin, files: &ZigbuildFiles) -> String {
    toolchain::make_value(&files.make, tool.make_variable)
        .unwrap_or_else(|| panic!("{RUST_RELEASE_MK} does not set {}", tool.make_variable))
}

/// Decision 8 of the M7 run (docs/internal/history/rust-port.md): zig and cargo-zigbuild are each
/// one version, and one digest, across make-common's release make file, the Dockerfiles and the
/// workflows.
#[test]
fn zig_and_cargo_zigbuild_are_one_value() {
    let files = ZigbuildFiles::read();
    let problems: Vec<Problem> = ZIGBUILD_PINS
        .into_iter()
        .flat_map(|tool| zigbuild_problems(tool, &files))
        .collect();
    assert!(problems.is_empty(), "{}", report(&problems));
}

/// The controls: for each pin, another value planted in `rust-release.mk`, in each
/// Dockerfile and in each workflow is a mismatch, and a source that drops the pin is found.
#[test]
fn the_zigbuild_controls_fail() {
    const OTHER: &str = "99.0.0";
    let files = ZigbuildFiles::read();
    for tool in ZIGBUILD_PINS {
        assert!(
            zigbuild_problems(tool, &files).is_empty(),
            "the baseline for {}",
            tool.name
        );
        let pin = zigbuild_pin(tool, &files);
        assert_ne!(pin, OTHER, "the planted value must differ from the pin");
        let make_line = format!("{} ?= {pin}", tool.make_variable);
        let (before, after) = tool.dockerfile;
        let dockerfile_line = format!("{before}{pin}{after}");
        let input_line = format!("{}: {pin}\n", tool.action_input);

        let mut mismatches: Vec<(String, ZigbuildFiles)> = Vec::new();
        let mut copy = files.clone();
        copy.make = mutated(
            &copy.make,
            &make_line,
            &format!("{} ?= {OTHER}", tool.make_variable),
        );
        mismatches.push((RUST_RELEASE_MK.to_owned(), copy));
        for index in 0..files.dockerfiles.len() {
            let mut copy = files.clone();
            let (file, text) = &mut copy.dockerfiles[index];
            *text = mutated(text, &dockerfile_line, &format!("{before}{OTHER}{after}"));
            mismatches.push(((*file).to_owned(), copy));
        }
        for index in 0..files.workflows.len() {
            let mut copy = files.clone();
            let (file, text) = &mut copy.workflows[index];
            *text = mutated(
                text,
                &input_line,
                &format!("{}: {OTHER}\n", tool.action_input),
            );
            mismatches.push(((*file).to_owned(), copy));
        }
        for (file, copy) in &mismatches {
            let problems = repo_meta::strings(&zigbuild_problems(tool, copy));
            assert!(
                problems
                    .iter()
                    .any(|problem| problem.contains("is not one value") && problem.contains(OTHER)),
                "{} {OTHER} planted in {file}: want a mismatch, got {problems:?}",
                tool.name
            );
        }

        let mut dropped: Vec<(&str, ZigbuildFiles)> = Vec::new();
        let mut copy = files.clone();
        copy.make = mutated(&copy.make, &make_line, "");
        dropped.push(("the make variable", copy));
        let mut copy = files.clone();
        copy.dockerfiles[0].1 = mutated(&copy.dockerfiles[0].1, &dockerfile_line, "\n");
        dropped.push(("a Dockerfile's pin", copy));
        let mut copy = files.clone();
        copy.workflows[0].1 = mutated(&copy.workflows[0].1, &input_line, "");
        dropped.push(("a step input", copy));
        let mut copy = files.clone();
        copy.workflows[1].1 = copy.workflows[1].1.replace(SETUP_ZIGBUILD, "example/other");
        dropped.push(("the setup-zigbuild step", copy));
        for (what, copy) in &dropped {
            assert!(
                !zigbuild_problems(tool, copy).is_empty(),
                "{}: dropping {what} found nothing",
                tool.name
            );
        }
    }
}
