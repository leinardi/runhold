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

//! How `.mk/image-test.mk` wires the prebuilt images' tiers (`scripts/image-test.sh`) into
//! make-common's `image.mk` (docs/rust-port.md, M6 phase 8):
//!
//! - the agents' tests build the prebuilt controller first, the fixture their full tier runs them
//!   beside, so an agent's target alone builds it too;
//! - the full tier's extra step runs the controller's parity checks on the controller's prebuilt
//!   image only (M6 decision 9), and `rust-controller-image-check` keeps the source build;
//! - a full tier on a foreign platform is refused by image.mk's guard before anything is built;
//! - one make run stamps every image with one build date, so the controller the agents' tests
//!   build cannot carry another date than the controller's own test expects.
//!
//! The facts come from make itself, with `docker` and `date` replaced by probes where a recipe
//! would run them. Each rule has a negative control.

use std::fs;
use std::os::unix::fs::PermissionsExt as _;
use std::path::Path;
use std::process::{Command, Output};

/// The images, as image.mk names their targets.
const IMAGES: [&str; 3] = ["controller", "agent", "agent-compose"];

/// Fixed version and commit stamps; the build date is left to each test.
const STAMPS: [&str; 2] = ["GIT_VERSION=v0.0.0-meta", "GIT_COMMIT=000000000000"];

/// What the probe `docker` writes when it is run, in the scratch directory.
const DOCKER_MARKER: &str = "docker-ran";

/// Writes an executable `sh` script at `path`.
fn script(path: &Path, body: &str) {
    fs::write(path, format!("#!/bin/sh\n{body}\n"))
        .unwrap_or_else(|error| panic!("write {}: {error}", path.display()));
    fs::set_permissions(path, fs::Permissions::from_mode(0o755))
        .unwrap_or_else(|error| panic!("chmod {}: {error}", path.display()));
}

/// Runs make in the repository with `arguments` and the fixed stamps, outside any make that runs
/// this test, with `bin`, when given, first on `PATH`. Returns the whole output, failed or not.
fn make(arguments: &[&str], bin: Option<&Path>) -> Output {
    let repo = meta::repo();
    let mut command = Command::new("make");
    command
        .current_dir(repo.path("."))
        .args(["--no-print-directory"])
        .args(arguments)
        .args(STAMPS)
        .env_remove("MAKEFLAGS")
        .env_remove("MFLAGS")
        .env_remove("MAKELEVEL")
        .env_remove("MAKEOVERRIDES")
        .env_remove("BUILD_DATE");
    if let Some(bin) = bin {
        let path = std::env::var("PATH").unwrap_or_default();
        command.env("PATH", format!("{}:{path}", bin.display()));
    }
    command
        .output()
        .unwrap_or_else(|error| panic!("run make {arguments:?}: {error}"))
}

/// make's stdout, which must have succeeded.
fn make_ok(arguments: &[&str], bin: Option<&Path>) -> String {
    let output = make(arguments, bin);
    let stdout = String::from_utf8_lossy(&output.stdout).into_owned();
    assert!(
        output.status.success(),
        "make {arguments:?} failed: {}\n{stdout}\n{}",
        output.status,
        String::from_utf8_lossy(&output.stderr)
    );
    stdout
}

/// The host's platform, as image.mk computes it, and another one.
fn platforms() -> (&'static str, &'static str) {
    if std::env::consts::ARCH == "aarch64" {
        ("linux/arm64", "linux/amd64")
    } else {
        ("linux/amd64", "linux/arm64")
    }
}

/// The prerequisites of `target` in make's rule database (`make -pn`), or `None` without a rule.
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

/// The agents' tests build the prebuilt controller first; the controller's own test builds nothing.
fn fixture_problems(database: &str) -> Vec<String> {
    let fixture = vec!["image-build-prebuilt-controller".to_owned()];
    let mut problems = Vec::new();
    for (image, wanted) in [
        ("controller", Vec::new()),
        ("agent", fixture.clone()),
        ("agent-compose", fixture),
    ] {
        let target = format!("image-test-{image}");
        let found = prerequisites(database, &target);
        if found.as_ref() != Some(&wanted) {
            problems.push(format!(
                "{target}'s prerequisites are {found:?}, want {wanted:?}"
            ));
        }
    }
    problems
}

/// The parity checks in one image's full-tier recipe (`make -n image-test-<image>`): the
/// controller's test runs them once, on its own prebuilt image, and an agent's never.
fn parity_problems(image: &str, recipe: &str, platform: &str) -> Vec<String> {
    let parity: Vec<&str> = recipe
        .lines()
        .filter(|line| line.contains("rust-controller-image-check.sh\" --parity"))
        .collect();
    let suffix = platform.replace('/', "-");
    let wanted = format!("--parity \"ghcr.io/leinardi/runhold-controller:prebuilt-{suffix}\"");
    match (image, parity.as_slice()) {
        ("controller", [line]) if line.ends_with(&wanted) => Vec::new(),
        ("controller", _) => vec![format!(
            "{image}'s full tier does not run the parity checks once with {wanted}: {parity:?}"
        )],
        (_, []) => Vec::new(),
        (_, _) => vec![format!(
            "{image}'s full tier runs the parity checks: {parity:?}"
        )],
    }
}

