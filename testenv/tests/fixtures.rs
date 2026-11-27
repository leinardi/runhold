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

//! The Go reference fixtures under `testenv/fixtures/` hold together: every file parses, the
//! README's table and the tree agree, `wire/` matches its index, the cron expectations follow
//! difference 4, and the service specs are the frozen copies of their Go testdata.

use std::collections::BTreeSet;
use std::fs;
use std::path::{Path, PathBuf};

use serde_json::Value;

const WIRE_DIRECTORIES: [(&str, &str); 3] = [
    ("messageTypes", "wire/message"),
    ("actionTypes", "wire/action.request"),
    ("actionStatuses", "wire/action.result"),
];

/// The inputs difference 4 refuses, by prefix.
const REFUSED_PREFIXES: [&str; 3] = ["@every", "CRON_TZ=", "TZ="];

fn fixtures() -> PathBuf {
    Path::new(env!("CARGO_MANIFEST_DIR")).join("fixtures")
}

/// Every regular file under `directory`, as a `/`-separated path relative to it, sorted.
fn files_under(directory: &Path) -> BTreeSet<String> {
    let mut files = BTreeSet::new();
    let mut pending = vec![directory.to_path_buf()];
    while let Some(current) = pending.pop() {
        let entries = fs::read_dir(&current)
            .unwrap_or_else(|error| panic!("list {}: {error}", current.display()));
        for entry in entries {
            let path = entry
                .unwrap_or_else(|error| panic!("list {}: {error}", current.display()))
                .path();
            if path.is_dir() {
                pending.push(path);
            } else {
                let relative = path
                    .strip_prefix(directory)
                    .unwrap_or_else(|error| panic!("{}: {error}", path.display()));
                let parts: Vec<String> = relative
                    .components()
                    .map(|part| part.as_os_str().to_string_lossy().into_owned())
                    .collect();
                files.insert(parts.join("/"));
            }
        }
    }
    files
}

fn json(relative: &str) -> Value {
    let path = fixtures().join(relative);
    let text = fs::read_to_string(&path)
        .unwrap_or_else(|error| panic!("read {}: {error}", path.display()));
    serde_json::from_str(&text).unwrap_or_else(|error| panic!("parse {relative}: {error}"))
}

/// The first cell of each row of the README's table, without its backticks.
fn readme_rows() -> Vec<String> {
    let path = fixtures().join("README.md");
    let text = fs::read_to_string(&path)
        .unwrap_or_else(|error| panic!("read {}: {error}", path.display()));
    text.lines()
        .filter_map(|line| line.strip_prefix("| `"))
        .filter_map(|rest| rest.split_once('`'))
        .map(|(file, _)| file.to_owned())
        .collect()
}

fn is_json(file: &str) -> bool {
    Path::new(file)
        .extension()
        .is_some_and(|extension| extension == "json")
}

/// Whether a README row names `file`: exactly, or as a `wire/` directory row
/// (`wire/message/<type>.json`) holding it.
fn row_covers(row: &str, file: &str) -> bool {
    match row.split_once('<') {
        Some((directory, _)) => file
            .strip_prefix(directory)
            .is_some_and(|name| !name.contains('/') && is_json(name)),
        None => row == file,
    }
}

/// Every JSON file parses.
#[test]
fn every_fixture_parses() {
    let files = files_under(&fixtures());
    let parsed: Vec<&String> = files.iter().filter(|file| is_json(file)).collect();
    assert!(
        parsed.len() > 50,
        "too few fixtures found: {}",
        parsed.len()
    );
    for file in parsed {
        json(file);
    }
}

/// Every file under `fixtures/` but the README has exactly one row, and every row names a file.
#[test]
fn readme_and_tree_agree() {
    let rows = readme_rows();
    assert!(!rows.is_empty(), "the README has no table rows");
    let files = files_under(&fixtures());
    for file in files.iter().filter(|file| *file != "README.md") {
        let covering: Vec<&String> = rows.iter().filter(|row| row_covers(row, file)).collect();
        assert_eq!(covering.len(), 1, "{file}: README rows {covering:?}");
    }
    for row in &rows {
        assert!(
            files.iter().any(|file| row_covers(row, file)),
            "README row {row} names no file"
        );
    }
}

/// The negative control of the README check: a file with no row, and a row with no file.
#[test]
fn readme_rows_cover_only_their_files() {
    assert!(row_covers(
        "wire/message/<type>.json",
        "wire/message/ping.json"
    ));
    assert!(!row_covers(
        "wire/message/<type>.json",
        "wire/message/x/ping.json"
    ));
    assert!(!row_covers("wire/message/<type>.json", "wire/index.json"));
    assert!(!row_covers(
        "wire/message/<type>.json",
        "wire/message/ping.txt"
    ));
    assert!(row_covers(
        "redact/credentials.json",
        "redact/credentials.json"
    ));
    assert!(!row_covers("redact/credentials.json", "redact/other.json"));
}

