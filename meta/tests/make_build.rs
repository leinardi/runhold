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

//! `make build` makes both binaries: web.mk's `build` builds the SPA, then runs
//! `WEB_BUILD_NEXT`, which the Makefile sets to run.mk's `rust-dist-bins`, and that runs
//! make-common's `rust-dist` once for each of `RUST_DIST_BINS`, `controller` and `agent`.
//! Without the setting, web.mk falls through to `rust-dist`, which builds `BIN_NAME` alone, and
//! `dist/agent` would be stale or missing. `make run` builds the same two into `dist/run` in a local
//! profile of its own, and `web-build` syncs only what changed into the dist the controller embeds.
//!
//! The facts come from make: its database (`make -pn`) for the two settings, and a real run of
//! `make build` with the SPA build left alone (`-o web-build`), cargo replaced by a probe that
//! records each build and writes the binary it was asked for, and the target and dist directories
//! in a scratch directory. Each rule is a function of make's output, with negative controls.

use std::fs;
use std::os::unix::fs::PermissionsExt as _;
use std::path::Path;
use std::process::{Command, Output};
use std::time::{Duration, SystemTime};

/// The binaries `make build` makes, in order.
const BINARIES: [&str; 2] = ["controller", "agent"];

/// A fixed version, so the stamp each build sees is known.
const VERSION: &str = "v0.0.0-meta";

/// The probe cargo: one line per call, `<binary> RUNHOLD_VERSION=<value>`, then the binary it was
/// asked for, where rust-dist copies it from.
const CARGO_PROBE: &str = r#"#!/bin/sh
bin=
while [ "$#" -gt 0 ]; do
  if [ "$1" = --bin ]; then bin=$2; fi
  shift
done
echo "$bin RUNHOLD_VERSION=${RUNHOLD_VERSION-unset}" >> "$PROBE_LOG"
mkdir -p "$PROBE_TARGET/release"
echo "$bin" > "$PROBE_TARGET/release/$bin"
"#;

/// Runs make in the repository with `arguments`, outside any make that runs this test.
fn make(arguments: &[&str], environment: &[(&str, &Path)]) -> Output {
    let repo = meta::repo();
    Command::new("make")
        .current_dir(repo.path("."))
        .args(["--no-print-directory"])
        .args(arguments)
        .arg(format!("GIT_VERSION={VERSION}"))
        .env_remove("MAKEFLAGS")
        .env_remove("MFLAGS")
        .env_remove("MAKELEVEL")
        .env_remove("MAKEOVERRIDES")
        .env_remove("RUNHOLD_VERSION")
        .env_remove("RUST_DIST_PROFILE")
        .env_remove("RUN_DIST_PROFILE")
        .envs(environment.iter().copied())
        .output()
        .unwrap_or_else(|error| panic!("run make {arguments:?}: {error}"))
}

fn stdout_of(arguments: &[&str], output: &Output) -> String {
    let stdout = String::from_utf8_lossy(&output.stdout).into_owned();
    assert!(
        output.status.success(),
        "make {arguments:?} failed: {}\n{stdout}\n{}",
        output.status,
        String::from_utf8_lossy(&output.stderr)
    );
    stdout
}

/// The value make's database gives `variable`, or `None` when it has none.
fn variable<'database>(database: &'database str, variable: &str) -> Option<&'database str> {
    database.lines().find_map(|line| {
        let rest = line.strip_prefix(variable)?;
        rest.strip_prefix(" := ")
            .or_else(|| rest.strip_prefix(" = "))
    })
}

/// What is wrong with the two settings: `WEB_BUILD_NEXT` must be `rust-dist-bins` and
/// `RUST_DIST_BINS` exactly [`BINARIES`].
fn setting_problems(database: &str) -> Vec<String> {
    let mut problems = Vec::new();
    let next = variable(database, "WEB_BUILD_NEXT");
    if next != Some("rust-dist-bins") {
        problems.push(format!(
            "WEB_BUILD_NEXT is {next:?}, want rust-dist-bins, which builds every binary"
        ));
    }
    let binaries: Option<Vec<&str>> =
        variable(database, "RUST_DIST_BINS").map(|value| value.split_whitespace().collect());
    if binaries.as_deref() != Some(&BINARIES[..]) {
        problems.push(format!(
            "RUST_DIST_BINS is {binaries:?}, want exactly {BINARIES:?}"
        ));
    }
    problems
}

