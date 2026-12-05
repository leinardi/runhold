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
 * Adapted from bitgauge/meta/tests/dockerfiles.rs at feaeac0f5634, originally GPL-3.0-or-later, Copyright (c) 2026 Roberto Leinardi.
 */

//! The images' Dockerfiles (`deployments/docker/`): each has two targets on one base stage, `prebuilt`, which the release ships and which compiles nothing, and `runtime`, the
//! default, which compiles here (docs/internal/history/rust-port.md, M6 phase 7). The checks are `BitGauge`'s for its
//! one image, kept per image: the pinned `BuildKit` frontend, the stage set, the bases pinned
//! (dhi.io by an explicit tag alone, any other by tag and digest, the internal stages from their
//! stage), the prebuilt target copying the release asset from the `dist` context alone, every
//! download checked by its sha256, no shell in the shipped stages, the user per image, set in the
//! base, and the stamps as labels. Runhold adds the prebuilt target's stage ancestry, so a
//! `prebuilt` that inherits a stage compiling Rust (or the SPA) fails here, not in a slow build.
//!
//! Every dhi.io base also carries an explicit tag of its repository's shape (the Go
//! `TestEveryBaseIsPinned`'s): the Node line, the exact Rust release, the dated static base, and
//! no dhi.io repository without a shape. The reader and the pin predicates are rust-common's
//! `repo_meta::dockerfile`. Every check is a function of the text, and each is also run on input
//! built to break it.

use std::collections::BTreeSet;
use std::sync::LazyLock;

use regex::Regex;
use repo_meta::dockerfile::{self, Stage};
use repo_meta::image;

/// curl run as a command: at the start of the RUN, or after `&&`, `;` or a pipe; not a package
/// name in an apt-get line.
static CURL: LazyLock<Regex> = LazyLock::new(|| repo_meta::pattern(r"(?:^|&&|;|\|)\s*curl\s"));

/// One image's Dockerfile, as the checks expect it.
struct Image {
    path: &'static str,
    /// The named stages, in order; the last is the default target, so `runtime` stays last.
    stages: &'static [&'static str],
    /// The binary the image carries, at `/usr/local/bin/<binary>`, from the release asset
    /// `<binary>-<os>-<arch>` in the prebuilt target.
    binary: &'static str,
    /// The base stage's one USER: the controller is unprivileged; the agents run as root, for the
    /// Docker socket. The same table as the image tests' reduced tier.
    user: &'static str,
    /// Every stage the prebuilt target depends on, through FROM and COPY --from, sorted.
    prebuilt_ancestry: &'static [&'static str],
}

const CONTROLLER: Image = Image {
    path: "deployments/docker/controller.Dockerfile",
    stages: &[
        "web", "build", "data", "dist", "base", "prebuilt", "runtime",
    ],
    binary: "controller",
    user: "USER 65532:65532",
    prebuilt_ancestry: &["base", "data", "dist"],
};

const AGENT: Image = Image {
    path: "deployments/docker/agent.Dockerfile",
    stages: &["build", "dist", "base", "prebuilt", "runtime"],
    binary: "agent",
    user: "USER 0",
    prebuilt_ancestry: &["base", "dist"],
};

const AGENT_COMPOSE: Image = Image {
    path: "deployments/docker/agent-compose.Dockerfile",
    stages: &[
        "build",
        "docker-cli",
        "compose-bin",
        "verify",
        "dist",
        "base",
        "prebuilt",
        "runtime",
    ],
    binary: "agent",
    user: "USER 0",
    prebuilt_ancestry: &["base", "compose-bin", "dist", "docker-cli", "verify"],
};

const IMAGES: [&Image; 3] = [&CONTROLLER, &AGENT, &AGENT_COMPOSE];

/// The stages an image ships: the base and the two targets on it, none with a shell.
const SHIPPED: [&str; 3] = ["base", "prebuilt", "runtime"];

/// The stamps the base stage labels the image with, label to value.
const STAMP_LABELS: [(&str, &str); 3] = [
    ("org.opencontainers.image.version", "${VERSION}"),
    ("org.opencontainers.image.revision", "${COMMIT}"),
    ("org.opencontainers.image.created", "${DATE}"),
];

impl Image {
    fn prebuilt_lines(&self) -> Vec<String> {
        let binary = self.binary;
        vec![
            "ARG TARGETOS".to_owned(),
            "ARG TARGETARCH".to_owned(),
            format!(
                "COPY --from=dist --chmod=0755 {binary}-${{TARGETOS}}-${{TARGETARCH}} /usr/local/bin/{binary}"
            ),
        ]
    }

