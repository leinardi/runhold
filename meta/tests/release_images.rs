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

//! The release build and the prebuilt images, as the Makefile wires make-common's
//! `rust-release.mk` and `image.mk` (docs/rust-port.md, M6 decision 4):
//!
//! - `image.mk` sees the three `rust-*` images alone, since only they have a prebuilt stage,
//!   while docker.mk's `docker-build` still builds all six images;
//! - the release assets are `dist/<bin>-linux-<arch>` for both binaries and both platforms, beside
//!   the Go builds' `dist/controller` and `dist/agent`, stamped through `RUNHOLD_VERSION`;
//! - each prebuilt image is built from its Rust Dockerfile's prebuilt target with the `dist`
//!   context, and tested against the asset of the binary it carries.
//!
//! The facts come from make itself (`make -pn` for the rule database, `make -n` for the recipes),
//! since the split relies on when make expands the list. The rules are functions of that text, so
//! each has negative controls.

use std::process::Command;

/// The Rust images, in the order `image.mk` must list them, with the Dockerfile and the binary of
/// each.
const RUST_IMAGES: [(&str, &str, &str); 3] = [
    (
        "rust-controller",
        "deployments/docker/rust/controller.Dockerfile",
        "controller",
    ),
    (
        "rust-agent",
        "deployments/docker/rust/agent.Dockerfile",
        "agent",
    ),
    (
        "rust-agent-compose",
        "deployments/docker/rust/agent-compose.Dockerfile",
        "agent",
    ),
];

/// Every image docker.mk builds: the Go images and the Rust ones, until M7 removes the Go ones.
const ALL_IMAGES: [&str; 6] = [
    "controller",
    "agent",
    "agent-compose",
    "rust-controller",
    "rust-agent",
    "rust-agent-compose",
];

/// The release binaries and platforms, `<bin>-<os>-<arch>` each.
const ASSETS: [&str; 4] = [
    "controller-linux-amd64",
    "agent-linux-amd64",
    "controller-linux-arm64",
    "agent-linux-arm64",
];

/// Fixed stamps, so the recipes are the same on every run.
const STAMPS: [&str; 3] = [
    "GIT_VERSION=v0.0.0-meta",
    "GIT_COMMIT=000000000000",
    "BUILD_DATE=2026-01-01T00:00:00Z",
];

/// Runs make in the repository with `arguments` and the fixed stamps, outside any make that runs
/// this test: the variables a parent make exports (its flags, its level, a jobserver) are removed,
/// so this run reads the Makefile alone. A dry run (`-n`) runs no recipe.
fn make(arguments: &[&str]) -> String {
    let repo = meta::repo();
    let output = Command::new("make")
        .current_dir(repo.path("."))
        .args(["--no-print-directory"])
        .args(arguments)
        .args(STAMPS)
        .env_remove("MAKEFLAGS")
        .env_remove("MFLAGS")
        .env_remove("MAKELEVEL")
        .env_remove("MAKEOVERRIDES")
        .output()
        .unwrap_or_else(|error| panic!("run make {arguments:?}: {error}"));
    let stdout = String::from_utf8_lossy(&output.stdout).into_owned();
    assert!(
        output.status.success(),
        "make {arguments:?} failed: {}\n{stdout}\n{}",
        output.status,
        String::from_utf8_lossy(&output.stderr)
    );
    stdout
}

/// The prerequisites of `target` in make's rule database (`make -pn`): the words after
/// `target:` on its one rule line, or `None` when there is no such line.
fn prerequisites(database: &str, target: &str) -> Option<Vec<String>> {
    let head = format!("{target}:");
    let found: Vec<&str> = database
        .lines()
        .filter_map(|line| line.strip_prefix(head.as_str()))
        .filter(|rest| !rest.starts_with([':', '=']))
        .collect();
    match found.as_slice() {
        [rest] => Some(rest.split_whitespace().map(str::to_owned).collect()),
        _ => None,
    }
}

