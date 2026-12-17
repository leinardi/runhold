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

//! The crate-graph rule (docs/features/technical-stack/rust.md, Lint boundary, branch A): each
//! product crate's "must not link" cell of the layout table is enforced by cargo-deny on that
//! crate's own graph.
//!
//! - Each product crate has `deny-shipped-<crate>.toml`, with `exclude-dev = true`, whose `deny`
//!   list is exactly its layout-table cell, read from `docs/features/technical-stack/rust.md`, plus
//!   the test crates.
//! - The `Makefile`'s `RUST_DENY_SHIPPED` names each exactly once, as the pair
//!   `crates/runhold-<crate>/Cargo.toml:deny-shipped-<crate>.toml`, and nothing else: make-common's
//!   `rust-deny-shipped` runs `cargo deny --locked --manifest-path <manifest> --config <config>
//!   check bans` for each pair, and the `cargo-deny-shipped` pre-commit hook runs that target.
//! - cargo-deny itself, run offline on a `ScratchRepo` workspace of path crates through the real
//!   agent file, fails a direct and a transitive ban and passes a dev-only one, so the scoping the
//!   files rely on is proved on every run, not only when the branch was chosen. It is a gated tool:
//!   missing, the control returns early with a note, and fails where `RUNHOLD_REQUIRE_TOOLS=1`.

use std::collections::BTreeSet;
use std::path::Path;
use std::process::Command;

use repo_meta::scratch::ScratchRepo;
use repo_meta::yaml;
use testenv_core::toolgate::{Gate, Locate, Note};
use toml::Table;

/// The product crates by their short name, the one the deny file and the hook carry.
const PRODUCT_CRATES: &[&str] = &["protocol", "docker", "agent", "controller"];

/// The crates no product graph may hold, beside each crate's own cell.
const TEST_CRATES: &[&str] = &["meta", "testenv", "contract", "repo-meta", "testenv-core"];

const RECORD: &str = "docs/features/technical-stack/rust.md";
const PRE_COMMIT_CONFIG: &str = ".pre-commit-config.yaml";
const MAKEFILE: &str = "Makefile";

/// The hook that checks every shipped graph, and what it runs.
const HOOK_ID: &str = "cargo-deny-shipped";
const HOOK_ENTRY: &str = "make rust-deny-shipped";

const GATE: Gate = Gate {
    require_env: "RUNHOLD_REQUIRE_TOOLS",
    tools: &["cargo-deny"],
    locate: Locate::Path,
    note: Note::Captured,
};

fn deny_file(short: &str) -> String {
    format!("deny-shipped-{short}.toml")
}

fn manifest(short: &str) -> String {
    format!("crates/runhold-{short}/Cargo.toml")
}

/// The words of `RUST_DENY_SHIPPED` as the Makefile builds it: an assignment (`:=`, `=` or `?=`)
/// sets the list and `+=` appends to it, a backslash-continued line joined; `None` when the
/// Makefile assigns it nowhere.
fn makefile_pairs(makefile: &str) -> Option<Vec<String>> {
    let mut pairs: Option<Vec<String>> = None;
    let mut lines = makefile.lines();
    while let Some(line) = lines.next() {
        let Some(rest) = line.strip_prefix("RUST_DENY_SHIPPED") else {
            continue;
        };
        let rest = rest.trim_start();
        let Some((append, value)) = [("+=", true), (":=", false), ("?=", false), ("=", false)]
            .iter()
            .find_map(|(operator, append)| {
                rest.strip_prefix(operator).map(|value| (*append, value))
            })
        else {
            continue;
        };
        let mut value = value.to_owned();
        while let Some(continued) = value.trim_end().strip_suffix('\\') {
            value = format!("{continued} {}", lines.next().unwrap_or_default());
        }
        let words = value.split_whitespace().map(str::to_owned);
        match (&mut pairs, append) {
            (Some(list), true) => list.extend(words),
            _ => pairs = Some(words.collect()),
        }
    }
    pairs
}

/// The "must not link" cell of each product crate in the record's layout table, by short name.
/// A row whose first cell names `crates/runhold-<short>` gives that crate's list, split on commas.
fn layout_cells(record: &str) -> Vec<(String, BTreeSet<String>)> {
    let mut cells = Vec::new();
    for line in record.lines() {
        let Some(row) = line.strip_prefix("| `crates/runhold-") else {
            continue;
        };
        let Some((short, _)) = row.split_once('`') else {
            continue;
        };
        let columns: Vec<&str> = line.split('|').map(str::trim).collect();
        // ["", crate, contents, must not link, ""]
        let Some(cell) = columns.get(3) else {
            continue;
        };
        let crates = cell
            .split(',')
            .map(str::trim)
            .filter(|name| !name.is_empty() && *name != "—")
            .map(str::to_owned)
            .collect();
        cells.push((short.to_owned(), crates));
    }
    cells
}