/// What is wrong with one `make build`: the probe's `log` must hold one build of each binary, in
/// order, each stamped with [`VERSION`], and `dist` must hold each binary that build wrote.
fn build_problems(log: &str, dist: &Path) -> Vec<String> {
    let mut problems = Vec::new();
    let wanted: Vec<String> = BINARIES
        .iter()
        .map(|binary| format!("{binary} RUNHOLD_VERSION={VERSION}"))
        .collect();
    let builds: Vec<&str> = log.lines().collect();
    if builds != wanted {
        problems.push(format!(
            "make build ran the builds {builds:?}, want exactly {wanted:?}"
        ));
    }
    for binary in BINARIES {
        let path = dist.join(binary);
        match fs::read_to_string(&path) {
            Ok(content) if content.trim() == binary => {}
            Ok(content) => problems.push(format!(
                "{} holds {content:?}, not the {binary} build",
                path.display()
            )),
            Err(error) => problems.push(format!("{}: {error}", path.display())),
        }
    }
    problems
}

/// A real `make build` with `extra`, the SPA build left alone and cargo the probe: the probe's
/// log, and the scratch directory holding `dist`.
fn build(extra: &[&str]) -> (String, tempfile::TempDir) {
    let scratch = tempfile::tempdir().unwrap_or_else(|error| panic!("scratch dir: {error}"));
    let cargo = scratch.path().join("cargo.sh");
    fs::write(&cargo, CARGO_PROBE)
        .unwrap_or_else(|error| panic!("write {}: {error}", cargo.display()));
    fs::set_permissions(&cargo, fs::Permissions::from_mode(0o755))
        .unwrap_or_else(|error| panic!("chmod {}: {error}", cargo.display()));
    let log = scratch.path().join("builds.log");
    let target = scratch.path().join("target");
    let settings = [
        format!("CARGO={}", cargo.display()),
        format!("RUST_TARGET_DIR={}", target.display()),
        format!("DIST_DIR={}", scratch.path().join("dist").display()),
    ];
    let mut arguments: Vec<&str> = vec!["-o", "web-build"];
    arguments.extend(settings.iter().map(String::as_str));
    arguments.extend_from_slice(extra);
    arguments.push("build");
    let output = make(
        &arguments,
        &[("PROBE_LOG", &log), ("PROBE_TARGET", &target)],
    );
    stdout_of(&arguments, &output);
    let builds = fs::read_to_string(&log).unwrap_or_default();
    (builds, scratch)
}

fn database() -> String {
    let arguments = ["-pn", "help"];
    stdout_of(&arguments, &make(&arguments, &[]))
}

/// A dry run of the goals, with nothing read from cargo and fixed output paths. It still runs the
/// makes its recipes start, so it prints each cargo build and each copy into a dist directory.
fn dry_run(arguments: &[&str]) -> String {
    dry_run_with(arguments, &[])
}

/// [`dry_run`] with `environment` added to make's.
fn dry_run_with(arguments: &[&str], environment: &[(&str, &Path)]) -> String {
    let mut all = vec![
        "-n",
        "CARGO=cargo",
        "RUST_TARGET_DIR=/scratch/target",
        "DIST_DIR=/scratch/dist",
    ];
    all.extend_from_slice(arguments);
    stdout_of(&all, &make(&all, environment))
}

/// The builds of a dry run, sorted: each cargo build as <profile flag> <binary>, and each copy of a
/// binary as printed.
fn builds_in(recipe: &str) -> Vec<String> {
    let mut found: Vec<String> = recipe
        .lines()
        .filter_map(|line| {
            if line.starts_with("cp ") {
                return Some(line.to_owned());
            }
            let (_, build) = line.split_once(" cargo build ")?;
            Some(build.replace(" --locked --bin", ""))
        })
        .collect();
    found.sort();
    found
}

