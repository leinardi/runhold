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
//! What the hooks' scripts leave behind, run in a scratch repository with a probe for cargo:
//! `scripts/sqlx-prepare.sh --check` gives the sources the times `cargo sqlx prepare` changed back,
//! so the next clippy, test or doc run does not rebuild the controller, and
//! `scripts/cargo-doc.sh` rebuilds the documentation once rustdoc's search index has grown.

use std::fs;
use std::os::unix::fs::PermissionsExt as _;
use std::path::Path;
use std::time::{Duration, SystemTime};

use repo_meta::scratch::ScratchRepo;

const SOURCE: &str = "crates/x/src/lib.rs";
/// A source whose name a list that is not NUL-separated would split.
const SPACED: &str = "crates/x/src/two words.rs";

/// The probe cargo: answers `metadata` with `PROBE_TARGET` as the target directory; otherwise logs
/// its arguments and target directory, updates the sources' times as `cargo sqlx prepare` does, runs
/// `PROBE_ALSO`, and exits with `PROBE_STATUS`.
const CARGO_PROBE: &str = r#"#!/bin/sh
if [ "$1" = metadata ]; then
  echo "{\"packages\":[],\"target_directory\":\"${PROBE_TARGET-$PWD/target}\",\"version\":1}"
  exit
fi
echo "$* CARGO_TARGET_DIR=${CARGO_TARGET_DIR-unset} RUSTDOCFLAGS=${RUSTDOCFLAGS-unset}" >> probe.log
if [ "$1" = sqlx ]; then touch -- crates/x/src/*.rs; fi
eval "${PROBE_ALSO-}"
exit "${PROBE_STATUS-0}"
"#;

/// The probe touch: with `PROBE_RACE`, edits a source just before its time is given back.
const TOUCH_PROBE: &str = r#"#!/bin/sh
if [ "$1" = -r ] && [ -n "${PROBE_RACE-}" ]; then echo '// raced' >> "$4"; fi
PATH="${PATH#*:}"
exec touch "$@"
"#;

/// A time no file made by the test has.
fn old() -> SystemTime {
    SystemTime::UNIX_EPOCH + Duration::from_secs(1_700_000_000)
}

/// A scratch repository with `script`, the probes and two old sources.
fn scratch(script: &str) -> ScratchRepo {
    let scratch = ScratchRepo::new();
    let text = fs::read_to_string(meta::repo().path(script))
        .unwrap_or_else(|error| panic!("read {script}: {error}"));
    scratch.write(script, &text);
    scratch.write("crates/runhold-controller/migrations/1_x.sql", "");
    for source in [SOURCE, SPACED] {
        scratch.write(source, "//! A module.\n");
    }
    for (probe, body) in [
        ("cargo", CARGO_PROBE),
        ("touch", TOUCH_PROBE),
        ("sqlx", "#!/bin/sh\n"),
        ("cargo-sqlx", "#!/bin/sh\n"),
    ] {
        let name = format!("bin/{probe}");
        scratch.write(&name, body);
        fs::set_permissions(
            scratch.path().join(&name),
            fs::Permissions::from_mode(0o755),
        )
        .unwrap_or_else(|error| panic!("make {name} executable: {error}"));
    }
    // Tracked and untracked sources both count.
    scratch.git(&["add", SOURCE]);
    for source in [SOURCE, SPACED] {
        fs::File::options()
            .write(true)
            .open(scratch.path().join(source))
            .and_then(|file| file.set_modified(old()))
            .unwrap_or_else(|error| panic!("age {source}: {error}"));
    }
    scratch
}

/// Runs `script` with the probes first on PATH: whether it passed, and its output.
fn run(
    scratch: &ScratchRepo,
    script: &str,
    variables: &[&str],
    arguments: &[&str],
) -> (bool, String) {
    let path = std::env::var("PATH").unwrap_or_else(|error| panic!("PATH: {error}"));
    let path = format!("PATH={}:{path}", scratch.path().join("bin").display());
    let mut command = vec![
        "-u",
        "CARGO_TARGET_DIR",
        "-u",
        "RUSTDOCFLAGS",
        path.as_str(),
    ];
    command.extend(variables);
    command.extend(["bash", script]);
    command.extend(arguments);
    scratch.run(Path::new("env"), &command)
}

fn modified(scratch: &ScratchRepo, source: &str) -> SystemTime {
    fs::metadata(scratch.path().join(source))
        .and_then(|metadata| metadata.modified())
        .unwrap_or_else(|error| panic!("the time of {source}: {error}"))
}

const PREPARE: &str = "scripts/sqlx-prepare.sh";

#[test]
fn a_check_gives_the_sources_their_times_back() {
    let scratch = scratch(PREPARE);
    let (passed, output) = run(&scratch, PREPARE, &[], &["--check"]);
    assert!(passed, "{output}");
    for source in [SOURCE, SPACED] {
        assert_eq!(modified(&scratch, source), old(), "{source}");
    }
    let log = scratch.read("probe.log");
    assert!(log.contains("sqlx prepare --workspace --check"), "{log}");
    assert!(
        log.contains("CARGO_TARGET_DIR=target/sqlx-prepare "),
        "{log}"
    );
}

/// A stale cache still fails, and leaves the times as they were too.
#[test]
fn a_failing_check_fails() {
    let scratch = scratch(PREPARE);
    let (passed, output) = run(&scratch, PREPARE, &["PROBE_STATUS=1"], &["--check"]);
    assert!(!passed, "{output}");
    assert_eq!(modified(&scratch, SOURCE), old());
}

/// A source edited while the check runs keeps its new time, so it is compiled again.
#[test]
fn an_edit_during_a_check_keeps_its_time() {
    let scratch = scratch(PREPARE);
    let edit = format!("PROBE_ALSO=echo '// edited' >> {SOURCE}");
    let (passed, output) = run(&scratch, PREPARE, &[&edit], &["--check"]);
    assert!(passed, "{output}");
    assert_ne!(modified(&scratch, SOURCE), old());
    assert_eq!(modified(&scratch, SPACED), old());
}

/// So does one edited between the comparison and the time given back.
#[test]
fn an_edit_as_the_times_are_given_back_keeps_its_time() {
    let scratch = scratch(PREPARE);
    let (passed, output) = run(&scratch, PREPARE, &["PROBE_RACE=1"], &["--check"]);
    assert!(passed, "{output}");
    for source in [SOURCE, SPACED] {
        assert!(scratch.read(source).contains("raced"), "{source}");
        assert_ne!(modified(&scratch, source), old(), "{source}");
    }
}

/// A prepare may change the cache, so what it made compile again stays so, where the other
/// cargo runs look.
#[test]
fn a_prepare_leaves_the_sources_to_be_compiled() {
    let scratch = scratch(PREPARE);
    let (passed, output) = run(&scratch, PREPARE, &[], &[]);
    assert!(passed, "{output}");
    assert_ne!(modified(&scratch, SOURCE), old());
    let log = scratch.read("probe.log");
    assert!(log.contains("CARGO_TARGET_DIR=unset"), "{log}");
}

const DOC: &str = "scripts/cargo-doc.sh";

/// The cargo calls of a documentation run over a search index of `kibibytes`.
fn doc_calls(kibibytes: usize, variables: &[&str], target: &str) -> (bool, Vec<String>) {
    let scratch = scratch(DOC);
    scratch.write(
        &format!("{target}/doc/search.index/data.js"),
        &"x".repeat(kibibytes * 1024),
    );
    let (passed, _) = run(&scratch, DOC, variables, &[]);
    let log = fs::read_to_string(scratch.path().join("probe.log")).unwrap_or_default();
    (passed, log.lines().map(str::to_owned).collect())
}

#[test]
fn a_grown_search_index_is_rebuilt() {
    let (passed, calls) = doc_calls(21 * 1024, &[], "target");
    assert!(passed, "{calls:?}");
    assert_eq!(calls.len(), 2, "{calls:?}");
    assert!(calls[0].starts_with("clean --doc "), "{calls:?}");
    assert!(
        calls[1].starts_with("doc --workspace --all-features --no-deps --locked ")
            && calls[1].ends_with("RUSTDOCFLAGS=-Dwarnings"),
        "{calls:?}"
    );
    let (_, calls) = doc_calls(21 * 1024, &["PROBE_TARGET=elsewhere"], "elsewhere");
    assert_eq!(calls.len(), 2, "another target directory: {calls:?}");
    let (_, calls) = doc_calls(21 * 1024, &["PROBE_TARGET=elsewhere"], "target");
    assert_eq!(calls.len(), 1, "not cargo's target directory: {calls:?}");
}

#[test]
fn a_small_search_index_is_kept() {
    let (passed, calls) = doc_calls(5 * 1024, &[], "target");
    assert!(passed, "{calls:?}");
    assert_eq!(calls.len(), 1, "{calls:?}");
}

#[test]
fn a_failing_documentation_run_fails() {
    let (passed, calls) = doc_calls(1, &["PROBE_STATUS=1"], "target");
    assert!(!passed, "{calls:?}");
    let (passed, calls) = doc_calls(1, &["PROBE_TARGET="], "target");
    assert!(!passed, "no target directory: {calls:?}");
}