/// The image aggregates: `image.mk`'s three hold exactly the `rust-*` images, in order, and
/// docker.mk's `docker-build` exactly all six.
fn aggregate_problems(database: &str) -> Vec<String> {
    let mut problems = Vec::new();
    for aggregate in ["image-build-test", "image-build-prebuilt", "image-test"] {
        let wanted: Vec<String> = RUST_IMAGES
            .iter()
            .map(|(image, _, _)| format!("{aggregate}-{image}"))
            .collect();
        let found = prerequisites(database, aggregate);
        if found.as_ref() != Some(&wanted) {
            problems.push(format!(
                "{aggregate}'s prerequisites are {found:?}, want exactly {wanted:?}"
            ));
        }
    }
    let wanted: Vec<String> = ALL_IMAGES
        .iter()
        .map(|image| format!("docker-build-{image}"))
        .collect();
    let found = prerequisites(database, "docker-build");
    if found.as_ref() != Some(&wanted) {
        problems.push(format!(
            "docker-build's prerequisites are {found:?}, want exactly {wanted:?}"
        ));
    }
    problems
}

/// The release recipe (`make -n rust-release-binaries`): one static build per platform of both
/// binaries, stamped through `RUNHOLD_VERSION`, and a copy of each into its asset under `dist`;
/// none onto the Go builds' `dist/controller` or `dist/agent`.
fn release_problems(recipe: &str, dist: &str) -> Vec<String> {
    let mut problems = Vec::new();
    let builds: Vec<&str> = recipe
        .lines()
        .filter(|line| line.contains(" zigbuild "))
        .collect();
    if builds.len() != 2 {
        problems.push(format!(
            "{} zigbuild runs, want one per platform: {builds:?}",
            builds.len()
        ));
    }
    for build in &builds {
        if !build.contains("--bin controller --bin agent")
            || !build.contains("RUNHOLD_VERSION=\"v0.0.0-meta\"")
        {
            problems.push(format!(
                "the build does not stamp RUNHOLD_VERSION for both binaries: {build}"
            ));
        }
    }
    let mut copied: Vec<String> = recipe
        .lines()
        .filter_map(|line| line.strip_prefix("cp "))
        .filter_map(|line| line.rsplit_once(' '))
        .map(|(_, destination)| destination.trim_matches('"').to_owned())
        .collect();
    copied.sort();
    let mut wanted: Vec<String> = ASSETS
        .iter()
        .map(|asset| format!("{dist}/{asset}"))
        .collect();
    wanted.sort();
    if copied != wanted {
        problems.push(format!(
            "the assets are {copied:?}, want exactly {wanted:?}"
        ));
    }
    problems
}

/// One image's recipes (`make -n image-build-prebuilt-<image> image-test-<image>`): the one build
/// of the image's Rust Dockerfile takes its prebuilt target with the `dist` context, and the test
/// checks the asset of the binary the image carries. The build line is found by its Dockerfile,
/// since an agent's test also builds the prebuilt controller, its full tier's fixture.
fn image_problems(
    image: &str,
    dockerfile: &str,
    binary: &str,
    recipe: &str,
    dist: &str,
) -> Vec<String> {
    let file = format!("-f \"{dockerfile}\"");
    let builds: Vec<&str> = recipe
        .lines()
        .filter(|line| line.contains(" buildx build ") && line.contains(&file))
        .collect();
    let [build] = builds.as_slice() else {
        return vec![format!(
            "{image}'s recipes build {file} {} times, want once:\n{recipe}",
            builds.len()
        )];
    };
    let mut problems = Vec::new();
    for wanted in [
        "--target prebuilt".to_owned(),
        format!("--build-context dist=\"{dist}\""),
    ] {
        if !build.contains(&wanted) {
            problems.push(format!("{image}'s build does not pass {wanted}: {build}"));
        }
    }
    let wanted = format!("--binary \"{dist}/{binary}-linux-amd64\"");
    if !recipe.contains(&wanted) {
        problems.push(format!("{image}'s test does not pass {wanted}:\n{recipe}"));
    }
    problems
}

/// Make's `RUST_RELEASE_DIR`, `$(REPO_ROOT)/dist`: the root is canonicalized, as
/// `git rev-parse --show-toplevel` gives it, because `dist/` itself is gitignored and absent on
/// a fresh checkout.
fn dist() -> String {
    let root = meta::repo()
        .path(".")
        .canonicalize()
        .unwrap_or_else(|error| panic!("the repository root: {error}"));
    root.join("dist").display().to_string()
}

