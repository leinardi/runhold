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

//! The controller rows of `testenv/fixtures/config/conversions.json`, what Go's `Load` made of
//! each form (`TestPortGenConfig`, go1.26.11): every row reads as Go read it, both refuse it, or
//! the row is listed in [`DIFFERENT`] with the difference that allows it. A duration is compared
//! by its nanoseconds, since its text is Go's `Duration.String`.

use serde_json::Value;

use super::tests::load_text;
use super::{ControllerConfig, LoadError};

const FIXTURE: &str = include_str!("../../../../testenv/fixtures/config/conversions.json");

/// The mode every row loads with, from the environment, so that only the row's key decides.
const AUTH: (&str, &str) = ("RUNHOLD_AUTH__MODE", "none");

/// What the Rust loader makes of a row.
#[derive(Debug, Clone, PartialEq)]
enum Outcome {
    /// The value read back, as the fixture writes it.
    Value(Value),
    /// A problem, or a file that does not parse.
    Refused,
}

/// A Rust outcome in [`DIFFERENT`].
#[derive(Debug, Clone, Copy)]
enum Rust {
    /// The value, as JSON text.
    Json(&'static str),
    Refused,
}

impl Rust {
    fn outcome(self) -> Outcome {
        match self {
            Self::Json(text) => Outcome::Value(serde_json::from_str(text).expect("JSON")),
            Self::Refused => Outcome::Refused,
        }
    }
}

/// The rows that read differently from Go: (source, key, raw, or the whole document for a row
/// that has one), the Rust outcome, and the difference or finding that allows it.
const TIMEOUT: &str = "server.shutdown_timeout";
const IDLE: &str = "terminal.max_idle";
const RETENTION: &str = "events.retention";
const SHELLS: &str = "terminal.default_shells";
const LABELS: &str = "maintenance.digest_refresh.targets.swarm_services.include_labels";

const DIFFERENT: &[(&str, &str, &str, Rust, &str)] = &[
    (
        "yaml",
        TIMEOUT,
        "1__0",
        Rust::Refused,
        "difference 14 (finding 34)",
    ),
    ("yaml", TIMEOUT, "8.7", Rust::Refused, "difference 14"),
    ("yaml", TIMEOUT, "true", Rust::Refused, "difference 14"),
    ("yaml", TIMEOUT, "false", Rust::Refused, "difference 14"),
    ("yaml", TIMEOUT, "\"45\"", Rust::Refused, "difference 14"),
    ("yaml", TIMEOUT, "\"\"", Rust::Refused, "difference 14"),
    (
        "yaml",
        TIMEOUT,
        "9223372036854775808",
        Rust::Refused,
        "difference 14: an integer outside the 64-bit range for an integer key (Go wraps it)",
    ),
    (
        "env",
        TIMEOUT,
        "00",
        Rust::Refused,
        "difference 14 (finding 33)",
    ),
    (
        "env",
        TIMEOUT,
        "010",
        Rust::Refused,
        "difference 14 (finding 33)",
    ),
    (
        "env",
        TIMEOUT,
        "0x10",
        Rust::Refused,
        "difference 14 (finding 33)",
    ),
    (
        "env",
        TIMEOUT,
        "0o17",
        Rust::Refused,
        "difference 14 (finding 33)",
    ),
    (
        "env",
        TIMEOUT,
        "0b11",
        Rust::Refused,
        "difference 14 (finding 33)",
    ),
    (
        "env",
        TIMEOUT,
        "1_000",
        Rust::Refused,
        "difference 14 (finding 33)",
    ),
    ("env", TIMEOUT, "", Rust::Refused, "difference 14"),
    ("yaml", IDLE, ".5h", Rust::Refused, "difference 3"),
    ("env", IDLE, ".5h", Rust::Refused, "difference 3"),
    ("yaml", IDLE, "60", Rust::Refused, "difference 14"),
    ("yaml", IDLE, "1.5", Rust::Refused, "difference 14"),
    ("yaml", IDLE, "true", Rust::Refused, "difference 14"),
    (
        "yaml",
        RETENTION,
        "1h1d",
        Rust::Refused,
        "difference 3 (finding 32)",
    ),
    (
        "yaml",
        RETENTION,
        "1d1d",
        Rust::Refused,
        "difference 3 (finding 32)",
    ),
    (
        "yaml",
        RETENTION,
        "1.5h30m",
        Rust::Refused,
        "difference 3 (finding 32)",
    ),
    (
        "yaml",
        RETENTION,
        "1.0000000001s",
        Rust::Refused,
        "difference 3 (finding 32)",
    ),
    (
        "yaml",
        RETENTION,
        "7d 12h",
        Rust::Json("648000000000000"),
        "difference 3 (finding 32)",
    ),
    (
        "yaml",
        RETENTION,
        "1h, 30m",
        Rust::Json("5400000000000"),
        "difference 3 (finding 32)",
    ),
    (
        "yaml",
        RETENTION,
        "1,5h",
        Rust::Json("5400000000000"),
        "difference 3 (finding 32)",
    ),
    (
        "yaml",
        RETENTION,
        "2 hours",
        Rust::Json("7200000000000"),
        "difference 3 (finding 32)",
    ),
    (
        "env",
        RETENTION,
        "1h1d",
        Rust::Refused,
        "difference 3 (finding 32)",
    ),
    (
        "env",
        RETENTION,
        "1d1d",
        Rust::Refused,
        "difference 3 (finding 32)",
    ),
    (
        "env",
        RETENTION,
        "1.5h30m",
        Rust::Refused,
        "difference 3 (finding 32)",
    ),
    (
        "env",
        RETENTION,
        "1.0000000001s",
        Rust::Refused,
        "difference 3 (finding 32)",
    ),
    (
        "env",
        RETENTION,
        "7d 12h",
        Rust::Json("648000000000000"),
        "difference 3 (finding 32)",
    ),
    (
        "env",
        RETENTION,
        "1h, 30m",
        Rust::Json("5400000000000"),
        "difference 3 (finding 32)",
    ),
    (
        "env",
        RETENTION,
        "1,5h",
        Rust::Json("5400000000000"),
        "difference 3 (finding 32)",
    ),
    (
        "env",
        RETENTION,
        "2 hours",
        Rust::Json("7200000000000"),
        "difference 3 (finding 32)",
    ),
    ("yaml", SHELLS, "true", Rust::Refused, "difference 14"),
    (
        "yaml",
        LABELS,
        "{team: true}",
        Rust::Refused,
        "difference 14",
    ),
    (
        "yaml",
        LABELS,
        "{team: 1.5}",
        Rust::Refused,
        "difference 14",
    ),
    (
        "yaml",
        LABELS,
        "{true: x}",
        Rust::Refused,
        "difference 14 (finding 38)",
    ),
    (
        "yaml",
        LABELS,
        "{010: x}",
        Rust::Refused,
        "difference 14 (finding 38)",
    ),
    (
        "yaml",
        LABELS,
        "{null: x}",
        Rust::Refused,
        "difference 14 (finding 38)",
    ),
    (
        "yaml",
        LABELS,
        "{12: x}",
        Rust::Refused,
        "difference 14 (finding 38)",
    ),
    (
        "yaml",
        LABELS,
        "maintenance:\n  digest_refresh:\n    targets:\n      swarm_services:\n        \
         include_labels:\n          &k team: a\n          *k : b\n",
        Rust::Refused,
        "difference 14 (finding 38)",
    ),
    (
        "yaml",
        "true",
        "true: x\n010: y\n",
        Rust::Refused,
        "difference 14 (finding 38)",
    ),
];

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

fn read_back(config: &ControllerConfig, key: &str) -> Value {
    let nanoseconds = |duration: jiff::SignedDuration| Value::from(duration.as_nanos());
    match key {
        "server.shutdown_timeout" => Value::from(config.server.shutdown_timeout),
        "terminal.max_idle" => nanoseconds(config.terminal.max_idle),
        "terminal.max_session_lifetime" => nanoseconds(config.terminal.max_session_lifetime),
        "events.retention" => nanoseconds(config.events.retention),
        "terminal.default_shells" => Value::from(config.terminal.default_shells.clone()),
        "maintenance.digest_refresh.targets.swarm_services.include_labels" => {
            let labels = &config
                .maintenance
                .digest_refresh
                .targets
                .swarm_services
                .include_labels;
            labels
                .iter()
                .map(|(name, value)| (name.clone(), Value::from(value.clone())))
                .collect::<serde_json::Map<String, Value>>()
                .into()
        }
        other => panic!("no reader for {other}"),
    }
}

fn rust_outcome(row: &Value) -> Outcome {
    let text = |field: &str| row[field].as_str().unwrap_or_default().to_owned();
    let (key, raw, read) = (text("key"), text("raw"), text("read"));
    let result = if text("source") == "env" {
        let name = text("env");
        load_text("", &[AUTH, (name.as_str(), raw.as_str())])
    } else {
        let document = row["doc"]
            .as_str()
            .map_or_else(|| nested(&key, &raw), str::to_owned);
        match config_layer::yaml::parse(&document, config_layer::yaml::Booleans::GoYamlV3) {
            Ok(_) => load_text(&document, &[AUTH]),
            Err(_) => return Outcome::Refused,
        }
    };
    match result {
        Ok(config) => Outcome::Value(read_back(&config, &read)),
        Err(LoadError::Problems(_) | LoadError::File(_)) => Outcome::Refused,
    }
}

fn go_outcome(row: &Value) -> Outcome {
    row["result"]
        .get("value")
        .map_or(Outcome::Refused, |value| {
            Outcome::Value(value.get("nanoseconds").unwrap_or(value).clone())
        })
}

#[test]
fn the_controller_rows_read_as_go_or_as_a_listed_difference() {
    let fixture: Value = serde_json::from_str(FIXTURE).expect("the fixture is JSON");
    let rows: Vec<&Value> = fixture["rows"]
        .as_array()
        .expect("rows")
        .iter()
        .filter(|row| row["loader"] == "controller")
        .collect();
    assert_eq!(rows.len(), 139, "the fixture's controller rows");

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
