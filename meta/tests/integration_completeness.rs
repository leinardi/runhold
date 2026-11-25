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

//! Integration completeness: every Go `test/integration` test function, and every test of the Rust
//! black-box suite, has its row in `docs/rust-port.md`'s Integration completeness table, so a Go
//! test cannot be left behind without a written reason and a suite test cannot appear unmapped.
//!
//! - The Go names are the `func TestX(t *testing.T)` of `test/integration/*_test.go`; the suite's
//!   are the `name:` entries of `testenv/tests/integration/main.rs`'s `TESTS`.
//! - A row's first column names a Go test or is `(none: …)`; its second names a suite test or is
//!   `—`, with the reason in the third. Each name has exactly one row, and every name a row gives
//!   exists.
//!
//! The rule is a function over the three texts, so it has negative controls.

use std::collections::BTreeMap;
use std::fs;
use std::sync::LazyLock;

use regex::Regex;

const RECORD: &str = "docs/rust-port.md";
const GO_DIR: &str = "test/integration";
const SUITE_MAIN: &str = "testenv/tests/integration/main.rs";
const HEADING: &str = "## Integration completeness";

static GO_TEST: LazyLock<Regex> =
    LazyLock::new(|| repo_meta::pattern(r"(?m)^func (Test\w+)\(t \*testing\.T\)"));
static SUITE_TEST: LazyLock<Regex> =
    LazyLock::new(|| repo_meta::pattern(r#"(?m)^\s*name: "(Test\w+)","#));
static NAME_CELL: LazyLock<Regex> = LazyLock::new(|| repo_meta::pattern(r"^`(Test\w+)`"));

/// One row of the table: the Go test and the suite test it names, if any.
#[derive(Debug)]
struct Row {
    line: usize,
    go: Option<String>,
    suite: Option<String>,
}

/// The rows of the table under [`HEADING`], or a problem when the table is missing or a cell is
/// neither a name nor its marker.
fn rows(record: &str) -> Result<Vec<Row>, String> {
    let lines: Vec<&str> = record.lines().collect();
    let start = lines
        .iter()
        .position(|line| *line == HEADING)
        .ok_or_else(|| format!("{RECORD} has no {HEADING:?} section"))?;
    let mut rows = Vec::new();
    for (offset, line) in lines.iter().enumerate().skip(start + 1) {
        if line.starts_with("## ") {
            break;
        }
        if !line.starts_with("| ") || line.starts_with("| ---") || line.starts_with("| Go test") {
            continue;
        }
        let number = offset + 1;
        let cells: Vec<&str> = line.trim_matches('|').split(" | ").map(str::trim).collect();
        let [go_cell, suite_cell, ..] = cells.as_slice() else {
            return Err(format!(
                "{RECORD}:{number}: a row with fewer than two cells"
            ));
        };
        let go = cell_name(go_cell, "(none: ").map_err(|cell| {
            format!("{RECORD}:{number}: the Go cell is neither a name nor (none: …): {cell}")
        })?;
        let suite = cell_name(suite_cell, "—").map_err(|cell| {
            format!("{RECORD}:{number}: the suite cell is neither a name nor —: {cell}")
        })?;
        rows.push(Row {
            line: number,
            go,
            suite,
        });
    }
    if rows.is_empty() {
        return Err(format!("{RECORD}'s {HEADING:?} section has no rows"));
    }
    Ok(rows)
}

/// The test a cell names, `None` for its marker, or the cell back when it is neither.
fn cell_name<'cell>(cell: &'cell str, marker: &str) -> Result<Option<String>, &'cell str> {
    if let Some(captures) = NAME_CELL.captures(cell) {
        return Ok(Some(captures[1].to_owned()));
    }
    if cell.starts_with(marker) {
        return Ok(None);
    }
    Err(cell)
}

/// Every name `pattern`'s first group finds in `text`.
fn names(pattern: &Regex, text: &str) -> Vec<String> {
    pattern
        .captures_iter(text)
        .map(|captures| captures[1].to_owned())
        .collect()
}

/// The problems of one side: a name with no row or with two, and a row naming what does not exist.
fn side_problems(side: &str, known: &[String], mapped: &[(usize, &str)]) -> Vec<String> {
    let mut problems = Vec::new();
    let mut lines_by_name: BTreeMap<&str, Vec<usize>> = BTreeMap::new();
    for &(line, name) in mapped {
        lines_by_name.entry(name).or_default().push(line);
    }
    for name in known {
        match lines_by_name.get(name.as_str()).map(Vec::as_slice) {
            None | Some([]) => problems.push(format!("{side} test {name} has no row")),
            Some([_]) => {}
            Some(lines) => problems.push(format!("{side} test {name} has rows at lines {lines:?}")),
        }
    }
    for (name, lines) in &lines_by_name {
        if !known.iter().any(|known_name| known_name == name) {
            problems.push(format!(
                "{side} test {name} (line {lines:?}) does not exist"
            ));
        }
    }
    problems
}

