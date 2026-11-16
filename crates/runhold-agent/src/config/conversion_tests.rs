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

//! The agent rows of `testenv/fixtures/config/conversions.json`, what Go's `LoadAgent` made of
//! each form (`TestPortGenConfig`, go1.26.11): every row reads as Go read it, both refuse it, or
//! the row is listed in [`DIFFERENT`] with the difference that allows it.

use serde_json::Value;

use super::tests::load_text;
use super::{AgentConfig, LoadError};

const FIXTURE: &str = include_str!("../../../../testenv/fixtures/config/conversions.json");

/// What the Rust loader makes of a row.
#[derive(Debug, Clone, PartialEq)]
enum Outcome {
    /// The value read back, as the fixture writes it.
    Value(Value),
    /// A problem, or a file that does not parse.
    Refused,
}

/// The rows that read differently from Go: (source, key, raw, or the whole document for a row
/// that has one), the Rust outcome, and the
/// difference or finding that allows it.
const DIFFERENT: &[(&str, &str, &str, Rust, &str)] = &[
    (
        "yaml",
        "data_dir",
        "1__0",
        Rust::Text("1__0"),
        "difference 14 (finding 34)",
    ),
    (
        "yaml",
        "data_dir",
        "1_0.5",
        Rust::Text("1_0.5"),
        "difference 14 (finding 34)",
    ),
    (
        "yaml",
        "data_dir",
        "8.0",
        Rust::Refused,
        "difference 14 (finding 34)",
    ),
    ("yaml", "data_dir", "1.5", Rust::Refused, "difference 14"),
    ("yaml", "data_dir", "1e3", Rust::Refused, "difference 14"),
    (
        "yaml",
        "data_dir",
        "99999999999999999999",
        Rust::Refused,
        "difference 14 (finding 34)",
    ),
    ("yaml", "data_dir", "true", Rust::Refused, "difference 14"),
    ("yaml", "data_dir", "True", Rust::Refused, "difference 14"),
    ("yaml", "data_dir", "TRUE", Rust::Refused, "difference 14"),
    ("yaml", "data_dir", "false", Rust::Refused, "difference 14"),
    (
        "yaml",
        "data_dir",
        "!!bool tRuE",
        Rust::Text("tRuE"),
        "difference 14 (finding 38)",
    ),
    (
        "yaml",
        "data_dir",
        "!!bool TRUE",
        Rust::Refused,
        "difference 14",
    ),
    (
        "yaml",
        "data_dir",
        "!x TRUE",
        Rust::Refused,
        "difference 14 (finding 38)",
    ),
    ("yaml", "data_dir", ".inf", Rust::Refused, "difference 14"),
    ("yaml", "data_dir", ".nan", Rust::Refused, "difference 14"),
    (
        "yaml",
        "controller.tls.skip_verify",
        "1",
        Rust::Refused,
        "difference 14",
    ),
    (
        "yaml",
        "controller.tls.skip_verify",
        "0",
        Rust::Refused,
        "difference 14",
    ),
    (
        "yaml",
        "controller.tls.skip_verify",
        "2",
        Rust::Refused,
        "difference 14",
    ),
    (
        "yaml",
        "controller.tls.skip_verify",
        "1.5",
        Rust::Refused,
        "difference 14",
    ),
    (
        "yaml",
        "controller.tls.skip_verify",
        "\"true\"",
        Rust::Refused,
        "difference 14",
    ),
    (
        "yaml",
        "controller.tls.skip_verify",
        "\"false\"",
        Rust::Refused,
        "difference 14",
    ),
    (
        "yaml",
        "controller.tls.skip_verify",
        "\"1\"",
        Rust::Refused,
        "difference 14",
    ),
    (
        "yaml",
        "controller.tls.skip_verify",
        "\"\"",
        Rust::Refused,
        "difference 14",
    ),
    (
        "yaml",
        "controller.tls.skip_verify",
        "!!bool tRuE",
        Rust::Refused,
        "difference 14 (finding 38)",
    ),
    (
        "env",
        "controller.tls.skip_verify",
        "",
        Rust::Refused,
        "difference 14",
    ),
    // The row's `doc`: a second document (Go read the first); maintainer's decision 2026-11-16.
    (
        "yaml",
        "data_dir",
        "data_dir: /first\n---\ndata_dir: /second\n",
        Rust::Refused,
        "difference 14 (finding 67)",
    ),
];

