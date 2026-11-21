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

//! The identity of a workload (`internal/workloadid`).
//!
//! A Swarm service keeps the ID Docker gave it, bare, so every deep link shipped before v0.6 still
//! resolves. A Compose service (node, project, service) and a standalone container (node,
//! container) get an explicit prefix and a versioned base64url payload: shape detection would have
//! to guess, and a wrong guess routes an action at the wrong object.

use std::fmt;

use base64::Engine as _;
use base64::alphabet;
use base64::engine::{DecodePaddingMode, GeneralPurpose, GeneralPurposeConfig};
use runhold_protocol::go_json;
use serde::de::{self, Deserialize, Deserializer, MapAccess, Visitor};
use serde_json::Value;

#[cfg(test)]
mod tests;

const COMPOSE_PREFIX: &str = "cmp_";
const STANDALONE_PREFIX: &str = "ctr_";

/// The identity layout this module writes; a decoder refuses any other rather than guessing what
/// a future layout's fields mean.
const PAYLOAD_VERSION: i64 = 1;

/// Go's `base64.RawURLEncoding`: no padding written, padding refused, trailing bits tolerated.
const RAW_URL: GeneralPurpose = GeneralPurpose::new(
    &alphabet::URL_SAFE,
    GeneralPurposeConfig::new()
        .with_encode_padding(false)
        .with_decode_padding_mode(DecodePaddingMode::RequireNone)
        .with_decode_allow_trailing_bits(true),
);

/// What a decoded ID refers to (`workloadid.ID`). The agent is part of the Compose and
/// standalone identities: two nodes each running a project called `media` run two unrelated
/// projects.
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum WorkloadId {
    /// A Swarm service, by its Docker service ID.
    Swarm {
        /// The service ID.
        service_id: String,
    },
    /// A Compose service on one node.
    Compose {
        /// The node's agent.
        agent_id: String,
        /// The project.
        project: String,
        /// The service.
        service: String,
    },
    /// A standalone container on one node.
    Standalone {
        /// The node's agent.
        agent_id: String,
        /// The container.
        container_id: String,
    },
}

/// An ID this module could not have produced (`ErrMalformed`, with its detail).
#[derive(Debug, Clone, PartialEq, Eq, thiserror::Error)]
#[error("malformed workload id: {0}")]
pub struct Malformed(String);

/// The payload's fields, as Go's struct holds them.
#[derive(Debug, Default)]
struct Payload {
    version: i64,
    agent_id: String,
    project: String,
    service: String,
    container_id: String,
}

/// The ID of a Swarm service: its Docker service ID, unchanged (`Swarm`).
#[must_use]
pub fn swarm(service_id: &str) -> String {
    service_id.to_owned()
}

/// The ID of a Compose service on one node (`Compose`).
#[must_use]
pub fn compose(agent_id: &str, project: &str, service: &str) -> String {
    encode(
        COMPOSE_PREFIX,
        &[
            ("agentId", agent_id),
            ("project", project),
            ("service", service),
        ],
    )
}

/// The ID of a standalone container on one node (`Standalone`).
#[must_use]
pub fn standalone(agent_id: &str, container_id: &str) -> String {
    encode(
        STANDALONE_PREFIX,
        &[("agentId", agent_id), ("containerId", container_id)],
    )
}

/// Decodes an ID (`Parse`). An unprefixed ID is a Swarm service ID, returned as it is: the
/// compatibility path, and why only the other two kinds carry a prefix.
///
/// # Errors
///
/// [`Malformed`] for an empty ID, a payload that is not base64url or not the expected object, an
/// unsupported version, and a Compose or standalone ID missing its identity.
pub fn parse(encoded: &str) -> Result<WorkloadId, Malformed> {
    if encoded.is_empty() {
        return Err(Malformed("empty".to_owned()));
    }
    if let Some(rest) = encoded.strip_prefix(COMPOSE_PREFIX) {
        let payload = decode(rest)?;
        if payload.project.is_empty() || payload.service.is_empty() {
            return Err(Malformed(
                "compose id without a project and service".to_owned(),
            ));
        }
        return Ok(WorkloadId::Compose {
            agent_id: payload.agent_id,
            project: payload.project,
            service: payload.service,
        });
    }
    if let Some(rest) = encoded.strip_prefix(STANDALONE_PREFIX) {
        let payload = decode(rest)?;
        if payload.container_id.is_empty() {
            return Err(Malformed("standalone id without a container".to_owned()));
        }
        return Ok(WorkloadId::Standalone {
            agent_id: payload.agent_id,
            container_id: payload.container_id,
        });
    }
    Ok(WorkloadId::Swarm {
        service_id: encoded.to_owned(),
    })
}