/// One image's full-tier recipe on the host platform, as a dry run.
fn full_tier_recipe(image: &str) -> String {
    let (host, _) = platforms();
    let platform = format!("IMAGE_PLATFORM={host}");
    make_ok(
        &[
            "-n",
            &format!("image-test-{image}"),
            &platform,
            "IMAGE_TEST_TIER=full",
        ],
        None,
    )
}

/// The agents' tests build the prebuilt controller, the fixture of their full tier.
#[test]
fn agent_tests_build_the_prebuilt_controller_first() {
    let problems = fixture_problems(&make_ok(&["-pn", "help"], None));
    assert!(problems.is_empty(), "{}", problems.join("\n"));
}

/// The full tier's extra step runs the parity checks on the controller's prebuilt image alone, and
/// `rust-controller-image-check` runs the source build.
#[test]
fn parity_checks_run_on_the_prebuilt_controller_only() {
    let (host, _) = platforms();
    let problems: Vec<String> = IMAGES
        .iter()
        .flat_map(|image| parity_problems(image, &full_tier_recipe(image), host))
        .collect();
    assert!(problems.is_empty(), "{}", problems.join("\n"));
    let source = make_ok(
        &[
            "-n",
            "-o",
            "docker-build-controller",
            "-o",
            "rust-test-agent-build",
            "rust-controller-image-check",
        ],
        None,
    );
    assert!(
        source.contains("rust-controller-image-check.sh\" --source-build")
            && !source.contains("--parity"),
        "rust-controller-image-check does not run the source build alone:\n{source}"
    );
}

/// Control: the rules refuse a controller recipe without the parity line or with it on another
/// image, an agent recipe with it, and an agent test without the controller fixture.
#[test]
fn image_test_rules_refuse_mutations() {
    let (host, _) = platforms();
    let recipe = full_tier_recipe("controller");
    assert!(parity_problems("controller", &recipe, host).is_empty());
    let line = recipe
        .lines()
        .find(|line| line.contains("--parity"))
        .unwrap_or_else(|| panic!("no parity line in:\n{recipe}"));
    let without = recipe.replace(line, "");
    let other = recipe.replace(line, &line.replace("runhold-controller:", "runhold-agent:"));
    assert_ne!(other, recipe, "the other-image control changed nothing");
    for (name, image, broken) in [
        ("no parity line", "controller", without.as_str()),
        ("another image", "controller", other.as_str()),
        ("an agent with parity", "agent", recipe.as_str()),
    ] {
        assert_eq!(parity_problems(image, broken, host).len(), 1, "{name}");
    }
    let database = make_ok(&["-pn", "help"], None);
    let broken = database.replacen(
        "image-test-agent: image-build-prebuilt-controller",
        "image-test-agent:",
        1,
    );
    assert_ne!(broken, database, "the database has no agent fixture rule");
    assert_eq!(fixture_problems(&broken).len(), 1, "no controller fixture");
}

/// The controller image checks build what they check and nothing else: the source build its
/// runtime image and the agent binary that collects the trust roots, and the parity run, handed a
/// prebuilt image, nothing (no second image to compare it with).
fn check_prerequisite_problems(database: &str) -> Vec<String> {
    let mut problems = Vec::new();
    for (target, wanted) in [
        (
            "rust-controller-image-check",
            &["docker-build-controller", "rust-test-agent-build"][..],
        ),
        ("rust-controller-image-parity", &[][..]),
    ] {
        let wanted: Vec<String> = wanted.iter().map(|name| (*name).to_owned()).collect();
        let found = prerequisites(database, target);
        if found.as_ref() != Some(&wanted) {
            problems.push(format!(
                "{target}'s prerequisites are {found:?}, want {wanted:?}"
            ));
        }
    }
    problems
}

/// The controller image checks build the controller image alone.
#[test]
fn controller_checks_build_only_what_they_check() {
    let problems = check_prerequisite_problems(&make_ok(&["-pn", "help"], None));
    assert!(problems.is_empty(), "{}", problems.join("\n"));
}

/// Control: a second image built for the source check, and one for the parity run, are found.
#[test]
fn controller_check_rules_refuse_mutations() {
    let database = make_ok(&["-pn", "help"], None);
    let head = "rust-controller-image-check: docker-build-controller";
    for (name, from, to) in [
        (
            "a second image for the source check",
            head,
            "rust-controller-image-check: docker-build-agent docker-build-controller",
        ),
        (
            "an image for the parity run",
            "rust-controller-image-parity:",
            "rust-controller-image-parity: docker-build-controller",
        ),
    ] {
        let broken = database.replacen(&format!("\n{from}"), &format!("\n{to}"), 1);
        assert_ne!(
            broken, database,
            "{name}: the database has no {from:?} rule"
        );
        assert_eq!(check_prerequisite_problems(&broken).len(), 1, "{name}");
    }
}