/// A Rust outcome in [`DIFFERENT`].
#[derive(Debug, Clone, Copy)]
enum Rust {
    Text(&'static str),
    Refused,
}

impl Rust {
    fn outcome(self) -> Outcome {
        match self {
            Self::Text(text) => Outcome::Value(Value::from(text)),
            Self::Refused => Outcome::Refused,
        }
    }
}

/// The YAML that sets the dotted `key` to `raw`.
fn nested(key: &str, raw: &str) -> String {
    let mut text = String::new();
    let segments: Vec<&str> = key.split('.').collect();
    for (depth, segment) in segments.iter().enumerate() {
        text.push_str(&"  ".repeat(depth));
        text.push_str(segment);
        text.push(':');
        if depth + 1 == segments.len() {
            text.push(' ');
            text.push_str(raw);
        }
        text.push('\n');
    }
    text
}

fn read_back(config: &AgentConfig, key: &str) -> Value {
    match key {
        "data_dir" => Value::from(config.data_dir.to_string_lossy().into_owned()),
        "controller.tls.skip_verify" => Value::from(config.controller.tls.skip_verify),
        "telemetry.disk_interval" | "telemetry.volume_interval" => {
            let interval = if key == "telemetry.disk_interval" {
                config.telemetry.disk_interval
            } else {
                config.telemetry.volume_interval
            };
            let nanoseconds = interval.as_nanos();
            assert_eq!(nanoseconds, 0, "only zero durations are rows");
            serde_json::json!({"duration": "0s", "nanoseconds": 0})
        }
        other => panic!("no reader for {other}"),
    }
}

fn rust_outcome(row: &Value) -> Outcome {
    let text = |field: &str| row[field].as_str().unwrap_or_default().to_owned();
    let (key, raw) = (text("key"), text("raw"));
    let result = if text("source") == "env" {
        let name = text("env");
        load_text("", &[(name.as_str(), raw.as_str())])
    } else {
        let document = row["doc"]
            .as_str()
            .map_or_else(|| nested(&key, &raw), str::to_owned);
        match config_layer::yaml::parse(&document, config_layer::yaml::Booleans::GoYamlV3) {
            Ok(_) => load_text(&document, &[]),
            Err(_) => return Outcome::Refused,
        }
    };
    match result {
        Ok(config) => Outcome::Value(read_back(&config, &key)),
        Err(LoadError::Problems(_) | LoadError::File(_)) => Outcome::Refused,
    }
}

fn go_outcome(row: &Value) -> Outcome {
    row["result"]
        .get("value")
        .map_or(Outcome::Refused, |value| Outcome::Value(value.clone()))
}

#[test]
fn the_agent_rows_read_as_go_or_as_a_listed_difference() {
    let fixture: Value = serde_json::from_str(FIXTURE).expect("the fixture is JSON");
    let rows: Vec<&Value> = fixture["rows"]
        .as_array()
        .expect("rows")
        .iter()
        .filter(|row| row["loader"] == "agent")
        .collect();
    assert_eq!(rows.len(), 86, "the fixture's agent rows");

    let mut unexpected = Vec::new();
    let mut listed_used = vec![false; DIFFERENT.len()];
    for row in rows {
        let (source, key, raw) = (
            row["source"].as_str().unwrap_or_default(),
            row["key"].as_str().unwrap_or_default(),
            row["doc"]
                .as_str()
                .or_else(|| row["raw"].as_str())
                .unwrap_or_default(),
        );
        let rust = rust_outcome(row);
        let listed = DIFFERENT
            .iter()
            .position(|(from, at, form, _, _)| (*from, *at, *form) == (source, key, raw));
        let want = match listed {
            Some(index) => {
                listed_used[index] = true;
                DIFFERENT[index].3.outcome()
            }
            None => go_outcome(row),
        };
        if rust != want {
            unexpected.push(format!(
                "{source} {key} {raw:?}: rust {rust:?}, want {want:?}"
            ));
        }
    }
    assert!(unexpected.is_empty(), "{}", unexpected.join("\n"));
    let unused: Vec<_> = DIFFERENT
        .iter()
        .zip(listed_used)
        .filter(|(_, used)| !used)
        .map(|(row, _)| row.2)
        .collect();
    assert!(
        unused.is_empty(),
        "listed rows the fixture does not hold: {unused:?}"
    );
}
