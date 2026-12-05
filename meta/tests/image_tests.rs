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
//! make-common's `image.mk` (docs/internal/history/rust-port.md, M6 phase 8):
//!
//! - the agents' tests build the prebuilt controller first, the fixture their full tier runs them
//!   beside, so an agent's target alone builds it too;
//! - the controller's full tier is one run of the test script, which holds its identity, zoneinfo
//!   and trust-root checks (M7's cleanup ledger row 3), handed the host platform's agent asset,
//!   with no extra step after it;
//! - `image-source-check` builds the controller's runtime image alone and holds it to its build
//!   stage, never a prebuilt image;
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

/// The agents' tests build the prebuilt controller, the fixture of their full tier.
#[test]
fn agent_tests_build_the_prebuilt_controller_first() {
    let problems = fixture_problems(&make_ok(&["-pn", "help"], None));
    assert!(problems.is_empty(), "{}", problems.join("\n"));
}

/// What the probe test script writes, one line per run, in the scratch directory.
const TIER_RECORD: &str = "tier-runs";

/// A scratch directory with a probe `docker` (as [`probe_docker`]) and a probe test script that
/// records each run, `<IMAGE_TEST_AGENT_BINARY>|<arguments>`, then passes.
fn probe_tier() -> tempfile::TempDir {
    let scratch = probe_docker();
    let record = scratch.path().join(TIER_RECORD);
    script(
        &scratch.path().join("image-test"),
        &format!(
            "printf '%s|%s\\n' \"${{IMAGE_TEST_AGENT_BINARY:-}}\" \"$*\" >> '{}'",
            record.display()
        ),
    );
    scratch
}

/// The controller's full tier on the host platform, run through image.mk with the probes, and
/// what the probe test script recorded.
fn controller_full_tier_runs() -> String {
    let (host, _) = platforms();
    let scratch = probe_tier();
    let platform = format!("IMAGE_PLATFORM={host}");
    let script = format!(
        "IMAGE_TEST_SCRIPT={}",
        scratch.path().join("image-test").display()
    );
    make_ok(
        &[
            "image-test-controller",
            &platform,
            "IMAGE_TEST_TIER=full",
            &script,
        ],
        Some(scratch.path()),
    );
    fs::read_to_string(scratch.path().join(TIER_RECORD))
        .unwrap_or_else(|error| panic!("the probe test script did not run: {error}"))
}

/// The controller's full tier is one run of the test script, which holds the identity, zoneinfo
/// and trust-root checks, with no extra step after it, handed the host platform's agent asset.
fn controller_tier_problems(runs: &str, host: &str) -> Vec<String> {
    let suffix = host.replace('/', "-");
    let wanted = format!("/dist/agent-{suffix}");
    match runs.lines().collect::<Vec<_>>().as_slice() {
        [run] => match run.split_once('|') {
            Some((agent, _)) if agent.ends_with(&wanted) => Vec::new(),
            _ => vec![format!(
                "the controller's full tier is not handed the agent asset ...{wanted}: {run}"
            )],
        },
        runs => vec![format!(
            "the controller's full tier runs the test script {} times, want once: {runs:?}",
            runs.len()
        )],
    }
}

/// The controller's full tier runs its checks in the test script, with the agent asset.
#[test]
fn controller_full_tier_runs_once_with_the_agent_asset() {
    let (host, _) = platforms();
    let problems = controller_tier_problems(&controller_full_tier_runs(), host);
    assert!(problems.is_empty(), "{}", problems.join("\n"));
}