/// A scratch directory with a probe `docker` that records that it ran, then fails.
fn probe_docker() -> tempfile::TempDir {
    let scratch = tempfile::tempdir().unwrap_or_else(|error| panic!("scratch dir: {error}"));
    let marker = scratch.path().join(DOCKER_MARKER);
    script(
        &scratch.path().join("docker"),
        &format!("echo \"$@\" >> '{}'\nexit 99", marker.display()),
    );
    scratch
}

/// `make image-build-test-<image>` with the full tier on `platform`, the probe docker and a test
/// script that always fails.
fn build_test(image: &str, platform: &str, scratch: &Path) -> Output {
    let platform = format!("IMAGE_PLATFORM={platform}");
    make(
        &[
            &format!("image-build-test-{image}"),
            &platform,
            "IMAGE_TEST_TIER=full",
            "IMAGE_TEST_SCRIPT=/bin/false",
        ],
        Some(scratch),
    )
}

/// image.mk's guard refuses a full tier on a foreign platform as the first step of every
/// `image-build-test-<image>`, so neither docker nor the test script runs.
#[test]
fn foreign_full_tier_is_refused_before_any_build() {
    let (host, foreign) = platforms();
    let wanted = format!("the full tier runs on the host's platform ({host}), not {foreign}");
    for image in IMAGES {
        let scratch = probe_docker();
        let output = build_test(image, foreign, scratch.path());
        let stderr = String::from_utf8_lossy(&output.stderr);
        assert!(
            !output.status.success(),
            "{image}: a foreign full tier ran: {stderr}"
        );
        assert!(
            stderr.contains(&wanted),
            "{image}: refused, but not by the guard: {stderr}"
        );
        assert!(
            !scratch.path().join(DOCKER_MARKER).exists(),
            "{image}: docker ran before the guard"
        );
    }
}

/// Control: on the host platform the same target passes the guard and reaches docker (the probe),
/// so the check above would see a guard that let a foreign full tier through.
#[test]
fn host_full_tier_passes_the_guard_and_reaches_docker() {
    let (host, _) = platforms();
    let scratch = probe_docker();
    let output = build_test("agent", host, scratch.path());
    assert!(!output.status.success(), "the probe docker fails the build");
    let ran = fs::read_to_string(scratch.path().join(DOCKER_MARKER))
        .unwrap_or_else(|error| panic!("docker did not run on the host platform: {error}"));
    assert!(ran.contains("buildx build"), "{ran}");
}

/// A scratch directory with a probe `date` that prints a later second at each call.
fn probe_date() -> tempfile::TempDir {
    let scratch = tempfile::tempdir().unwrap_or_else(|error| panic!("scratch dir: {error}"));
    let counter = scratch.path().join("calls");
    script(
        &scratch.path().join("date"),
        &format!(
            "n=$(($(cat '{counter}' 2>/dev/null || echo 0) + 1))\n\
             echo \"$n\" > '{counter}'\n\
             printf '2026-01-01T00:00:%02dZ\\n' \"$n\"",
            counter = counter.display()
        ),
    );
    scratch
}

/// The distinct `BUILD_DATE` values the sub-makes of a dry run are handed.
fn build_dates(recipe: &str) -> Vec<String> {
    let mut dates: Vec<String> = recipe
        .split(" BUILD_DATE=\"")
        .skip(1)
        .filter_map(|rest| rest.split_once('"').map(|(date, _)| date.to_owned()))
        .collect();
    dates.sort();
    dates.dedup();
    dates
}

/// One make run hands every image the same build date, though the clock moves between reads.
#[test]
fn one_make_run_stamps_one_build_date() {
    let scratch = probe_date();
    let targets: Vec<String> = IMAGES
        .iter()
        .map(|image| format!("image-build-test-{image}"))
        .collect();
    let mut arguments: Vec<&str> = vec!["-n"];
    arguments.extend(targets.iter().map(String::as_str));
    let recipe = make_ok(&arguments, Some(scratch.path()));
    let calls = fs::read_to_string(scratch.path().join("calls")).unwrap_or_default();
    assert!(
        !calls.trim().is_empty(),
        "make never read the probe date:\n{recipe}"
    );
    let dates = build_dates(&recipe);
    assert_eq!(
        dates.len(),
        1,
        "the images get the dates {dates:?}:\n{recipe}"
    );
}

/// Control: the rule sees two dates in one run.
#[test]
fn build_date_rule_refuses_two_dates() {
    let recipe = "make a BUILD_DATE=\"2026-01-01T00:00:01Z\"\n\
                  make b BUILD_DATE=\"2026-01-01T00:00:02Z\"";
    assert_eq!(build_dates(recipe).len(), 2);
}
