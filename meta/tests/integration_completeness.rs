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

//! Integration completeness: `docs/internal/history/rust-port.md`'s Integration completeness table
//! maps every Go `test/integration` test to the suite test that ports it, or to its reason for
//! staying out, and every test of the Rust black-box suite to a Go test or to its reason for being
//! Rust-only.
//!
//! The Go sources went at the cutover, so the table is the only list of the Go names left: the Go
//! side is frozen there, at exactly [`GO_ROWS`] rows, each name once, so a row cannot quietly
//! disappear. The Rust side is live: the suite's tests are the `TESTS` entries of
//! `testenv/tests/integration/main.rs`, each with the module and function it runs.
//!
//! - A row's first cell names a Go test, as its name and its Go file in code spans, or is
//!   `(Rust-only: …)`; its second names a suite test, as its name, then its file and function in
//!   code spans, or is `—`, with the reason in the third.
//! - Every suite test has exactly one row, and every suite test a row names exists, with the file
//!   and function `TESTS` runs it by.
//! - A row staying out names in its reason a Rust test (``path.rs` `function``) that exists,
//!   and a Rust-only row names a suite test.
//!
//! The rule is a function over the two texts, so it has negative controls.

use std::collections::BTreeMap;
use std::sync::LazyLock;

use regex::Regex;

const RECORD: &str = "docs/internal/history/rust-port.md";
const SUITE_DIR: &str = "testenv/tests/integration";
const SUITE_MAIN: &str = "testenv/tests/integration/main.rs";
const HEADING: &str = "## Integration completeness";
/// The Go integration tests the cutover left: `test/integration`'s fifty-seven at its last commit.
const GO_ROWS: usize = 57;

static GO_CELL: LazyLock<Regex> =
    LazyLock::new(|| repo_meta::pattern(r"^`(Test\w+)` \(`\w+_test\.go`\)$"));
static SUITE_CELL: LazyLock<Regex> =
    LazyLock::new(|| repo_meta::pattern(r"^`(Test\w+)` \(`(\w+)\.rs` `(\w+)`\)$"));