/// Each of the index's constants has its sample, each sample is listed, and each sample is an
/// envelope of its own type, with the index's id and ts.
#[test]
fn wire_matches_index() {
    let index = json("wire/index.json");
    let id = index["id"].as_str().expect("index.id");
    let ts = index["ts"].as_str().expect("index.ts");
    assert!(index["protocolVersion"].is_u64(), "index.protocolVersion");
    let mut listed = BTreeSet::new();
    for (key, directory) in WIRE_DIRECTORIES {
        let entries = index[key]
            .as_object()
            .unwrap_or_else(|| panic!("index.{key}"));
        assert!(!entries.is_empty(), "index.{key} is empty");
        for (constant, file) in entries {
            let file = file.as_str().expect("a sample path");
            assert_eq!(
                Path::new(file).parent(),
                Path::new(directory).strip_prefix("wire").ok(),
                "{constant}: {file} is outside {directory}"
            );
            listed.insert(format!("wire/{file}"));
            let sample = json(&format!("wire/{file}"));
            assert_eq!(sample["id"], id, "{file}: id");
            assert_eq!(sample["ts"], ts, "{file}: ts");
            assert!(sample["payload"].is_object(), "{file}: payload");
            match key {
                "messageTypes" => assert_eq!(sample["type"], constant.as_str(), "{file}: type"),
                "actionTypes" => {
                    assert_eq!(sample["type"], "action.request", "{file}: type");
                    assert_eq!(sample["payload"]["action"], constant.as_str(), "{file}");
                }
                _ => {
                    assert_eq!(sample["type"], "action.result", "{file}: type");
                    assert_eq!(sample["payload"]["status"], constant.as_str(), "{file}");
                }
            }
        }
    }
    let hello = json("wire/message/hello.json");
    assert_eq!(
        hello["payload"]["protocolVersion"], index["protocolVersion"],
        "the hello sample speaks the index's protocol"
    );
    let present: BTreeSet<String> = files_under(&fixtures())
        .into_iter()
        .filter(|file| file.starts_with("wire/") && file != "wire/index.json")
        .collect();
    assert_eq!(present, listed, "wire/ files against index.json");
}

/// Each cron row expects `same`, except the forms difference 4 refuses, which Go accepts, and the
/// rows difference 28 lists, whose Rust fires differ from Go's only in `Australia/Lord_Howe`.
#[test]
fn cron_expectations_follow_difference_4() {
    let table = json("cron/next_fire.json");
    let rows = table["rows"].as_array().expect("cron rows");
    assert!(!rows.is_empty(), "no cron rows");
    for row in rows {
        let input = row["input"].as_str().expect("a cron input");
        let refused = REFUSED_PREFIXES
            .iter()
            .any(|prefix| input.starts_with(prefix));
        if refused {
            assert_eq!(row["expect"]["rust"], "refuse", "{input}");
            assert_eq!(row["expect"]["difference"], 4, "{input}");
            assert!(row["go"]["fires"].is_array(), "{input}: Go accepts it");
        } else if row["expect"]["rust"] == "differs" {
            assert_eq!(row["expect"]["difference"], 28, "{input}");
            let zones = row["expect"]["fires"].as_array().expect("Rust's fires");
            assert!(!zones.is_empty(), "{input}: no Rust fires");
            for zone in zones {
                assert_eq!(zone["zone"], "Australia/Lord_Howe", "{input}");
            }
        } else {
            assert_eq!(
                row["expect"],
                serde_json::json!({ "rust": "same" }),
                "{input}"
            );
        }
        assert!(
            row["go"]["fires"].is_array() != row["go"]["error"].is_string(),
            "{input}: Go's result is fires or an error"
        );
    }
}

/// The service specs are frozen copies of the Go testdata they were taken from
/// (`internal/dockerclient/testdata`, checked byte for byte before Go was removed): exactly these
/// files, pinned by sha256, so a copy cannot drift or be regenerated by accident.
#[test]
fn service_specs_are_the_frozen_go_copies() {
    use sha2::{Digest as _, Sha256};

    let pinned = [
        (
            "service-container-kitchen-sink.json",
            "0b8437d19a0cd434519ec2da086164272a6fe5fc6b51f3298299a9e5a7615928",
        ),
        (
            "service-plugin-runtime.json",
            "19986dff625446248c7d9d5eb6411f1dc2404aafb1ac8caa93d15480b736452f",
        ),
    ];
    let directory = fixtures().join("service-spec");
    assert_eq!(
        files_under(&directory),
        pinned.iter().map(|(file, _)| (*file).to_owned()).collect(),
        "service-spec/ holds exactly the frozen copies"
    );
    for (file, want) in pinned {
        let bytes = fs::read(directory.join(file)).expect("a frozen spec");
        let got = Sha256::digest(&bytes)
            .iter()
            .fold(String::new(), |mut hex, byte| {
                use std::fmt::Write as _;
                write!(hex, "{byte:02x}").expect("writing to a String");
                hex
            });
        assert_eq!(got, want, "service-spec/{file} changed");
    }
}
