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

//! A container's last healthcheck probes, read on demand from its inspect document: Runhold's
//! inventory carries the health status, never a probe's output, so nothing here is stored.

use runhold_protocol::redact;
use serde::{Deserialize, Serialize};

#[cfg(test)]
mod tests;

/// The most probes answered: Docker keeps five.
pub(super) const MAX_PROBES: usize = 5;

/// The most bytes of a probe's output Docker keeps (`maxOutputLen` in moby's `daemon/health.go`):
/// the start of the output, with [`DOCKER_ELLIPSIS`] appended when there was more.
const DOCKER_OUTPUT_BYTES: usize = 4096;

/// The characters that end the redactor's userinfo match (`redact::url_userinfo`), or close it.
const USERINFO_END: [char; 8] = ['@', '\t', '\n', '\x0C', '\r', ' ', '"', '\''];

/// What Docker appends to an output it cut.
const DOCKER_ELLIPSIS: &str = "...";

/// The most bytes of one probe's output answered, its start: Docker's own bound with its ellipsis,
/// so an output Docker kept is never cut again. The cut here is a backstop for an engine that
/// keeps more.
pub(super) const OUTPUT_MAX_BYTES: usize = DOCKER_OUTPUT_BYTES + DOCKER_ELLIPSIS.len();

/// The answer of `GET /api/containers/{id}/health`.
#[derive(Debug, Default, PartialEq, Eq, Serialize)]
#[serde(rename_all = "camelCase")]
pub(super) struct HealthJson {
    /// Docker's verdict, `None` when the container has no healthcheck.
    pub(super) status: Option<String>,
    /// How many probes in a row have failed.
    pub(super) failing_streak: Option<i64>,
    /// The last probes, oldest first.
    pub(super) probes: Vec<ProbeJson>,
}

/// One probe.
#[derive(Debug, Default, PartialEq, Eq, Serialize)]
#[serde(rename_all = "camelCase")]
pub(super) struct ProbeJson {
    pub(super) start: Option<String>,
    pub(super) end: Option<String>,
    pub(super) exit_code: Option<i64>,
    /// The start of its output, credentials redacted, at most [`OUTPUT_MAX_BYTES`].
    pub(super) output: String,
    /// Whether the end of the output was dropped, by Docker or here.
    pub(super) truncated: bool,
}

#[derive(Debug, Default, Deserialize)]
#[serde(default, rename_all = "PascalCase")]
struct Document {
    state: State,
}

#[derive(Debug, Default, Deserialize)]
#[serde(default, rename_all = "PascalCase")]
struct State {
    health: Option<Health>,
}

#[derive(Debug, Default, Deserialize)]
#[serde(default, rename_all = "PascalCase")]
struct Health {
    status: Option<String>,
    failing_streak: Option<i64>,
    log: Option<Vec<Probe>>,
}

#[derive(Debug, Default, Deserialize)]
#[serde(default, rename_all = "PascalCase")]
struct Probe {
    start: Option<String>,
    end: Option<String>,
    exit_code: Option<i64>,
    output: Option<String>,
}

/// The health subset of an inspect `document`; the rest of the document is dropped here.
///
/// # Errors
///
/// When the document is not JSON.
pub(super) fn health_of(document: &[u8]) -> Result<HealthJson, serde_json::Error> {
    let document: Document = serde_json::from_slice(document)?;
    let Some(health) = document.state.health else {
        return Ok(HealthJson::default());
    };
    let log = health.log.unwrap_or_default();
    let skip = log.len().saturating_sub(MAX_PROBES);
    let probes = log
        .into_iter()
        .skip(skip)
        .map(|probe| {
            let (output, truncated) = probe_output(&probe.output.unwrap_or_default());
            ProbeJson {
                start: probe.start,
                end: probe.end,
                exit_code: probe.exit_code,
                output,
                truncated,
            }
        })
        .collect();
    Ok(HealthJson {
        status: health.status.filter(|status| !status.is_empty()),
        failing_streak: health.failing_streak,
        probes,
    })
}

/// A probe's output as answered, and whether its end was dropped.
///
/// Docker cut it before Runhold saw it, so a credential may end at Docker's cut, half a URL's
/// userinfo the redactor no longer recognises without its `@`: that dangling authority is dropped
/// first. What is left is redacted whole, then cut, so this cut cannot split a credential either.
fn probe_output(raw: &str) -> (String, bool) {
    let (text, docker_cut) = match raw.strip_suffix(DOCKER_ELLIPSIS) {
        Some(kept) if raw.len() > DOCKER_OUTPUT_BYTES => (without_dangling_userinfo(kept), true),
        Some(_) | None => (raw, false),
    };
    let redacted = redact::credentials(text);
    let (output, cut) = head(&redacted, OUTPUT_MAX_BYTES);
    (output, docker_cut || cut)
}

/// `text` without a URL authority left open at its end: one whose userinfo may go on past the
/// cut. Everything up to and including the scheme's `://` is kept.
fn without_dangling_userinfo(text: &str) -> &str {
    let Some(authority) = text.rfind("://").map(|scheme| scheme + "://".len()) else {
        return text;
    };
    let closed = text[authority..].contains(USERINFO_END);
    if closed { text } else { &text[..authority] }
}

/// The first `max` bytes of `text`, ending on a character, and whether anything was cut.
fn head(text: &str, max: usize) -> (String, bool) {
    if text.len() <= max {
        return (text.to_owned(), false);
    }
    let mut end = max;
    while !text.is_char_boundary(end) {
        end -= 1;
    }
    (text[..end].to_owned(), true)
}