fn assert_no_problems(problems: &[String]) {
    assert!(problems.is_empty(), "{}", problems.join("\n"));
}

/// `image.mk` builds and tests the Rust images alone; `docker-build` still builds all six.
#[test]
fn image_targets_are_the_rust_images() {
    assert_no_problems(&aggregate_problems(&make(&["-pn", "help"])));
}

/// The release assets: both binaries for both platforms, named `<bin>-linux-<arch>`.
#[test]
fn release_assets_sit_beside_the_go_builds() {
    let recipe = make(&["-n", "rust-release-binaries"]);
    assert_no_problems(&release_problems(&recipe, &dist()));
}

/// Each prebuilt image is built from its own Dockerfile and tested against its own binary.
#[test]
fn prebuilt_images_carry_their_assets() {
    let dist = dist();
    let problems: Vec<String> = RUST_IMAGES
        .iter()
        .flat_map(|(image, dockerfile, binary)| {
            let recipe = make(&[
                "-n",
                &format!("image-build-prebuilt-{image}"),
                &format!("image-test-{image}"),
                "IMAGE_PLATFORM=linux/amd64",
            ]);
            image_problems(image, dockerfile, binary, &recipe, &dist)
        })
        .collect();
    assert_no_problems(&problems);
}

/// The negative controls, on make's own output with one fact changed: a Go image in an image.mk
/// aggregate, one missing from docker-build, an asset onto a Go build or missing, a build that
/// skips a binary or the stamp, and an image built from another Dockerfile or tested against the
/// other binary.
#[test]
fn release_checks_refuse_mutations() {
    let database = make(&["-pn", "help"]);
    let dist = dist();
    assert_no_problems(&aggregate_problems(&database));
    let edit = |text: &str, from: &str, to: &str| {
        assert!(text.contains(from), "the output does not contain {from:?}");
        text.replacen(from, to, 1)
    };
    for (name, broken) in [
        (
            "a Go image in image-build-test",
            edit(
                &database,
                "image-build-test: image-build-test-rust-controller",
                "image-build-test: image-build-test-controller image-build-test-rust-controller",
            ),
        ),
        (
            "an image missing from docker-build",
            edit(
                &database,
                "docker-build: docker-build-controller ",
                "docker-build: ",
            ),
        ),
    ] {
        assert_eq!(aggregate_problems(&broken).len(), 1, "{name}");
    }

    let recipe = make(&["-n", "rust-release-binaries"]);
    assert_no_problems(&release_problems(&recipe, &dist));
    for (name, broken) in [
        (
            "an asset onto the Go build",
            edit(
                &recipe,
                &format!("{dist}/controller-linux-amd64"),
                &format!("{dist}/controller"),
            ),
        ),
        (
            "no agent binary",
            edit(&recipe, "--bin controller --bin agent", "--bin controller"),
        ),
        (
            "no version stamp",
            edit(&recipe, "RUNHOLD_VERSION=", "VERSION="),
        ),
    ] {
        assert_eq!(release_problems(&broken, &dist).len(), 1, "{name}");
    }

    let (image, dockerfile, binary) = RUST_IMAGES[2];
    let recipe = make(&[
        "-n",
        &format!("image-build-prebuilt-{image}"),
        &format!("image-test-{image}"),
        "IMAGE_PLATFORM=linux/amd64",
    ]);
    assert_no_problems(&image_problems(image, dockerfile, binary, &recipe, &dist));
    for (name, broken) in [
        (
            "the Go Dockerfile",
            edit(
                &recipe,
                dockerfile,
                "deployments/docker/agent-compose.Dockerfile",
            ),
        ),
        (
            "the controller binary",
            edit(
                &recipe,
                &format!("{dist}/agent-linux-amd64"),
                &format!("{dist}/controller-linux-amd64"),
            ),
        ),
        (
            "the runtime target",
            edit(
                &recipe,
                &format!("--target prebuilt --build-context dist=\"{dist}\" -f \"{dockerfile}\""),
                &format!("--target runtime --build-context dist=\"{dist}\" -f \"{dockerfile}\""),
            ),
        ),
    ] {
        assert_eq!(
            image_problems(image, dockerfile, binary, &broken, &dist).len(),
            1,
            "{name}"
        );
    }
}