    fn runtime_lines(&self) -> Vec<String> {
        let binary = self.binary;
        vec![format!(
            "COPY --from=build /out/{binary} /usr/local/bin/{binary}"
        )]
    }

    fn entrypoint(&self) -> String {
        format!(r#"ENTRYPOINT ["/usr/local/bin/{}"]"#, self.binary)
    }
}

fn lines(stage: &Stage) -> Vec<String> {
    stage
        .instructions
        .iter()
        .map(|instruction| format!("{} {}", instruction.keyword, instruction.args))
        .collect()
}

/// The stages `stage` reads directly: its FROM when that names a stage, and every COPY --from and
/// RUN --mount from= that does.
fn direct_dependencies(stage: &Stage, names: &BTreeSet<&str>) -> BTreeSet<String> {
    let mut found = BTreeSet::new();
    if names.contains(stage.image.as_str()) {
        found.insert(stage.image.clone());
    }
    for instruction in &stage.instructions {
        for field in instruction.args.split([' ', ',']) {
            let source = field
                .strip_prefix("--from=")
                .or_else(|| field.strip_prefix("from="));
            if let Some(source) = source {
                found.insert(source.to_owned());
            }
        }
    }
    found
}

/// Every stage `root` depends on, directly or through another stage, sorted. A source that is no
/// stage of the file (an image reference, a build context) stays in the set, so it shows up.
fn ancestry(stages: &[Stage], root: &str) -> Vec<String> {
    let names: BTreeSet<&str> = stages.iter().map(|stage| stage.name.as_str()).collect();
    let mut seen: BTreeSet<String> = BTreeSet::new();
    let mut pending = vec![root.to_owned()];
    while let Some(name) = pending.pop() {
        let Some(stage) = stages.iter().find(|stage| stage.name == name) else {
            continue;
        };
        for dependency in direct_dependencies(stage, &names) {
            if seen.insert(dependency.clone()) {
                pending.push(dependency);
            }
        }
    }
    seen.into_iter().collect()
}

/// What is wrong with the base of `stage`, given the names of the stages before it: `dist` is FROM
/// scratch, the two targets FROM base, the base the shell-less dhi.io/static by an explicit tag, and
/// every other stage an earlier stage or an external base, a dhi.io one by an explicit tag alone,
/// any other by tag and digest.
fn base_problem(path: &str, stage: &Stage, earlier: &[&str]) -> Option<String> {
    let image = stage.image.as_str();
    let wanted = match stage.name.as_str() {
        "dist" => Some("scratch"),
        "prebuilt" | "runtime" => Some("base"),
        _ => None,
    };
    if let Some(wanted) = wanted {
        return (image != wanted).then(|| {
            format!(
                "{path}: stage {:?} is FROM {image:?}, want FROM {wanted}",
                stage.name
            )
        });
    }
    if stage.name == "base"
        && !(dockerfile::repository(image) == "dhi.io/static" && dockerfile::tag_pinned(image))
    {
        return Some(format!(
            "{path}: stage \"base\" is FROM {image:?}, want the shell-less dhi.io/static by an \
             explicit tag"
        ));
    }
    if earlier.contains(&image) {
        return None;
    }
    (!dockerfile::base_pinned(image)).then(|| {
        format!(
            "{path}: stage {:?} is FROM {image:?}, which is neither a dhi.io reference by an \
             explicit tag alone nor another literal reference by tag and digest",
            stage.name
        )
    })
}

/// The base stage's posture: the image's one USER, the entrypoint, the build arguments and the
/// stamp labels; the two targets add their binary and nothing else.
fn base_problems(path: &str, image: &Image, base: &Stage) -> Vec<String> {
    let mut problems = Vec::new();
    let users: Vec<String> = lines(base)
        .into_iter()
        .filter(|line| line.starts_with("USER "))
        .collect();
    if users != [image.user] {
        problems.push(format!(
            "{path}: stage \"base\" sets the users {users:?}, want exactly {:?}",
            image.user
        ));
    }
    let entrypoint = image.entrypoint();
    if !lines(base).contains(&entrypoint) {
        problems.push(format!("{path}: stage \"base\" does not set {entrypoint}"));
    }
    for argument in ["VERSION", "COMMIT", "DATE"] {
        let declared = lines(base)
            .iter()
            .any(|line| line.starts_with(&format!("ARG {argument}=")));
        if !declared {
            problems.push(format!("{path}: stage \"base\" declares no ARG {argument}"));
        }
    }
    let labels = dockerfile::labels(base);
    for (label, value) in STAMP_LABELS {
        if labels.get(label).map(String::as_str) != Some(value) {
            problems.push(format!(
                "{path}: stage \"base\" labels {label} as {:?}, want {value:?}",
                labels.get(label)
            ));
        }
    }
    problems
}

/// What is wrong with one image's Dockerfile: its stages, their bases, the two targets, the base
/// stage's posture and the prebuilt target's ancestry.
fn layout_problems(image: &Image, content: &str) -> Vec<String> {
    let path = image.path;
    let stages = match dockerfile::parse(content) {
        Ok(stages) => stages,
        Err(error) => return vec![format!("{path}: {error}")],
    };
    let mut problems = Vec::new();
    let found: Vec<&str> = stages.iter().map(|stage| stage.name.as_str()).collect();
    if found != image.stages {
        problems.push(format!(
            "{path}: has the stages {found:?}, want {:?}",
            image.stages
        ));
    }
    problems.extend(
        stages
            .iter()
            .enumerate()
            .filter_map(|(index, stage)| base_problem(path, stage, &found[..index])),
    );
    for name in SHIPPED {
        let Ok(stage) = dockerfile::stage_named(path, &stages, name) else {
            continue;
        };
        for line in lines(stage) {
            if line.starts_with("RUN ") || line.starts_with("SHELL ") {
                problems.push(format!(
                    "{path}: stage {name:?} runs {line:?}; a shipped stage has no shell"
                ));
            }
        }
    }
    for (name, wanted) in [
        ("prebuilt", image.prebuilt_lines()),
        ("runtime", image.runtime_lines()),
    ] {
        match dockerfile::stage_named(path, &stages, name) {
            Ok(stage) if lines(stage) == wanted => {}
            Ok(stage) => problems.push(format!(
                "{path}: stage {name:?} runs {:?}, want only {wanted:?}",
                lines(stage)
            )),
            Err(problem) => problems.push(problem.to_string()),
        }
    }
    match dockerfile::stage_named(path, &stages, "base") {
        Ok(base) => problems.extend(base_problems(path, image, base)),
        Err(problem) => problems.push(problem.to_string()),
    }
    let ancestry = ancestry(&stages, "prebuilt");
    if ancestry != image.prebuilt_ancestry {
        problems.push(format!(
            "{path}: the prebuilt target depends on the stages {ancestry:?}, want exactly {:?}",
            image.prebuilt_ancestry
        ));
    }
    problems
}

/// Every download is checked: a RUN fetches with curl only, and pipes each file it fetches to
/// `sha256sum -c` (at least as many checks as fetches), and no ADD takes a URL.
fn download_problems(path: &str, content: &str) -> Vec<String> {
    let stages = match dockerfile::parse(content) {
        Ok(stages) => stages,
        Err(error) => return vec![format!("{path}: {error}")],
    };
    let mut problems = Vec::new();
    for stage in &stages {
        for instruction in &stage.instructions {
            let args = instruction.args.as_str();
            let fetches = CURL.find_iter(args).count();
            let checks = args.matches("| sha256sum -c -").count();
            let unchecked = match instruction.keyword.as_str() {
                "RUN" => args.contains("wget ") || fetches > checks,
                "ADD" => args.contains("://"),
                _ => false,
            };
            if unchecked {
                problems.push(format!(
                    "{path}: stage {:?} downloads without a sha256 check: {} {args}",
                    stage.name, instruction.keyword
                ));
            }
        }
    }
    problems
}

fn read(image: &Image) -> String {
    meta::repo().read(image.path)
}

fn assert_no_problems(problems: &[String]) {
    assert!(problems.is_empty(), "{}", problems.join("\n"));
}

/// Go: `TestEveryRustDockerfileIsChecked`. The repository's Dockerfiles are exactly the three
/// checked here, so a new one cannot escape the pin, context and layout checks.
#[test]
fn every_dockerfile_is_checked() {
    let found = image::dockerfiles(&meta::repo());
    let mut listed: Vec<String> = IMAGES.iter().map(|image| image.path.to_owned()).collect();
    listed.sort();
    assert_eq!(
        found, listed,
        "the repository holds other Dockerfiles than the checked ones"
    );
}

/// Go: `TestSyntaxDirectiveIsPinned`: each image names the docker/dockerfile
/// frontend by tag and digest on its first line.
#[test]
fn syntax_directive_is_pinned() {
    let problems: Vec<String> = IMAGES
        .iter()
        .flat_map(|image| {
            repo_meta::strings(&image::syntax_problems(image.path, &read(image), true))
        })
        .collect();
    assert_no_problems(&problems);
}

/// The stages, the bases, the two targets, the base's posture and the prebuilt ancestry.
#[test]
fn rust_image_layouts() {
    let problems: Vec<String> = IMAGES
        .iter()
        .flat_map(|image| layout_problems(image, &read(image)))
        .collect();
    assert_no_problems(&problems);
}

/// Go: `TestEveryBaseIsPinned`'s downloads: every file a build stage fetches is checked.
#[test]
fn downloads_are_checked() {
    let problems: Vec<String> = IMAGES
        .iter()
        .flat_map(|image| download_problems(image.path, &read(image)))
        .collect();
    assert_no_problems(&problems);
}

/// `content` with the first `from` replaced by `to`; the edit must hit, or the control would
/// check nothing.
fn edit(path: &str, content: &str, from: &str, to: &str) -> String {
    assert!(content.contains(from), "{path} does not contain {from:?}");
    content.replacen(from, to, 1)
}

/// A digest for the mutations that pin a base by one.
const DIGEST: &str = "@sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef";

/// One edit that breaks a layout rule: its name, the image it edits, and the edited text.
type Mutation = (&'static str, &'static Image, String);

/// The edits of the user and the base stage's posture: a controller running as root and an agent
/// as the unprivileged user (the per-image table), a base with a shell or by digest, a RUN in the
/// base, a USER in a target, the revision label, and the entrypoint.
fn posture_mutations() -> Vec<Mutation> {
    let static_base = "FROM dhi.io/static:20250419 AS base";
    let controller = read(&CONTROLLER);
    let agent = read(&AGENT);
    let compose = read(&AGENT_COMPOSE);
    vec![
        (
            "a controller running as root",
            &CONTROLLER,
            edit(CONTROLLER.path, &controller, "USER 65532:65532", "USER 0"),
        ),
        (
            "an agent running as the unprivileged user",
            &AGENT,
            edit(AGENT.path, &agent, "USER 0", "USER 65532"),
        ),
        (
            "an agent-compose running as the unprivileged user",
            &AGENT_COMPOSE,
            edit(AGENT_COMPOSE.path, &compose, "USER 0", "USER 65532"),
        ),
        (
            "a base by digest",
            &AGENT,
            edit(
                AGENT.path,
                &agent,
                static_base,
                &format!("FROM dhi.io/static:20250419{DIGEST} AS base"),
            ),
        ),
        (
            "a base with a shell",
            &AGENT,
            edit(
                AGENT.path,
                &agent,
                static_base,
                "FROM dhi.io/alpine:3.23 AS base",
            ),
        ),
        (
            "a RUN in the base",
            &AGENT,
            edit(AGENT.path, &agent, "USER 0\n", "USER 0\nRUN true\n"),
        ),
        (
            "a user set in a target",
            &AGENT,
            edit(
                AGENT.path,
                &agent,
                "FROM base AS runtime\n",
                "FROM base AS runtime\nUSER 0\n",
            ),
        ),
        (
            "no revision label",
            &CONTROLLER,
            edit(
                CONTROLLER.path,
                &controller,
                "org.opencontainers.image.revision=\"${COMMIT}\"",
                "org.opencontainers.image.revision=\"none\"",
            ),
        ),
        (
            "another entrypoint",
            &CONTROLLER,
            edit(
                CONTROLLER.path,
                &controller,
                r#"ENTRYPOINT ["/usr/local/bin/controller"]"#,
                r#"ENTRYPOINT ["/controller"]"#,
            ),
        ),
    ]
}

/// The edits of the stages: a build base by digest, a tool by tag alone, a stage after the default
/// target, a dist stage that is an image, the prebuilt binary or target from the build stage, the
/// state directory from the build stage, and a shell in the runtime target.
fn stage_mutations() -> Vec<Mutation> {
    let controller = read(&CONTROLLER);
    let agent = read(&AGENT);
    let compose = read(&AGENT_COMPOSE);
    vec![
        (
            "a build base by digest",
            &AGENT,
            edit(
                AGENT.path,
                &agent,
                "dhi.io/rust:1.98.1-debian13-dev AS build",
                &format!("dhi.io/rust:1.98.1-debian13-dev{DIGEST} AS build"),
            ),
        ),
        (
            "a tool by tag alone",
            &AGENT_COMPOSE,
            edit(
                AGENT_COMPOSE.path,
                &compose,
                "compose-bin:v5.8.1@sha256:37ba7d58d1177e10aa5a1bd0053aab6b8c4e09f20f24f5f27b5684bd430164cb",
                "compose-bin:v5.8.1",
            ),
        ),
        (
            "a stage after the default target",
            &AGENT,
            format!("{agent}\nFROM base AS extra\n"),
        ),
        (
            "a dist stage that is an image",
            &AGENT,
            edit(
                AGENT.path,
                &agent,
                "FROM scratch AS dist",
                "FROM dhi.io/static:20250419 AS dist",
            ),
        ),
        (
            "the prebuilt binary from the build stage",
            &AGENT,
            edit(
                AGENT.path,
                &agent,
                "COPY --from=dist --chmod=0755 agent-${TARGETOS}-${TARGETARCH}",
                "COPY --from=build --chmod=0755 /out/agent",
            ),
        ),
        (
            "the prebuilt target on the build stage",
            &CONTROLLER,
            edit(
                CONTROLLER.path,
                &controller,
                "FROM base AS prebuilt",
                "FROM build AS prebuilt",
            ),
        ),
        (
            "the state directory from the build stage",
            &CONTROLLER,
            edit(
                CONTROLLER.path,
                &controller,
                "COPY --from=data --chown=65532:65532",
                "COPY --from=build --chown=65532:65532",
            ),
        ),
        (
            "a shell in the runtime target",
            &AGENT,
            edit(
                AGENT.path,
                &agent,
                "FROM base AS runtime\n",
                "FROM base AS runtime\nSHELL [\"/bin/sh\", \"-c\"]\n",
            ),
        ),
    ]
}

/// The negative control of `rust_image_layouts`: each edit breaks one rule, and that rule's one
/// problem comes back, with the target's own for an edit of a target that the exact target lines
/// also catch.
#[test]
fn layout_checks_refuse_mutations() {
    for image in IMAGES {
        assert_no_problems(&layout_problems(image, &read(image)));
    }
    // A target holds exactly its binary's lines, so these edits are also that problem: the
    // prebuilt ancestry's when the target reads another stage, the target's lines when it adds one.
    let two = [
        "the prebuilt binary from the build stage",
        "the prebuilt target on the build stage",
        "a shell in the runtime target",
    ];
    for (name, image, broken) in posture_mutations().into_iter().chain(stage_mutations()) {
        let problems = layout_problems(image, &broken);
        let wanted = if two.contains(&name) { 2 } else { 1 };
        assert_eq!(problems.len(), wanted, "{name}: {problems:?}");
    }
}

/// The negative control of `downloads_are_checked`: a fetch without its check, a second fetch
/// beside one check, wget, and an ADD from a URL.
#[test]
fn download_checks_refuse_mutations() {
    let path = AGENT.path;
    let agent = read(&AGENT);
    assert_no_problems(&download_problems(path, &agent));
    for (name, broken) in [
        (
            "a fetch without its check",
            edit(
                path,
                &agent,
                "\t&& echo \"${zig_sha256}  /tmp/zig.tar.xz\" | sha256sum -c - \\\n",
                "",
            ),
        ),
        (
            "a second fetch",
            edit(
                path,
                &agent,
                "\t&& mkdir /opt/zig \\\n",
                "\t&& curl -fsSL -o /tmp/extra https://example.com/extra \\\n\t&& mkdir /opt/zig \\\n",
            ),
        ),
        (
            "wget",
            edit(
                path,
                &agent,
                "WORKDIR /src\n",
                "RUN wget https://example.com/x\nWORKDIR /src\n",
            ),
        ),
        (
            "an ADD from a URL",
            edit(
                path,
                &agent,
                "WORKDIR /src\n",
                "ADD https://example.com/x /x\nWORKDIR /src\n",
            ),
        ),
    ] {
        let problems = download_problems(path, &broken);
        assert_eq!(problems.len(), 1, "{name}: {problems:?}");
    }
}

/// The negative control of `syntax_directive_is_pinned`: no directive, one by tag alone, or
/// another frontend.
#[test]
fn syntax_checks_refuse_mutations() {
    let path = CONTROLLER.path;
    let content = read(&CONTROLLER);
    let first = content.lines().next().unwrap_or_default().to_owned();
    let tag_only = first
        .split_once('@')
        .map_or(first.clone(), |(tag, _)| tag.to_owned());
    for (name, broken) in [
        (
            "no directive",
            edit(path, &content, &format!("{first}\n"), ""),
        ),
        (
            "the directive by tag",
            edit(path, &content, &first, &tag_only),
        ),
        (
            "another frontend",
            edit(
                path,
                &content,
                "# syntax=docker/dockerfile:",
                "# syntax=example/dockerfile:",
            ),
        ),
    ] {
        assert!(
            !image::syntax_problems(path, &broken, true).is_empty(),
            "{name}: the frontend check passes"
        );
    }
}

/// The explicit tag each dhi.io repository's bases must carry: the Node line for node, the exact
/// release for rust (the musl standard libraries installed on it are of that one release), and the
/// dated tag for static. dhi.io republishes its tags with fixes, so a tag that floats past its
/// shape (a bare major, `latest`) moves the build under the same name.
const DHI_TAG_SHAPES: [(&str, &str); 3] = [
    ("dhi.io/node", r"^\d+(\.\d+){0,2}-"),
    ("dhi.io/rust", r"^\d+\.\d+\.\d+-"),
    ("dhi.io/static", r"^\d{8}(-|$)"),
];

/// What is wrong with how `image`, a dhi.io base, is tagged: a repository with no shape in
/// [`DHI_TAG_SHAPES`], or a tag not of its shape. Any other base is `base_problem`'s.
fn dhi_tag_problem(image: &str) -> Option<String> {
    if !dockerfile::from_dhi(image) {
        return None;
    }
    let repository = dockerfile::repository(image);
    let Some((_, shape)) = DHI_TAG_SHAPES
        .iter()
        .find(|(known, _)| *known == repository)
    else {
        return Some(format!(
            "{image:?} is from a dhi.io repository with no tag shape"
        ));
    };
    (!repo_meta::pattern(shape).is_match(dockerfile::tag(image)))
        .then(|| format!("{image:?} is not an explicit tag of the shape {shape}"))
}

/// The dhi.io tag problems of one Dockerfile.
fn dhi_tag_problems(path: &str, content: &str) -> Vec<String> {
    match dockerfile::parse(content) {
        Ok(stages) => stages
            .iter()
            .filter_map(|stage| dhi_tag_problem(&stage.image))
            .map(|problem| format!("{path}: {problem}"))
            .collect(),
        Err(error) => vec![format!("{path}: {error}")],
    }
}

/// Go: `TestEveryBaseIsPinned`'s tag shapes: every dhi.io base carries its repository's explicit
/// tag.
#[test]
fn dhi_bases_carry_their_tag_shape() {
    let problems: Vec<String> = IMAGES
        .iter()
        .flat_map(|image| dhi_tag_problems(image.path, &read(image)))
        .collect();
    assert_no_problems(&problems);
}

/// Go: `TestParseRejectsWhatTheAssertionsMustNotMiss`'s shapes, as the negative control: each
/// floating or unknown dhi.io tag is refused, each explicit one passes, and an edit of a real
/// Dockerfile to a floating Rust major is found.
#[test]
fn dhi_tag_checks_refuse_mutations() {
    for (name, image) in [
        ("a floating Rust major", "dhi.io/rust:1-debian13-dev"),
        (
            "a Rust line, not a release",
            "dhi.io/rust:1.98-debian13-dev",
        ),
        ("latest", "dhi.io/node:latest"),
        ("no tag", "dhi.io/static"),
        ("an undated static", "dhi.io/static:latest"),
        ("an unknown dhi.io repository", "dhi.io/python:3.13-dev"),
    ] {
        assert!(
            dhi_tag_problem(image).is_some(),
            "{name} ({image:?}) passes"
        );
    }
    for image in [
        "dhi.io/node:24-alpine3.23-dev",
        "dhi.io/rust:1.98.1-debian13-dev",
        "dhi.io/static:20250419",
        "docker.io/library/docker:29.10.0-cli",
    ] {
        assert_eq!(dhi_tag_problem(image), None, "{image:?} is refused");
    }
    let agent = read(&AGENT);
    let broken = edit(
        AGENT.path,
        &agent,
        "dhi.io/rust:1.98.1-debian13-dev AS build",
        "dhi.io/rust:1-debian13-dev AS build",
    );
    assert_eq!(
        dhi_tag_problems(AGENT.path, &broken).len(),
        1,
        "a floating Rust major"
    );
}
