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
 * Adapted from bitgauge/meta/tests/vacuous_flags.rs at 9be3b0d20765, originally GPL-3.0-or-later, Copyright (c) 2026 Roberto Leinardi.
 */

//! No gate may pass on nothing: the files that define gates (the Makefile, the make fragments,
//! the web scripts, the pre-commit configuration and every YAML file under `.github`) carry none
//! of the flags that turn a gate with nothing to check, or a failing one, into a pass, and every
//! clippy run denies warnings. The check is rust-common's `repo_meta::vacuous::VacuousFlags` with
//! the core and Rust sets, and the two JavaScript flags read from the same files.
//!
//! The Go `TestNoVacuousFlags` (`test/toolchain/vacuous_flags_test.go`) runs the same scan and
//! stays mandatory until the cutover (docs/rust-port.md, Go meta-tests); this one carries the same
//! closed allowlist, so the two cannot drift apart while both exist, and it takes over at M7.
//! Each flag is also run on a sample written as a gate would carry it.

use std::fs;

use repo_meta::report;
use repo_meta::vacuous::{AllowedFragment, Flag, VacuousFlags};

/// The reviewed exceptions, the Go `vacuousAllowed` list (`test/toolchain/vacuous_flags_test.go`),
/// each an exact fragment of one file. Each must still match at least one line, so an entry cannot
/// outlive the code it excuses and quietly cover a new line later.
const ALLOWED: &[AllowedFragment<'static>] = &[
    AllowedFragment {
        file: ".mk/docker-run.mk",
        fragment: "-@docker rm -f -v runhold-dev-agent runhold-dev-controller >/dev/null 2>&1",
        reason: "docker-run-clean removes what may not exist; absence is the goal, not an error",
    },
    AllowedFragment {
        file: ".mk/docker-run.mk",
        fragment: "-@docker network rm runhold-dev >/dev/null 2>&1",
        reason: "docker-run-clean removes what may not exist; absence is the goal, not an error",
    },
    AllowedFragment {
        file: ".github/workflows/ci.yaml",
        fragment: "save-if: false",
        reason: "a restore-only Rust cache: the rust job is the one writer of the shared key",
    },
    AllowedFragment {
        file: ".github/workflows/release.yaml",
        fragment: "continue-on-error: true",
        reason: "the scan of the reused images, the one step that runs it: those are already \
                 published and immutable, so a finding shows as a failed step for a human and \
                 cannot stop the release",
    },
    AllowedFragment {
        file: ".github/workflows/release.yaml",
        fragment: r#"| { grep -E "$RELEASE_TAG_REGEX" || true; } \"#,
        reason: "the late tag checks (pointers, publish, agreement): grep exits 1 when no tag \
                 matches, which is the no-release-yet answer",
    },
];

/// The flags that turn a web gate with nothing to check into a pass.
fn javascript_flags() -> Vec<Flag> {
    [
        ("--passWithNoTests", r"--pass-?[Ww]ith-?[Nn]o-?[Tt]ests\b"),
        (
            "--no-error-on-unmatched-pattern",
            r"--no-error-on-unmatched-pattern\b",
        ),
    ]
    .into_iter()
    .map(|(name, text)| Flag {
        name,
        pattern: repo_meta::pattern(text),
    })
    .collect()
}

/// The JavaScript flags on the lines of `files` (path and text), as `path:line: name`.
fn javascript_problems(files: &[(String, String)]) -> Vec<String> {
    let flags = javascript_flags();
    let mut problems = Vec::new();
    for (path, text) in files {
        for (index, line) in text.lines().enumerate() {
            for flag in &flags {
                if flag.pattern.is_match(line) {
                    problems.push(format!("{path}:{}: {}", index + 1, flag.name));
                }
            }
        }
    }
    problems
}

fn flags() -> VacuousFlags {
    VacuousFlags::core().with_rust()
}

/// The flags found in `sample`, read as a line of the Makefile, with no exception.
fn sample_problems(sample: &str) -> usize {
    flags()
        .problems(&[("Makefile".to_owned(), sample.to_owned())], &[])
        .len()
}

/// The flags `line` carries as a line of `file`, after the reviewed exceptions.
fn hits(file: &str, line: &str) -> usize {
    let mut used = vec![false; ALLOWED.len()];
    flags().hits(file, line, ALLOWED, &mut used).len()
}

/// The regular files directly in `directory` (relative to the root) whose names end with one of
/// `suffixes`, as paths relative to the root, sorted; a missing directory lists nothing.
fn glob(directory: &str, suffixes: &[&str]) -> Vec<String> {
    let entries = match fs::read_dir(meta::repo().path(directory)) {
        Ok(entries) => entries,
        Err(error) if error.kind() == std::io::ErrorKind::NotFound => return Vec::new(),
        Err(error) => panic!("list {directory}: {error}"),
    };
    let mut files = Vec::new();
    for entry in entries {
        let entry = entry.unwrap_or_else(|error| panic!("list {directory}: {error}"));
        let kind = entry
            .file_type()
            .unwrap_or_else(|error| panic!("inspect {directory}: {error}"));
        if !kind.is_file() {
            continue;
        }
        let name = entry.file_name().to_string_lossy().into_owned();
        for suffix in suffixes {
            if name.ends_with(suffix) {
                files.push(format!("{directory}/{name}"));
            }
        }
    }
    files.sort();
    files
}