/// What building both binaries in a profile into a directory prints, as [`builds_in`] reads it.
fn builds_of(flag: &str, profile: &str, directory: &str) -> Vec<String> {
    let mut wanted: Vec<String> = BINARIES
        .iter()
        .flat_map(|binary| {
            [
                format!("{flag} \"{binary}\""),
                format!("cp \"/scratch/target/{profile}/{binary}\" \"{directory}/{binary}\""),
            ]
        })
        .collect();
    wanted.sort();
    wanted
}

fn local_builds() -> Vec<String> {
    builds_of(
        "--profile \"dist-local\"",
        "dist-local",
        "/scratch/dist/run",
    )
}

fn release_builds() -> Vec<String> {
    builds_of("--release", "release", "/scratch/dist")
}

/// `make run` builds the quick local profile into a directory of its own, `make build` the release
/// profile into dist, and `RUN_DIST_PROFILE` chooses run's.
#[test]
fn run_builds_dist_local_and_build_builds_release() {
    assert_eq!(builds_in(&dry_run(&["run"])), local_builds());
    assert_eq!(builds_in(&dry_run(&["build"])), release_builds());
    assert_eq!(
        builds_in(&dry_run(&["run", "RUN_DIST_PROFILE=release"])),
        builds_of("--release", "release", "/scratch/dist/run")
    );
}

/// run's profile and directory reach no other goal of the same make, and the SPA they share is
/// built once.
#[test]
fn run_leaves_the_other_goals_their_profile() {
    let mut both = local_builds();
    both.extend(release_builds());
    both.sort();
    let recipe = dry_run(&["build", "run"]);
    assert_eq!(builds_in(&recipe), both);
    assert_eq!(recipe.matches(" run build -- ").count(), 1, "{recipe}");

    let mut dist: Vec<String> = local_builds();
    dist.extend(
        release_builds()
            .into_iter()
            .filter(|line| line.contains("controller")),
    );
    dist.sort();
    assert_eq!(builds_in(&dry_run(&["rust-dist", "run"])), dist);
}

/// A `RUST_DIST_PROFILE` the caller gives, on the command line or in the environment, is run's
/// profile too, and `RUN_DIST_PROFILE` wins over it, for run alone.
#[test]
fn run_takes_the_callers_profile() {
    let dev = builds_of("--profile \"dev\"", "debug", "/scratch/dist/run");
    assert_eq!(builds_in(&dry_run(&["run", "RUST_DIST_PROFILE=dev"])), dev);
    assert_eq!(
        builds_in(&dry_run(&[
            "run",
            "RUST_DIST_PROFILE=release",
            "RUN_DIST_PROFILE=dev"
        ])),
        dev
    );
    let environment = [("RUST_DIST_PROFILE", Path::new("dev"))];
    assert_eq!(builds_in(&dry_run_with(&["run"], &environment)), dev);
}

/// Control: a profile that does reach every goal, as one exported for run would, is seen.
#[test]
fn a_profile_that_reaches_every_goal_is_seen() {
    let recipe = dry_run(&["build", "run", "RUST_DIST_PROFILE=dist-local"]);
    let mut both = local_builds();
    both.extend(release_builds());
    both.sort();
    assert_ne!(builds_in(&recipe), both);
}

/// The probe npm: `npm --prefix <dir> run build [-- --outDir <out> --emptyOutDir]` empties the
/// output directory and writes the SPA in `PROBE_SPA` there, every file new, as vite build does.
const NPM_PROBE: &str = r#"#!/bin/sh
set -eu
web=$2
out=dist
shift 2
while [ "$#" -gt 0 ]; do
  if [ "$1" = --outDir ]; then out=$2; fi
  shift
done
rm -rf "$web/$out"
mkdir -p "$web/$out"
cp -r "$PROBE_SPA/." "$web/$out/"
"#;

fn write(path: &Path, content: &str) {
    if let Some(parent) = path.parent() {
        fs::create_dir_all(parent)
            .unwrap_or_else(|error| panic!("create {}: {error}", parent.display()));
    }
    fs::write(path, content).unwrap_or_else(|error| panic!("write {}: {error}", path.display()));
}