/// What one deny-shipped file gets wrong against its expected `deny` list.
fn deny_file_problems(
    origin: &str,
    text: Option<&str>,
    expected: &BTreeSet<String>,
) -> Vec<String> {
    let Some(text) = text else {
        return vec![format!("{origin} is missing")];
    };
    let config: Table = text
        .parse()
        .unwrap_or_else(|error| panic!("parse {origin}: {error}"));
    let mut problems = Vec::new();
    let graph = config.get("graph");
    if graph
        .and_then(|graph| graph.get("exclude-dev"))
        .and_then(toml::Value::as_bool)
        != Some(true)
    {
        problems.push(format!("{origin} does not set [graph] exclude-dev = true"));
    }
    if graph
        .and_then(|graph| graph.get("all-features"))
        .and_then(toml::Value::as_bool)
        != Some(true)
    {
        problems.push(format!("{origin} does not set [graph] all-features = true"));
    }
    let denied: BTreeSet<String> = config
        .get("bans")
        .and_then(|bans| bans.get("deny"))
        .and_then(toml::Value::as_array)
        .into_iter()
        .flatten()
        .filter_map(|entry| {
            entry
                .as_str()
                .or_else(|| entry.get("name").and_then(toml::Value::as_str))
                .map(str::to_owned)
        })
        .collect();
    for missing in expected.difference(&denied) {
        problems.push(format!("{origin} does not deny {missing}"));
    }
    for extra in denied.difference(expected) {
        problems.push(format!(
            "{origin} denies {extra}, which neither the layout table nor the test crates name"
        ));
    }
    problems
}

/// Every rule over the record's text, a reader of the deny files, the Makefile's
/// `RUST_DENY_SHIPPED` words and the pre-commit hooks (id and entry).
fn problems(
    record: &str,
    read: &dyn Fn(&str) -> Option<String>,
    pairs: Option<&[String]>,
    hooks: &[(String, String)],
) -> Vec<String> {
    let cells = layout_cells(record);
    let mut problems = Vec::new();
    let Some(pairs) = pairs else {
        return vec![format!("{MAKEFILE} does not set RUST_DENY_SHIPPED")];
    };
    for pair in pairs {
        let named = PRODUCT_CRATES
            .iter()
            .any(|short| *pair == format!("{}:{}", manifest(short), deny_file(short)));
        if !named {
            problems.push(format!(
                "{MAKEFILE}'s RUST_DENY_SHIPPED names {pair:?}, which is no product crate's \
                 <manifest>:<deny file> pair"
            ));
        }
    }
    match hooks.iter().find(|(hook, _)| hook == HOOK_ID) {
        None => problems.push(format!("{PRE_COMMIT_CONFIG} has no {HOOK_ID} hook")),
        Some((_, entry)) if entry != HOOK_ENTRY => problems.push(format!(
            "{PRE_COMMIT_CONFIG}'s {HOOK_ID} runs {entry:?}, not {HOOK_ENTRY:?}"
        )),
        Some(_) => {}
    }
    for short in PRODUCT_CRATES {
        let Some((_, cell)) = cells.iter().find(|(name, _)| name == short) else {
            problems.push(format!(
                "{RECORD} has no layout row for crates/runhold-{short}"
            ));
            continue;
        };
        if cell.is_empty() {
            problems.push(format!(
                "{RECORD}'s layout row for crates/runhold-{short} names nothing it must not link"
            ));
        }
        let mut expected = cell.clone();
        expected.extend(TEST_CRATES.iter().map(|name| (*name).to_owned()));
        let origin = deny_file(short);
        problems.extend(deny_file_problems(
            &origin,
            read(&origin).as_deref(),
            &expected,
        ));
        let wanted = format!("{}:{origin}", manifest(short));
        match pairs.iter().filter(|pair| **pair == wanted).count() {
            0 => problems.push(format!(
                "{MAKEFILE}'s RUST_DENY_SHIPPED does not name {wanted:?}"
            )),
            1 => {}
            times => problems.push(format!(
                "{MAKEFILE}'s RUST_DENY_SHIPPED names {wanted:?} {times} times"
            )),
        }
    }
    problems
}