/// Every problem of the table against the Go tests and the suite's tests.
fn problems(record: &str, go_tests: &[String], suite_tests: &[String]) -> Vec<String> {
    let rows = match rows(record) {
        Ok(rows) => rows,
        Err(problem) => return vec![problem],
    };
    let mut problems: Vec<String> = rows
        .iter()
        .filter(|row| row.go.is_none() && row.suite.is_none())
        .map(|row| format!("{RECORD}:{}: a row that names no test", row.line))
        .collect();
    let go_mapped: Vec<(usize, &str)> = rows
        .iter()
        .filter_map(|row| Some((row.line, row.go.as_deref()?)))
        .collect();
    let suite_mapped: Vec<(usize, &str)> = rows
        .iter()
        .filter_map(|row| Some((row.line, row.suite.as_deref()?)))
        .collect();
    problems.extend(side_problems("Go", go_tests, &go_mapped));
    problems.extend(side_problems("suite", suite_tests, &suite_mapped));
    problems
}

/// The Go integration tests, from every `*_test.go` of [`GO_DIR`].
fn go_tests() -> Vec<String> {
    let directory = meta::repo().path(GO_DIR);
    let mut files: Vec<_> = fs::read_dir(&directory)
        .unwrap_or_else(|error| panic!("read {}: {error}", directory.display()))
        .map(|entry| {
            entry
                .unwrap_or_else(|error| panic!("read {}: {error}", directory.display()))
                .path()
        })
        .filter(|path| {
            path.file_name()
                .and_then(|name| name.to_str())
                .is_some_and(|name| name.ends_with("_test.go"))
        })
        .collect();
    files.sort();
    files
        .iter()
        .flat_map(|path| {
            let text = fs::read_to_string(path)
                .unwrap_or_else(|error| panic!("read {}: {error}", path.display()));
            names(&GO_TEST, &text)
        })
        .collect()
}

fn suite_tests() -> Vec<String> {
    names(&SUITE_TEST, &meta::repo().read(SUITE_MAIN))
}

#[test]
fn every_integration_test_is_mapped() {
    let go = go_tests();
    let suite = suite_tests();
    // Guards against a pattern that matches nothing, which would make the check vacuous.
    assert!(
        go.len() >= 57,
        "only {} Go integration tests found",
        go.len()
    );
    assert!(suite.len() >= 64, "only {} suite tests found", suite.len());
    let problems = problems(&meta::repo().read(RECORD), &go, &suite);
    assert!(problems.is_empty(), "{}", problems.join("\n"));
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

/// The controls: a Go test with no row, a suite test with no row, a row naming a test that does
/// not exist, a name with two rows, a row naming nothing and a missing section are each found.
#[test]
fn the_controls_break_each_rule() {
    let record = meta::repo().read(RECORD);
    let go = go_tests();
    let suite = suite_tests();
    assert!(
        problems(&record, &go, &suite).is_empty(),
        "the baseline must pass"
    );

    let with = |list: &[String], extra: &str| {
        let mut list = list.to_vec();
        list.push(extra.to_owned());
        list
    };
    let row = "| `TestController_Healthz` (`enrollment_test.go`) |";
    let cases = [
        (
            "a Go test with no row",
            problems(&record, &with(&go, "TestNew_Unmapped"), &suite),
            "Go test TestNew_Unmapped has no row",
        ),
        (
            "a suite test with no row",
            problems(&record, &go, &with(&suite, "TestNew_Unmapped")),
            "suite test TestNew_Unmapped has no row",
        ),
        (
            "a row naming a Go test that does not exist",
            problems(
                &mutated(
                    &record,
                    row,
                    "| `TestController_Gone` (`enrollment_test.go`) |",
                ),
                &go,
                &suite,
            ),
            "Go test TestController_Gone (line",
        ),
        (
            "a Go test with two rows",
            problems(
                &mutated(
                    &record,
                    row,
                    "| `TestAgent_Enrollment` (`enrollment_test.go`) |",
                ),
                &go,
                &suite,
            ),
            "Go test TestAgent_Enrollment has rows at lines",
        ),
        (
            "a row naming nothing",
            problems(
                &mutated(
                    &record,
                    "| `TestResources_Removal` (`resource_removal_test.go`) | — |",
                    "| (none: a control) | — |",
                ),
                &go,
                &suite,
            ),
            "a row that names no test",
        ),
        (
            "a missing section",
            problems(&mutated(&record, HEADING, "## Renamed"), &go, &suite),
            "has no \"## Integration completeness\" section",
        ),
    ];
    for (what, found, expected) in cases {
        assert!(
            found.iter().any(|problem| problem.contains(expected)),
            "{what}: expected a problem containing {expected:?}, got {found:?}"
        );
    }
}