static SUITE_ENTRY: LazyLock<Regex> = LazyLock::new(|| {
    repo_meta::pattern(
        r#"(?m)^\s*name: "(Test\w+)",\s*run: \|test\|\s*\{?\s*Box::pin\((\w+)::(\w+)\(\s*test,?\s*\)\)"#,
    )
});
/// Every `TESTS` entry's name, read or not by [`SUITE_ENTRY`].
static SUITE_NAME: LazyLock<Regex> =
    LazyLock::new(|| repo_meta::pattern(r#"(?m)^\s*name: "(Test\w+)","#));
/// A Rust test a reason names: its file and its function.
static RUST_TEST: LazyLock<Regex> =
    LazyLock::new(|| repo_meta::pattern(r"`([\w/.-]+\.rs)` `(\w+)`"));

/// Where a row comes from: a Go test, or the suite alone.
#[derive(Debug)]
enum Origin {
    Go(String),
    RustOnly,
}

/// A suite test as a row names it, or none.
#[derive(Debug, PartialEq, Eq)]
struct SuiteTest {
    name: String,
    module: String,
    function: String,
}

/// One row of the table.
#[derive(Debug)]
struct Row {
    line: usize,
    origin: Origin,
    suite: Option<SuiteTest>,
    reason: String,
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
        let [origin_cell, suite_cell, reason] = cells.as_slice() else {
            return Err(format!(
                "{RECORD}:{number}: a row without exactly three cells"
            ));
        };
        let origin = if let Some(captures) = GO_CELL.captures(origin_cell) {
            Origin::Go(captures[1].to_owned())
        } else if origin_cell.starts_with("(Rust-only: ")
            && origin_cell.len() > "(Rust-only: )".len()
        {
            Origin::RustOnly
        } else {
            return Err(format!(
                "{RECORD}:{number}: the first cell is neither a Go test nor (Rust-only: …): {origin_cell}"
            ));
        };
        let suite = if let Some(captures) = SUITE_CELL.captures(suite_cell) {
            Some(SuiteTest {
                name: captures[1].to_owned(),
                module: captures[2].to_owned(),
                function: captures[3].to_owned(),
            })
        } else if *suite_cell == "—" {
            None
        } else {
            return Err(format!(
                "{RECORD}:{number}: the suite cell is neither a suite test nor —: {suite_cell}"
            ));
        };
        rows.push(Row {
            line: number,
            origin,
            suite,
            reason: (*reason).to_owned(),
        });
    }
    Ok(rows)
}

/// The suite's tests, by name, each with the module and function `TESTS` runs.
fn suite_tests(main: &str) -> BTreeMap<String, SuiteTest> {
    SUITE_ENTRY
        .captures_iter(main)
        .map(|captures| {
            (
                captures[1].to_owned(),
                SuiteTest {
                    name: captures[1].to_owned(),
                    module: captures[2].to_owned(),
                    function: captures[3].to_owned(),
                },
            )
        })
        .collect()
}

/// Whether the Rust test `function` of `file` (relative to the root) exists.
fn rust_test_exists(file: &str, function: &str) -> bool {
    meta::repo()
        .try_read(file)
        .is_ok_and(|text| text.contains(&format!("fn {function}(")))
}

/// The Go side: exactly [`GO_ROWS`] Go rows, each name once.
fn go_problems(rows: &[Row]) -> Vec<String> {
    let mut lines_by_name: BTreeMap<&str, Vec<usize>> = BTreeMap::new();
    for row in rows {
        if let Origin::Go(name) = &row.origin {
            lines_by_name.entry(name).or_default().push(row.line);
        }
    }
    let count: usize = lines_by_name.values().map(Vec::len).sum();
    let mut problems = Vec::new();
    if count != GO_ROWS {
        problems.push(format!(
            "{RECORD} has {count} Go rows; the Go side is frozen at {GO_ROWS}"
        ));
    }
    for (name, lines) in lines_by_name {
        if lines.len() > 1 {
            problems.push(format!("Go test {name} has rows at lines {lines:?}"));
        }
    }
    problems
}

/// The suite side: every suite test a row names exists, with `TESTS`' module and function, and
/// every suite test has exactly one row; a row staying out names an existing Rust test; a
/// Rust-only row names a suite test.
fn suite_problems(rows: &[Row], suite: &BTreeMap<String, SuiteTest>) -> Vec<String> {
    let mut problems = Vec::new();
    let mut lines_by_name: BTreeMap<&str, Vec<usize>> = BTreeMap::new();
    for row in rows {
        let line = row.line;
        match (&row.suite, &row.origin) {
            (Some(named), _) => {
                lines_by_name.entry(&named.name).or_default().push(line);
                match suite.get(&named.name) {
                    None => problems.push(format!(
                        "{RECORD}:{line}: suite test {} does not exist in {SUITE_MAIN}",
                        named.name
                    )),
                    Some(run) if run != named => problems.push(format!(
                        "{RECORD}:{line}: suite test {} runs {}::{}, the row says {}::{}",
                        named.name, run.module, run.function, named.module, named.function
                    )),
                    Some(_) => {}
                }
            }
            (None, Origin::RustOnly) => problems.push(format!(
                "{RECORD}:{line}: a Rust-only row that names no suite test"
            )),
            (None, Origin::Go(name)) => {
                let named: Vec<(String, String)> = RUST_TEST
                    .captures_iter(&row.reason)
                    .map(|captures| (captures[1].to_owned(), captures[2].to_owned()))
                    .collect();
                if !named
                    .iter()
                    .any(|(file, function)| rust_test_exists(file, function))
                {
                    problems.push(format!(
                        "{RECORD}:{line}: {name} stays out of the suite, but its reason names no \
                         Rust test that exists: {named:?}"
                    ));
                }
            }
        }
    }
    for name in suite.keys() {
        match lines_by_name.get(name.as_str()).map(Vec::len) {
            None => problems.push(format!("suite test {name} has no row")),
            Some(1) => {}
            Some(_) => problems.push(format!(
                "suite test {name} has rows at lines {:?}",
                lines_by_name[name.as_str()]
            )),
        }
    }
    problems
}

/// Every problem of the table against the suite's `TESTS`.
fn problems(record: &str, main: &str) -> Vec<String> {
    let rows = match rows(record) {
        Ok(rows) => rows,
        Err(problem) => return vec![problem],
    };
    let mut problems = go_problems(&rows);
    let suite = suite_tests(main);
    let unread: Vec<String> = SUITE_NAME
        .captures_iter(main)
        .map(|captures| captures[1].to_owned())
        .filter(|name| !suite.contains_key(name))
        .collect();
    if !unread.is_empty() {
        problems.push(format!(
            "{SUITE_MAIN} has entries this check cannot read the function of: {unread:?}"
        ));
    }
    problems.extend(suite_problems(&rows, &suite));
    problems
}

fn record() -> String {
    meta::repo().read(RECORD)
}

fn main_text() -> String {
    meta::repo().read(SUITE_MAIN)
}

#[test]
fn every_integration_test_is_mapped() {
    let main = main_text();
    let suite = suite_tests(&main);
    // Guards against a pattern that matches nothing, which would make the check vacuous.
    assert!(suite.len() >= 64, "only {} suite tests found", suite.len());
    for test in suite.values() {
        assert!(
            rust_test_exists(&format!("{SUITE_DIR}/{}.rs", test.module), &test.function),
            "{SUITE_MAIN} runs {}::{}, which {SUITE_DIR} does not define",
            test.module,
            test.function
        );
    }
    let problems = problems(&record(), &main);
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

/// Fails unless `found` has a problem containing `expected`.
fn expect_problem(what: &str, found: &[String], expected: &str) {
    assert!(
        found.iter().any(|problem| problem.contains(expected)),
        "{what}: expected a problem containing {expected:?}, got {found:?}"
    );
}

const HEALTHZ_GO: &str = "| `TestController_Healthz` (`enrollment_test.go`) |";
const HEALTHZ_ROW: &str = "| `TestController_Healthz` (`enrollment_test.go`) | `TestController_Healthz` (`enrollment.rs` `controller_healthz`) | in |\n";
const RUST_ONLY_ROW: &str = "| (Rust-only: the fake agent's control) | `TestHarness_FakeAgentHello` (`harness.rs` `fake_agent_hello`) | in |";

/// The controls of the Go side and of the table's form: a dropped Go row, a duplicate Go name, a
/// first cell of neither form and a missing section are each found.
#[test]
fn the_go_side_controls_fail() {
    let record = record();
    let main = main_text();
    assert!(
        problems(&record, &main).is_empty(),
        "the baseline must pass"
    );
    expect_problem(
        "a dropped Go row",
        &problems(&mutated(&record, HEALTHZ_ROW, ""), &main),
        "56 Go rows; the Go side is frozen at 57",
    );
    expect_problem(
        "a duplicate Go name",
        &problems(
            &mutated(
                &record,
                HEALTHZ_GO,
                "| `TestAgent_Enrollment` (`enrollment_test.go`) |",
            ),
            &main,
        ),
        "Go test TestAgent_Enrollment has rows at lines",
    );
    expect_problem(
        "a first cell of neither form",
        &problems(
            &mutated(
                &record,
                RUST_ONLY_ROW,
                &RUST_ONLY_ROW.replace("(Rust-only: ", "(none: "),
            ),
            &main,
        ),
        "the first cell is neither a Go test nor (Rust-only: …)",
    );
    expect_problem(
        "a missing section",
        &problems(&mutated(&record, HEADING, "## Renamed"), &main),
        "has no \"## Integration completeness\" section",
    );
}

/// The controls of the suite side: a row naming a suite test that does not exist or by another
/// function, an unmapped suite test, an entry this check cannot read, a row staying out with no
/// Rust test behind its reason, and a Rust-only row with no suite test are each found.
#[test]
fn the_suite_side_controls_fail() {
    let record = record();
    let main = main_text();
    assert!(
        problems(&record, &main).is_empty(),
        "the baseline must pass"
    );
    expect_problem(
        "a row naming a missing suite test",
        &problems(
            &mutated(
                &record,
                "| `TestController_Healthz` (`enrollment.rs`",
                "| `TestController_Gone` (`enrollment.rs`",
            ),
            &main,
        ),
        "suite test TestController_Gone does not exist",
    );
    expect_problem(
        "a row naming another function",
        &problems(
            &mutated(&record, "`controller_healthz`)", "`controller_health`)"),
            &main,
        ),
        "suite test TestController_Healthz runs enrollment::controller_healthz",
    );
    let smoke = "    Test {\n        name: \"TestCluster_SwarmSmoke\",";
    expect_problem(
        "an unmapped suite test",
        &problems(
            &record,
            &mutated(
                &main,
                smoke,
                &format!(
                    "    Test {{\n        name: \"TestNew_Unmapped\",\n        run: |test| Box::pin(harness::new_unmapped(test)),\n    }},\n{smoke}"
                ),
            ),
        ),
        "suite test TestNew_Unmapped has no row",
    );
    expect_problem(
        "an entry this check cannot read",
        &problems(
            &record,
            &mutated(
                &main,
                "run: |test| Box::pin(cluster_smoke::swarm_smoke(test)),",
                "run: |test| Box::pin(async move { cluster_smoke::swarm_smoke(test).await }),",
            ),
        ),
        "has entries this check cannot read the function of",
    );
    expect_problem(
        "a reason naming no Rust test that exists",
        &problems(
            &mutated(
                &record,
                "`crates/runhold-docker/src/ops_tests.rs` `resources_removal`",
                "`crates/runhold-docker/src/ops_tests.rs` `gone`",
            ),
            &main,
        ),
        "stays out of the suite, but its reason names no Rust test",
    );
    expect_problem(
        "a Rust-only row with no suite test",
        &problems(
            &mutated(
                &record,
                RUST_ONLY_ROW,
                "| (Rust-only: the fake agent's control) | — | in |",
            ),
            &main,
        ),
        "a Rust-only row that names no suite test",
    );
}