fn repo_read(file: &str) -> Option<String> {
    meta::repo().try_read(file).ok()
}

fn repo_pairs() -> Option<Vec<String>> {
    makefile_pairs(&meta::repo().read(MAKEFILE))
}

fn repo_hooks() -> Vec<(String, String)> {
    let text = meta::repo().read(PRE_COMMIT_CONFIG);
    let document =
        yaml::parse(PRE_COMMIT_CONFIG, &text).unwrap_or_else(|problem| panic!("{problem}"));
    yaml::pre_commit_hooks(PRE_COMMIT_CONFIG, &document)
        .unwrap_or_else(|problem| panic!("{problem}"))
        .into_iter()
        .map(|(id, hook)| {
            let entry = hook
                .get("entry")
                .and_then(yaml::Value::as_str)
                .unwrap_or_default()
                .to_owned();
            (id, entry)
        })
        .collect()
}

#[test]
fn every_product_crate_has_its_deny_file_and_pair() {
    let problems = problems(
        &meta::repo().read(RECORD),
        &repo_read,
        repo_pairs().as_deref(),
        &repo_hooks(),
    );
    assert!(problems.is_empty(), "{}", problems.join("\n"));
}

/// The Makefile's list is read as make builds it: continued lines joined, `+=` appended, any
/// other assignment replacing what came before.
#[test]
fn the_pairs_are_read_from_the_makefile() {
    assert_eq!(
        makefile_pairs("X := 1\nRUST_DENY_SHIPPED := \\\n  a:b \\\n  c:d\nY := 2\n"),
        Some(vec!["a:b".to_owned(), "c:d".to_owned()])
    );
    assert_eq!(
        makefile_pairs("RUST_DENY_SHIPPED ?= a:b\n"),
        Some(vec!["a:b".to_owned()])
    );
    assert_eq!(
        makefile_pairs("RUST_DENY_SHIPPED := a:b\nRUST_DENY_SHIPPED += c:d\n"),
        Some(vec!["a:b".to_owned(), "c:d".to_owned()])
    );
    assert_eq!(
        makefile_pairs("RUST_DENY_SHIPPED := a:b\nRUST_DENY_SHIPPED := c:d\n"),
        Some(vec!["c:d".to_owned()])
    );
    assert_eq!(makefile_pairs("RUST_DENY_SHIPPED_X := a:b\n"), None);
    assert_eq!(
        repo_pairs().map(|pairs| pairs.len()),
        Some(PRODUCT_CRATES.len())
    );
}

/// The controls: a crate removed from a deny list, a ban the table does not name, a missing file,
/// `exclude-dev` dropped, and an emptied or missing layout row are each reported.
#[test]
fn each_broken_rule_is_reported() {
    let record = meta::repo().read(RECORD);
    let hooks = repo_hooks();
    let pairs = repo_pairs().unwrap_or_else(|| panic!("{MAKEFILE} does not set RUST_DENY_SHIPPED"));
    let pairs = Some(pairs.as_slice());
    let agent =
        repo_read("deny-shipped-agent.toml").unwrap_or_else(|| panic!("read the agent file"));
    let with_agent = |text: String| {
        move |file: &str| {
            if file == "deny-shipped-agent.toml" {
                Some(text.clone())
            } else {
                repo_read(file)
            }
        }
    };
    let mutated = |text: &str, from: &str, to: &str| {
        assert!(
            text.contains(from),
            "the control's input does not contain {from:?}"
        );
        text.replacen(from, to, 1)
    };

    let dropped = mutated(
        &agent,
        "    { name = \"lettre\", reason = \"the agent sends no mail\" },\n",
        "",
    );
    assert_eq!(
        problems(&record, &with_agent(dropped), pairs, &hooks),
        ["deny-shipped-agent.toml does not deny lettre"]
    );
    let extra = mutated(
        &agent,
        "deny = [\n",
        "deny = [\n    { name = \"serde\" },\n",
    );
    assert_eq!(
        problems(&record, &with_agent(extra), pairs, &hooks),
        [
            "deny-shipped-agent.toml denies serde, which neither the layout table nor the test crates name"
        ]
    );
    let dev = mutated(&agent, "exclude-dev = true", "exclude-dev = false");
    assert_eq!(
        problems(&record, &with_agent(dev), pairs, &hooks),
        ["deny-shipped-agent.toml does not set [graph] exclude-dev = true"]
    );
    let missing = |file: &str| {
        if file == "deny-shipped-controller.toml" {
            None
        } else {
            repo_read(file)
        }
    };
    assert_eq!(
        problems(&record, &missing, pairs, &hooks),
        ["deny-shipped-controller.toml is missing"]
    );

    // The table's cell emptied: the crate no longer names what it must not link, and every ban
    // its file still carries is one the table does not name.
    let emptied = mutated(&record, "| tokio, bollard, sqlx |", "| |");
    let reported = problems(&emptied, &repo_read, pairs, &hooks);
    assert!(
        reported
            .iter()
            .any(|problem| problem.contains("names nothing it must not link")),
        "{reported:?}"
    );
    let no_row = mutated(
        &record,
        "| `crates/runhold-docker` |",
        "| `crates/runhold-dockr` |",
    );
    assert_eq!(
        problems(&no_row, &repo_read, pairs, &hooks),
        ["docs/features/technical-stack/rust.md has no layout row for crates/runhold-docker"]
    );
}