/// Control: a second run (an extra step), the controller asset in the agent's place and no agent
/// are each found.
#[test]
fn controller_tier_rule_refuses_mutations() {
    let (host, _) = platforms();
    let runs = controller_full_tier_runs();
    assert!(controller_tier_problems(&runs, host).is_empty(), "{runs}");
    let suffix = host.replace('/', "-");
    let swapped = runs.replace(
        &format!("/dist/agent-{suffix}|"),
        &format!("/dist/controller-{suffix}|"),
    );
    assert_ne!(swapped, runs, "the run names no agent asset: {runs}");
    let twice = format!("{runs}{runs}");
    let without = runs
        .split_once('|')
        .map(|(_, rest)| format!("|{rest}"))
        .unwrap_or_default();
    for (name, broken) in [
        ("an extra run", twice.as_str()),
        ("the controller as the agent", swapped.as_str()),
        ("no agent", without.as_str()),
    ] {
        assert_eq!(controller_tier_problems(broken, host).len(), 1, "{name}");
    }
}

/// Control: the rule refuses an agent test without the controller fixture.
#[test]
fn fixture_rule_refuses_mutations() {
    let database = make_ok(&["-pn", "help"], None);
    let broken = database.replacen(
        "image-test-agent: image-build-prebuilt-controller",
        "image-test-agent:",
        1,
    );
    assert_ne!(broken, database, "the database has no agent fixture rule");
    assert_eq!(fixture_problems(&broken).len(), 1, "no controller fixture");
}

/// `image-source-check` builds the controller's runtime image alone, and runs the test script's
/// source build on it: never on a prebuilt image, and against the controller's Dockerfile.
fn source_check_problems(database: &str, recipe: &str) -> Vec<String> {
    let mut problems = Vec::new();
    let wanted = vec!["docker-build-controller".to_owned()];
    let found = prerequisites(database, "image-source-check");
    if found.as_ref() != Some(&wanted) {
        problems.push(format!(
            "image-source-check's prerequisites are {found:?}, want {wanted:?}"
        ));
    }
    let runtime = "--image \"ghcr.io/leinardi/runhold-controller:v0.0.0-meta\"";
    if !(recipe.contains("--source-build \"")
        && recipe.contains("/deployments/docker/controller.Dockerfile\"")
        && recipe.contains(runtime)
        && !recipe.contains("prebuilt"))
    {
        problems.push(format!(
            "image-source-check does not run the source build on the runtime image alone:\n{recipe}"
        ));
    }
    problems
}

/// `image-source-check`'s recipe, as a dry run without its prerequisite.
fn source_check_recipe() -> String {
    make_ok(
        &["-n", "-o", "docker-build-controller", "image-source-check"],
        None,
    )
}

/// The source build checks the runtime image it builds, and builds nothing else.
#[test]
fn source_check_builds_and_checks_the_runtime_image_alone() {
    let database = make_ok(&["-pn", "help"], None);
    let problems = source_check_problems(&database, &source_check_recipe());
    assert!(problems.is_empty(), "{}", problems.join("\n"));
}

/// Control: a second image built, a prebuilt image checked, and a recipe without the source build
/// are each found.
#[test]
fn source_check_rules_refuse_mutations() {
    let database = make_ok(&["-pn", "help"], None);
    let recipe = source_check_recipe();
    assert!(source_check_problems(&database, &recipe).is_empty());
    let head = "\nimage-source-check: docker-build-controller";
    let extra = database.replacen(
        head,
        "\nimage-source-check: docker-build-agent docker-build-controller",
        1,
    );
    assert_ne!(extra, database, "the database has no {head:?} rule");
    assert_eq!(
        source_check_problems(&extra, &recipe).len(),
        1,
        "a second image"
    );
    let prebuilt = recipe.replace(
        "runhold-controller:v0.0.0-meta",
        "runhold-controller:prebuilt-linux-amd64",
    );
    let without = recipe.replace("--source-build", "--binary");
    for (name, broken) in [
        ("a prebuilt image", prebuilt.as_str()),
        ("no source build", without.as_str()),
    ] {
        assert_ne!(broken, recipe, "{name}: the recipe changed nothing");
        assert_eq!(source_check_problems(&database, broken).len(), 1, "{name}");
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