fn write_script(path: &Path, body: &str) {
    write(path, body);
    fs::set_permissions(path, fs::Permissions::from_mode(0o755))
        .unwrap_or_else(|error| panic!("chmod {}: {error}", path.display()));
}

/// The system's rsync, which a wrapper under test runs.
fn real_rsync() -> String {
    let output = Command::new("sh")
        .args(["-c", "command -v rsync"])
        .output()
        .unwrap_or_else(|error| panic!("look for rsync: {error}"));
    assert!(
        output.status.success(),
        "rsync is not on PATH: make web-build and this test need it (CONTRIBUTING.md)"
    );
    String::from_utf8_lossy(&output.stdout).trim().to_owned()
}

/// Runs the real `make web-build` on a scratch app: a new SPA (one file unchanged, one changed, one
/// added) over an embedded dist that also holds a stale file, all of it an hour old. `rsync` replaces
/// the rsync make finds, and `extra` is added to make's arguments. Returns what is wrong with the
/// dist it leaves.
fn sync_problems(rsync: Option<&str>, extra: &[&str]) -> Vec<String> {
    real_rsync();
    let scratch = tempfile::tempdir().unwrap_or_else(|error| panic!("scratch dir: {error}"));
    let (web, spa, bin) = (
        scratch.path().join("web"),
        scratch.path().join("spa"),
        scratch.path().join("bin"),
    );
    for name in [
        "package.json",
        "package-lock.json",
        "node_modules/.package-lock.json",
    ] {
        write(&web.join(name), "{}");
    }
    write_script(&bin.join("npm"), NPM_PROBE);
    if let Some(body) = rsync {
        write_script(&bin.join("rsync"), body);
    }
    for (name, content) in [
        ("same.js", "same"),
        ("index.html", "new"),
        ("added.js", "added"),
    ] {
        write(&spa.join(name), content);
    }
    let dist = web.join("dist");
    let hour_ago = SystemTime::now() - Duration::from_hours(1);
    for (name, content) in [
        ("same.js", "same"),
        ("index.html", "old"),
        ("stale.js", "stale"),
    ] {
        write(&dist.join(name), content);
        fs::File::options()
            .write(true)
            .open(dist.join(name))
            .and_then(|file| file.set_modified(hour_ago))
            .unwrap_or_else(|error| panic!("age {name}: {error}"));
    }

    let directory = format!("WEB_DIR={}", web.display());
    let mut arguments = vec![directory.as_str()];
    arguments.extend_from_slice(extra);
    arguments.push("web-build");
    // Checked before anything runs: a sync that named the checkout's dist would replace it.
    let dry = dry_run(&arguments);
    let checkout = meta::repo().path("web/dist");
    assert!(
        !dry.contains(&checkout.display().to_string()),
        "web-build of another WEB_DIR names this checkout's dist:\n{dry}"
    );
    let path = std::env::var("PATH").unwrap_or_else(|error| panic!("PATH: {error}"));
    let path = format!("{}:{path}", bin.display());
    let output = make(
        &arguments,
        &[("PATH", Path::new(&path)), ("PROBE_SPA", &spa)],
    );
    stdout_of(&arguments, &output);

    let mut problems = Vec::new();
    for (name, content) in [
        ("same.js", "same"),
        ("index.html", "new"),
        ("added.js", "added"),
    ] {
        let found = fs::read_to_string(dist.join(name)).unwrap_or_default();
        if found != content {
            problems.push(format!("{name} holds {found:?}, want {content:?}"));
        }
    }
    if dist.join("stale.js").exists() {
        problems.push("stale.js is still there".to_owned());
    }
    let modified = fs::metadata(dist.join("same.js")).and_then(|found| found.modified());
    if modified.is_ok_and(|modified| modified != hour_ago) {
        problems.push("same.js, unchanged, was written again".to_owned());
    }
    problems
}