/// The controls of the hook and the Makefile's list: a missing or altered hook, and a pair
/// missing, repeated, mismatched or not set at all, are each reported.
#[test]
fn each_broken_pair_or_hook_is_reported() {
    let record = meta::repo().read(RECORD);
    let hooks = repo_hooks();
    let pairs = repo_pairs().unwrap_or_else(|| panic!("{MAKEFILE} does not set RUST_DENY_SHIPPED"));
    let without: Vec<(String, String)> = hooks
        .iter()
        .filter(|(id, _)| id != HOOK_ID)
        .cloned()
        .collect();
    assert_eq!(
        problems(&record, &repo_read, Some(&pairs), &without),
        [".pre-commit-config.yaml has no cargo-deny-shipped hook"]
    );
    let altered: Vec<(String, String)> = hooks
        .iter()
        .map(|(id, entry)| {
            if id == HOOK_ID {
                (id.clone(), "make rust-deny".to_owned())
            } else {
                (id.clone(), entry.clone())
            }
        })
        .collect();
    assert_eq!(
        problems(&record, &repo_read, Some(&pairs), &altered),
        [
            ".pre-commit-config.yaml's cargo-deny-shipped runs \"make rust-deny\", not \"make rust-deny-shipped\""
        ]
    );

    let docker = "crates/runhold-docker/Cargo.toml:deny-shipped-docker.toml";
    let edited = |edit: &dyn Fn(&mut Vec<String>)| {
        let mut edited = pairs.clone();
        edit(&mut edited);
        edited
    };
    let dropped = edited(&|pairs| pairs.retain(|pair| pair != docker));
    assert_eq!(
        problems(&record, &repo_read, Some(&dropped), &hooks),
        [format!(
            "Makefile's RUST_DENY_SHIPPED does not name {docker:?}"
        )]
    );
    let twice = edited(&|pairs| pairs.push(docker.to_owned()));
    assert_eq!(
        problems(&record, &repo_read, Some(&twice), &hooks),
        [format!(
            "Makefile's RUST_DENY_SHIPPED names {docker:?} 2 times"
        )]
    );
    let swapped = edited(&|pairs| {
        for pair in pairs.iter_mut() {
            if pair == docker {
                "crates/runhold-docker/Cargo.toml:deny-shipped-agent.toml".clone_into(pair);
            }
        }
    });
    assert_eq!(
        problems(&record, &repo_read, Some(&swapped), &hooks),
        [
            "Makefile's RUST_DENY_SHIPPED names \"crates/runhold-docker/Cargo.toml:deny-shipped-agent.toml\", which is no product crate's <manifest>:<deny file> pair".to_owned(),
            format!("Makefile's RUST_DENY_SHIPPED does not name {docker:?}"),
        ]
    );
    assert_eq!(
        problems(&record, &repo_read, None, &hooks),
        ["Makefile does not set RUST_DENY_SHIPPED"]
    );
}

/// The layout table is read as the record writes it.
#[test]
fn the_layout_cells_are_read_from_the_record() {
    let cells = layout_cells(&meta::repo().read(RECORD));
    let names: Vec<&str> = cells.iter().map(|(name, _)| name.as_str()).collect();
    assert_eq!(names, PRODUCT_CRATES);
    let agent = cells
        .iter()
        .find(|(name, _)| name == "agent")
        .map(|(_, cell)| cell.iter().map(String::as_str).collect::<Vec<_>>());
    assert_eq!(
        agent,
        Some(vec!["axum", "lettre", "libsqlite3-sys", "reqwest", "sqlx"])
    );
}