/// Go: `TestNoVacuousFlags`. The Makefile, `web/package.json`, `.pre-commit-config.yaml`, every
/// `.mk` fragment directly under `.mk/` and every YAML file under `.github` carry no vacuous
/// flag; finding no make fragment or no workflow at all fails, since the scan would then check
/// nothing.
#[test]
fn no_vacuous_flags() {
    let repo = meta::repo();
    let fragments = glob(".mk", &[".mk"]);
    assert!(
        !fragments.is_empty(),
        "no make fragments found under .mk/; the scan would check nothing"
    );
    let github = repo.files_under(".github", &[".yaml", ".yml"]);
    assert!(
        !github.is_empty(),
        "no YAML found under .github; the scan would check nothing"
    );
    let mut files: Vec<String> = ["Makefile", "web/package.json", ".pre-commit-config.yaml"]
        .map(str::to_owned)
        .into();
    files.extend(fragments);
    files.extend(github);
    let contents = repo.read_all(&files);
    let problems = flags().problems(&contents, ALLOWED);
    assert!(problems.is_empty(), "{}", report(&problems));
    let hits = javascript_problems(&contents);
    assert!(hits.is_empty(), "{}", hits.join("\n"));
}

/// Go: `TestVacuousFlagsAreRecognized`. Negative control: each flag, written as a gate would
/// carry it, is found.
#[test]
fn vacuous_flags_are_recognized() {
    let missed: Vec<&str> = [
        "\tnpm --prefix web run lint || true",
        "\tgo vet ./... ||:",
        "\tgo vet ./... || exit 0",
        "\t-npm --prefix web run lint",
        "\t@-go vet ./...",
        ".IGNORE: web-lint",
        "\t$(MAKE) -i go-test",
        "\t$(MAKE) --ignore-errors go-test",
        "        continue-on-error: true",
        "    if: false",
        "    if: ${{ false }}",
        "    if: 'false'",
        "    if: \"${{ false }}\"",
        "\tcargo test --workspace --locked --no-run",
        "        run: cargo clippy --workspace -- --cap-lints warn",
        "\tcargo clippy --workspace -- -A warnings",
        "        entry: cargo test --workspace --locked -- --skip slow",
        "\tcargo test --workspace --exclude meta --locked",
        "        run: cargo clippy --workspace --all-targets --locked",
    ]
    .into_iter()
    .filter(|sample| sample_problems(sample) == 0)
    .collect();
    assert!(missed.is_empty(), "no vacuous flag found in {missed:?}");
    for (path, sample, name) in [
        (
            "web/package.json",
            r#""test": "vitest run --passWithNoTests""#,
            "--passWithNoTests",
        ),
        (
            "web/package.json",
            r#""test": "jest --pass-with-no-tests""#,
            "--passWithNoTests",
        ),
        (
            "Makefile",
            "\tnpm --prefix web exec -- vitest run --passWithNoTests",
            "--passWithNoTests",
        ),
        (
            "web/package.json",
            r#""lint": "eslint src --no-error-on-unmatched-pattern""#,
            "--no-error-on-unmatched-pattern",
        ),
    ] {
        assert_eq!(
            javascript_problems(&[(path.to_owned(), sample.to_owned())]),
            [format!("{path}:1: {name}")]
        );
    }
    assert_eq!(
        sample_problems("\t$(CARGO) clippy --workspace --all-targets --locked -- -D warnings"),
        0,
        "a clippy run that denies warnings is not a vacuous flag"
    );
}

/// The negative control of the exceptions: each excuses only its own fragment, in its own file.
#[test]
fn allowed_fragments_excuse_only_themselves() {
    for allowed in ALLOWED {
        // A make recipe line starts with a tab, which make's - prefix flag needs; a YAML line
        // with spaces.
        let indent = if allowed.file.starts_with(".mk/") {
            "\t"
        } else {
            "        "
        };
        let line = format!("{indent}{}", allowed.fragment);
        assert_eq!(
            hits(allowed.file, &line),
            0,
            "{} in {}",
            allowed.fragment,
            allowed.file
        );
        assert!(
            hits("Makefile", &line) > 0,
            "{} outside {}",
            allowed.fragment,
            allowed.file
        );
    }
    assert_eq!(
        hits(".mk/docker-run.mk", "\t-@docker rm -f runhold-other"),
        1,
        "another - recipe line in docker-run.mk"
    );
    assert_eq!(
        hits(
            ".github/workflows/ci.yaml",
            "        continue-on-error: true"
        ),
        1,
        "a continue-on-error in ci.yaml"
    );
}
