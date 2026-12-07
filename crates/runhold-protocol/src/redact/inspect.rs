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

//! Secrets removed from Docker inspect documents (`internal/redact/inspect.go`).
//!
//! The document is decoded as Go's `json.Decoder` with `UseNumber` reads it (the first value,
//! numbers kept as written) and written as its `Encoder` with `SetEscapeHTML(false)` writes it:
//! keys sorted, `<`, `>` and `&` as they are. Docker writes its documents with Go's encoder, so
//! they are valid UTF-8 without lone surrogates (which `serde_json` refuses and Go would replace),
//! and an exponent is always written `e+` or `e-` (`serde_json` writes `1E5` back as `1e+5`, which
//! Go would keep).

use serde_json::{Map, Value};

use crate::go_json::{self, Sorted};

/// What a redacted value is replaced with: a fixed string, never a hash, since a hash of a short
/// secret is a dictionary away from it.
pub const MARKER: &str = "[redacted]";

/// The log-driver options whose values are settings rather than secrets. Every other option is
/// redacted, so a driver nobody listed is hidden by default.
const LOG_OPTION_ALLOWLIST: [&str; 10] = [
    "max-size",
    "max-file",
    "compress",
    "mode",
    "max-buffer-size",
    "tag",
    "labels",
    "labels-regex",
    "env",
    "env-regex",
];

/// The dual-logging cache's switch, which tells the console whether a forwarding driver's logs read
/// back. Kept only while its value is one Go's `strconv.ParseBool` reads: Swarm stores a service's
/// options unvalidated, so any other value is free text and is redacted like an unknown option.
const CACHE_DISABLED: &str = "cache-disabled";

fn is_go_bool(value: &Value) -> bool {
    value.as_str().is_some_and(|text| {
        matches!(
            text,
            "1" | "t"
                | "T"
                | "TRUE"
                | "true"
                | "True"
                | "0"
                | "f"
                | "F"
                | "FALSE"
                | "false"
                | "False"
        )
    })
}

/// An inspect document that could not be redacted; nothing unread is ever passed on.
#[derive(Debug, thiserror::Error)]
pub enum InspectError {
    /// The document is not JSON.
    #[error("decode inspect document: {0}")]
    Decode(serde_json::Error),
    /// The document is empty.
    #[error("decode inspect document: EOF")]
    Empty,
    /// The redacted tree could not be written.
    #[error("encode inspect document: {0}")]
    Encode(serde_json::Error),
}

/// Redacts what an inspect document must never carry out of the controller: every environment
/// variable's value (an entry keeps its name) and every log-driver option not known to be safe
/// (an option keeps its key), wherever the daemon puts them (`redact.InspectEnv`).
///
/// # Errors
///
/// When the document does not parse.
pub fn inspect_env(document: &[u8]) -> Result<Vec<u8>, InspectError> {
    rewrite_document(document, redact_tree)
}

/// Replaces a Swarm config's payload, `Spec.Data`, with [`MARKER`], keeping the rest as the
/// daemon wrote it (`redact.ConfigData`).
///
/// # Errors
///
/// When the document does not parse.
pub fn config_data(document: &[u8]) -> Result<Vec<u8>, InspectError> {
    rewrite_document(document, |tree| {
        if let Some(spec) = tree
            .as_object_mut()
            .and_then(|root| root.get_mut("Spec"))
            .and_then(Value::as_object_mut)
            && let Some(data) = spec.get_mut("Data")
        {
            *data = Value::String(MARKER.to_owned());
        }
    })
}

fn rewrite_document(
    document: &[u8],
    rewrite: impl FnOnce(&mut Value),
) -> Result<Vec<u8>, InspectError> {
    let mut tree = serde_json::Deserializer::from_slice(document)
        .into_iter::<Value>()
        .next()
        .ok_or(InspectError::Empty)?
        .map_err(InspectError::Decode)?;
    rewrite(&mut tree);
    go_json::to_vec_unescaped(&Sorted(&tree)).map_err(InspectError::Encode)
}

fn redact_tree(node: &mut Value) {
    match node {
        Value::Object(object) => {
            for (key, child) in object.iter_mut() {
                match key.as_str() {
                    "Env" => redact_env(child),
                    "LogConfig" => redact_log_options(child, "Config"),
                    "LogDriver" => redact_log_options(child, "Options"),
                    _ => {}
                }
                redact_tree(child);
            }
        }
        Value::Array(items) => items.iter_mut().for_each(redact_tree),
        Value::Null | Value::Bool(_) | Value::Number(_) | Value::String(_) => {}
    }
}