/// The payload as Go's encoder writes it with HTML escaping off, so a project named
/// `black&white` gets the ID the browser's `JSON.stringify` mints; empty fields are omitted.
fn encode(prefix: &str, fields: &[(&str, &str)]) -> String {
    let mut json = format!("{{\"v\":{PAYLOAD_VERSION}");
    for (key, value) in fields {
        if value.is_empty() {
            continue;
        }
        json.push_str(",\"");
        json.push_str(key);
        json.push_str("\":");
        push_go_string(&mut json, value);
    }
    json.push('}');
    format!("{prefix}{}", RAW_URL.encode(json))
}

/// Go's `encodeState.string` without HTML escaping: the quote, the backslash and the three short
/// escapes, every other control character as a four-digit escape, and the two line separators,
/// which Go always escapes.
fn push_go_string(out: &mut String, value: &str) {
    out.push('"');
    for character in value.chars() {
        match character {
            '"' => out.push_str("\\\""),
            '\\' => out.push_str("\\\\"),
            '\n' => out.push_str("\\n"),
            '\r' => out.push_str("\\r"),
            '\t' => out.push_str("\\t"),
            control if u32::from(control) < 0x20 || matches!(control, '\u{2028}' | '\u{2029}') => {
                let escape = format!("\\u{:04x}", u32::from(control));
                out.push_str(&escape);
            }
            other => out.push(other),
        }
    }
    out.push('"');
}

/// Decodes a payload as Go's `json.Unmarshal` fills the struct: keys matched case-insensitively
/// in document order, the last one winning, unknown keys ignored, a `null` leaving a field as it
/// is.
fn decode(segment: &str) -> Result<Payload, Malformed> {
    // Go's decoder skips line breaks inside base64 input.
    let segment: String = segment
        .chars()
        .filter(|character| *character != '\r' && *character != '\n')
        .collect();
    let raw = RAW_URL
        .decode(segment)
        .map_err(|_| Malformed("not base64url".to_owned()))?;
    let not_an_object = || Malformed("payload is not the expected object".to_owned());
    let Entries(entries) = serde_json::from_slice(&raw).map_err(|_| not_an_object())?;
    let mut payload = Payload::default();
    for (key, field) in entries.unwrap_or_default() {
        if field.is_null() {
            continue;
        }
        if go_json::field_matches(&key, "v") {
            payload.version = field.as_i64().ok_or_else(not_an_object)?;
            continue;
        }
        let slot = if go_json::field_matches(&key, "agentid") {
            &mut payload.agent_id
        } else if go_json::field_matches(&key, "project") {
            &mut payload.project
        } else if go_json::field_matches(&key, "service") {
            &mut payload.service
        } else if go_json::field_matches(&key, "containerid") {
            &mut payload.container_id
        } else {
            continue;
        };
        field.as_str().ok_or_else(not_an_object)?.clone_into(slot);
    }
    if payload.version != PAYLOAD_VERSION {
        return Err(Malformed(format!(
            "unsupported identity version {}",
            payload.version
        )));
    }
    Ok(payload)
}

/// A payload's top-level entries in document order (`None` for `null`), which a
/// `serde_json::Value` object, sorted by key, would lose.
struct Entries(Option<Vec<(String, Value)>>);

impl<'de> Deserialize<'de> for Entries {
    fn deserialize<D: Deserializer<'de>>(deserializer: D) -> Result<Self, D::Error> {
        struct InOrder;

        impl<'de> Visitor<'de> for InOrder {
            type Value = Entries;

            fn expecting(&self, formatter: &mut fmt::Formatter<'_>) -> fmt::Result {
                formatter.write_str("an object or null")
            }

            fn visit_unit<E: de::Error>(self) -> Result<Entries, E> {
                Ok(Entries(None))
            }

            fn visit_map<A: MapAccess<'de>>(self, mut map: A) -> Result<Entries, A::Error> {
                let mut entries = Vec::new();
                while let Some(entry) = map.next_entry::<String, Value>()? {
                    entries.push(entry);
                }
                Ok(Entries(Some(entries)))
            }
        }

        deserializer.deserialize_any(InOrder)
    }
}