/// web-build leaves the dist of its own `WEB_DIR` holding exactly the new SPA, and the unchanged
/// file's modification time alone, so cargo rebuilds the controller only for a changed SPA.
#[test]
fn web_build_syncs_only_what_changed_into_its_own_dist() {
    assert_eq!(sync_problems(None, &[]), Vec::<String>::new());
}

/// The controls: a sync with its operands reversed, without --delete, without --checksum, and no
/// sync at all are each found.
#[test]
fn the_sync_controls_fail() {
    let rsync = real_rsync();
    let without = |flag: &str| {
        format!(
            "#!/bin/sh\nfor a in \"$@\"; do shift; [ \"$a\" = {flag} ] || set -- \"$@\" \"$a\"; done\n\
             exec '{rsync}' \"$@\"\n"
        )
    };
    let reversed = format!("#!/bin/sh\nexec '{rsync}' \"$1\" \"$2\" \"$3\" \"$5\" \"$4\"\n");
    for (name, script, extra, wanted) in [
        (
            "reversed",
            Some(reversed),
            &[][..],
            "index.html holds \"old\"",
        ),
        (
            "no --delete",
            Some(without("--delete")),
            &[][..],
            "stale.js",
        ),
        (
            "no --checksum",
            Some(without("--checksum")),
            &[][..],
            "same.js",
        ),
        ("no sync", None, &["WEB_DIST_SYNC_DIR="][..], "same.js"),
    ] {
        let problems = sync_problems(script.as_deref(), extra);
        assert!(
            problems.iter().any(|problem| problem.starts_with(wanted)),
            "{name}: {problems:?}"
        );
    }
}

/// Control: a sync directory fixed on the checkout, as a `WEB_DIR` override would meet it, is refused
/// before anything runs.
#[test]
#[should_panic(expected = "names this checkout's dist")]
fn a_sync_into_the_checkout_is_refused() {
    let fixed = format!(
        "WEB_DIST_SYNC_DIR={}",
        meta::repo().path("web/dist").display()
    );
    sync_problems(None, &[&fixed]);
}

#[test]
fn build_runs_rust_dist_for_every_binary() {
    let problems = setting_problems(&database());
    assert!(problems.is_empty(), "{}", problems.join("\n"));
}

#[test]
fn make_build_writes_both_binaries_stamped() {
    let (log, scratch) = build(&[]);
    let problems = build_problems(&log, &scratch.path().join("dist"));
    assert!(problems.is_empty(), "{}", problems.join("\n"));
}

/// The controls: web.mk's fallback (`rust-dist`, the controller alone) and a binary dropped from
/// `RUST_DIST_BINS`, in the database and in a real run; an unstamped build; and a dist missing a
/// binary are each found.
#[test]
fn the_build_controls_fail() {
    let database = database();
    for (name, from, to) in [
        (
            "the fallback",
            "\nWEB_BUILD_NEXT := rust-dist-bins\n",
            "\nWEB_BUILD_NEXT := rust-dist\n",
        ),
        (
            "a dropped binary",
            "\nRUST_DIST_BINS := controller agent\n",
            "\nRUST_DIST_BINS := controller\n",
        ),
    ] {
        let broken = database.replacen(from, to, 1);
        assert_ne!(broken, database, "{name}: the database has no {from:?}");
        assert_eq!(setting_problems(&broken).len(), 1, "{name} in the database");
    }
    for (name, extra) in [
        ("the fallback", "WEB_BUILD_NEXT=rust-dist"),
        ("a dropped binary", "RUST_DIST_BINS=controller"),
    ] {
        let (log, scratch) = build(&[extra]);
        assert!(
            !build_problems(&log, &scratch.path().join("dist")).is_empty(),
            "{name} in a real build"
        );
    }
    let (log, scratch) = build(&[]);
    let dist = scratch.path().join("dist");
    let unstamped = log.replace(&format!("={VERSION}"), "=unset");
    assert_eq!(
        build_problems(&unstamped, &dist).len(),
        1,
        "an unstamped build"
    );
    fs::remove_file(dist.join("agent"))
        .unwrap_or_else(|error| panic!("remove dist/agent: {error}"));
    assert_eq!(
        build_problems(&log, &dist).len(),
        1,
        "a dist without the agent"
    );
}