/// Replaces the value of every `NAME=value` entry; an entry with no `=` sets nothing.
fn redact_env(node: &mut Value) {
    let Value::Array(entries) = node else {
        return;
    };
    for entry in entries {
        if let Value::String(text) = entry
            && let Some((name, _)) = text.split_once('=')
        {
            *text = format!("{name}={MARKER}");
        }
    }
}

/// Replaces the value of every option under `field` that is not on the allowlist.
fn redact_log_options(node: &mut Value, field: &str) {
    let Some(options) = node
        .as_object_mut()
        .and_then(|logging| logging.get_mut(field))
        .and_then(Value::as_object_mut)
    else {
        return;
    };
    redact_options(options);
}

fn redact_options(options: &mut Map<String, Value>) {
    for (key, value) in options.iter_mut() {
        let kept = LOG_OPTION_ALLOWLIST.contains(&key.as_str())
            || (key == CACHE_DISABLED && is_go_bool(value));
        if !kept {
            *value = Value::String(MARKER.to_owned());
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    /// A container inspect and a service inspect folded into one document (Go's
    /// `inspectFixture`).
    const INSPECT_FIXTURE: &str = r#"{
  "Id": "ctr-1",
  "Config": {"Env": ["DB_PASSWORD=hunter2", "INHERITED", "EMPTY="]},
  "HostConfig": {"LogConfig": {"Type": "splunk", "Config": {
    "splunk-token": "plain-token-value",
    "splunk-url": "https://user:secret@splunk.local:8088",
    "max-size": "10m",
    "cache-disabled": "true",
    "acme-option": "who-knows"
  }}},
  "Spec": {"TaskTemplate": {
    "ContainerSpec": {"Env": ["API_KEY=spec-secret"]},
    "LogDriver": {"Name": "loki", "Options": {"loki-url": "https://u:p@loki/api", "max-file": "3",
      "cache-disabled": "token=spec-secret", "cache-max-size": "spec-secret"}}
  }},
  "PreviousSpec": {"TaskTemplate": {
    "ContainerSpec": {"Env": ["API_KEY=previous-secret"]},
    "LogDriver": {"Name": "fluentd", "Options": {"fluentd-address": "tcp://fluent:24224"}}
  }},
  "Version": {"Index": 12345678901234567}
}"#;

    fn redacted_fixture() -> (String, Value) {
        let redacted = inspect_env(INSPECT_FIXTURE.as_bytes()).unwrap();
        let tree = serde_json::from_slice(&redacted).unwrap();
        (String::from_utf8(redacted).unwrap(), tree)
    }

    fn path<'tree>(tree: &'tree Value, keys: &[&str]) -> &'tree Value {
        keys.iter().fold(tree, |node, key| &node[*key])
    }

    /// Go: `TestInspectEnv_NoSecretSurvives`
    #[test]
    fn inspect_env_no_secret_survives() {
        let (out, _) = redacted_fixture();
        for secret in [
            "hunter2",
            "plain-token-value",
            "user:secret",
            "spec-secret",
            "previous-secret",
            "u:p@loki",
            "who-knows",
            "fluent:24224",
        ] {
            assert!(!out.contains(secret), "{secret} survived: {out}");
        }
    }

    /// Go: `TestInspectEnv_EnvKeepsTheNames`
    #[test]
    fn inspect_env_env_keeps_the_names() {
        let (_, tree) = redacted_fixture();
        let marked = |name: &str| format!("{name}={MARKER}");
        assert_eq!(
            path(&tree, &["Config", "Env"]),
            &serde_json::json!([marked("DB_PASSWORD"), "INHERITED", marked("EMPTY")])
        );
        for root in ["Spec", "PreviousSpec"] {
            assert_eq!(
                path(&tree, &[root, "TaskTemplate", "ContainerSpec", "Env"]),
                &serde_json::json!([marked("API_KEY")]),
                "{root}"
            );
        }
    }

    /// Go: `TestInspectEnv_LogOptions`
    #[test]
    fn inspect_env_log_options() {
        let (_, tree) = redacted_fixture();
        let cases: [(&[&str], &str); 11] = [
            (
                &["HostConfig", "LogConfig", "Config", "splunk-token"],
                MARKER,
            ),
            (
                &["HostConfig", "LogConfig", "Config", "acme-option"],
                MARKER,
            ),
            (&["HostConfig", "LogConfig", "Config", "splunk-url"], MARKER),
            (&["HostConfig", "LogConfig", "Config", "max-size"], "10m"),
            // The dual-logging cache's setting says whether the console can read logs back.
            (
                &["HostConfig", "LogConfig", "Config", "cache-disabled"],
                "true",
            ),
            (
                &["Spec", "TaskTemplate", "LogDriver", "Options", "loki-url"],
                MARKER,
            ),
            (
                &["Spec", "TaskTemplate", "LogDriver", "Options", "max-file"],
                "3",
            ),
            // Swarm keeps a service's options unvalidated: a cache option holding anything but a
            // boolean is free text, and the other cache options are never read at all.
            (
                &[
                    "Spec",
                    "TaskTemplate",
                    "LogDriver",
                    "Options",
                    "cache-disabled",
                ],
                MARKER,
            ),
            (
                &[
                    "Spec",
                    "TaskTemplate",
                    "LogDriver",
                    "Options",
                    "cache-max-size",
                ],
                MARKER,
            ),
            (
                &[
                    "PreviousSpec",
                    "TaskTemplate",
                    "LogDriver",
                    "Options",
                    "fluentd-address",
                ],
                MARKER,
            ),
            (&["HostConfig", "LogConfig", "Type"], "splunk"),
        ];
        for (keys, want) in cases {
            assert_eq!(path(&tree, keys), want, "{keys:?}");
        }
    }

    /// Go: `TestInspectEnv_KeepsTheRest`
    #[test]
    fn inspect_env_keeps_the_rest() {
        let (out, tree) = redacted_fixture();
        assert!(out.contains(r#""Index":12345678901234567"#), "{out}");
        assert_eq!(tree["Id"], "ctr-1");
    }

    /// Go: `TestInspectEnv_RefusesWhatDoesNotParse`
    #[test]
    fn inspect_env_refuses_what_does_not_parse() {
        assert!(inspect_env(br#"{"Config": {"Env": ["A=1"]"#).is_err());
        assert!(inspect_env(b"").is_err());
    }

    /// Go: `TestConfigData`
    #[test]
    fn config_data_cases() {
        let cases = [
            (
                r#"{"ID":"cfg-1","Version":{"Index":12},"Spec":{"Name":"app.conf","Labels":{"a":"b"},"Data":"cGFzcz1odW50ZXIy"}}"#,
                r#"{"ID":"cfg-1","Spec":{"Data":"[redacted]","Labels":{"a":"b"},"Name":"app.conf"},"Version":{"Index":12}}"#,
            ),
            (
                r#"{"Spec":{"Name":"empty","Data":""}}"#,
                r#"{"Spec":{"Data":"[redacted]","Name":"empty"}}"#,
            ),
            (
                r#"{"Spec":{"Name":"app.conf"}}"#,
                r#"{"Spec":{"Name":"app.conf"}}"#,
            ),
            (
                r#"{"Spec":{"Name":"app.conf"},"Other":{"Data":"kept"}}"#,
                r#"{"Other":{"Data":"kept"},"Spec":{"Name":"app.conf"}}"#,
            ),
        ];
        for (input, want) in cases {
            let got = config_data(input.as_bytes()).unwrap();
            assert_eq!(String::from_utf8(got).unwrap(), want, "{input}");
        }
    }

    /// Go: `TestConfigData_RefusesWhatDoesNotParse`
    #[test]
    fn config_data_refuses_what_does_not_parse() {
        assert!(config_data(br#"{"Spec":{"Data":"cGFzcw=="#).is_err());
    }

    #[test]
    fn output_is_go_s_unescaped_encoding() {
        // Go: redact.InspectEnv of this document (go1.26.11): HTML characters kept, the line
        // separators escaped, numbers as written, only the first value read.
        let got = inspect_env(
            "{\"b\":\"<&>\u{2028}\",\"a\":1.50e+3,\"c\":-0.0000012e-300} trailing".as_bytes(),
        )
        .unwrap();
        assert_eq!(
            String::from_utf8(got).unwrap(),
            "{\"a\":1.50e+3,\"b\":\"<&>\\u2028\",\"c\":-0.0000012e-300}"
        );
    }
}