fn package(name: &str, dependencies: &str) -> String {
    format!(
        "[package]\nname = \"{name}\"\nversion = \"0.1.0\"\nedition = \"2024\"\npublish = false\n\
         license = \"MIT\"\n{dependencies}"
    )
}

/// Runs cargo-deny offline with the real agent deny file on a scratch virtual workspace: the
/// agent depending on the protocol crate, and a local path crate named `sqlx` placed by
/// `agent_extra` and `protocol_extra`. Whether the agent's check passed, and its output.
fn deny_agent(cargo_deny: &Path, agent_extra: &str, protocol_extra: &str) -> (bool, String) {
    let scratch = ScratchRepo::new();
    let write = |name: &str, text: &str| scratch.write(name, text);
    write(
        "Cargo.toml",
        "[workspace]\nmembers = [\"crates/runhold-agent\", \"crates/runhold-protocol\"]\n\
         exclude = [\"crates/sqlx\"]\nresolver = \"3\"\n",
    );
    write(
        "crates/runhold-agent/Cargo.toml",
        &package(
            "runhold-agent",
            &format!(
                "[dependencies]\nrunhold-protocol = {{ path = \"../runhold-protocol\" }}\n{agent_extra}"
            ),
        ),
    );
    write(
        "crates/runhold-protocol/Cargo.toml",
        &package("runhold-protocol", protocol_extra),
    );
    write("crates/sqlx/Cargo.toml", &package("sqlx", ""));
    for crate_dir in ["runhold-agent", "runhold-protocol", "sqlx"] {
        write(&format!("crates/{crate_dir}/src/lib.rs"), "");
    }
    write(
        "deny-shipped-agent.toml",
        &repo_read("deny-shipped-agent.toml").unwrap_or_else(|| panic!("read the agent file")),
    );
    let output = Command::new(cargo_deny)
        .current_dir(scratch.path())
        .args([
            "deny",
            "--manifest-path",
            "crates/runhold-agent/Cargo.toml",
            "--config",
            "deny-shipped-agent.toml",
            "check",
            "bans",
        ])
        .env("CARGO_NET_OFFLINE", "true")
        .env_remove("CARGO_TARGET_DIR")
        .output()
        .unwrap_or_else(|error| panic!("run cargo-deny: {error}"));
    let text = format!(
        "{}{}",
        String::from_utf8_lossy(&output.stdout),
        String::from_utf8_lossy(&output.stderr)
    );
    (output.status.success(), text)
}

/// The scoping the deny files rely on, proved by cargo-deny itself: a direct and a transitive
/// ban fail the agent's check, a dev-only dependency and a clean graph pass.
#[test]
fn cargo_deny_scopes_each_file_to_its_crate() {
    let Some(cargo_deny) = GATE.lookup("cargo-deny") else {
        return;
    };
    let sqlx = "sqlx = { path = \"../sqlx\" }\n";
    let (passed, output) = deny_agent(&cargo_deny, "", "");
    assert!(passed, "a clean graph failed:\n{output}");
    let (passed, output) = deny_agent(&cargo_deny, sqlx, "");
    assert!(
        !passed && output.contains("banned"),
        "a direct ban passed:\n{output}"
    );
    let (passed, output) = deny_agent(&cargo_deny, "", &format!("[dependencies]\n{sqlx}"));
    assert!(
        !passed && output.contains("banned"),
        "a transitive ban passed:\n{output}"
    );
    let (passed, output) = deny_agent(&cargo_deny, &format!("\n[dev-dependencies]\n{sqlx}"), "");
    assert!(passed, "a dev-only dependency failed:\n{output}");
}

/// The gate's control: with `RUNHOLD_REQUIRE_TOOLS=1`, a cargo-deny missing from `PATH` is a
/// failure, not a skip; without it, a skip.
#[test]
fn a_missing_cargo_deny_fails_where_tools_are_required() {
    let empty =
        tempfile::tempdir().unwrap_or_else(|error| panic!("create a scratch directory: {error}"));
    let path = Some(empty.path().as_os_str().to_owned());
    let required = GATE.lookup_in("cargo-deny", empty.path(), path.clone(), true);
    assert!(
        required
            .as_ref()
            .is_err_and(|error| error.to_string().contains("RUNHOLD_REQUIRE_TOOLS=1")),
        "{required:?}"
    );
    assert_eq!(
        GATE.lookup_in("cargo-deny", empty.path(), path, false).ok(),
        Some(None)
    );
}
