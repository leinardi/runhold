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
 * Adapted from swarm-device-access/src/metrics/testing.rs at 9b3e2a885c13, originally Apache-2.0, Copyright (c) 2026 Roberto Leinardi.
 */

//! What the tests read a recorder through: its exposition parsed back into samples.

use super::Prometheus;

/// One sample line: its name (with `_total` for a counter), its labels in the order written, and
/// its value as written.
#[derive(Debug, Clone, PartialEq, Eq)]
pub(crate) struct Sample {
    pub(crate) name: String,
    pub(crate) labels: Vec<(String, String)>,
    pub(crate) value: String,
}

/// A parsed OpenMetrics exposition.
#[derive(Debug, Clone, Default)]
pub(crate) struct Scrape {
    pub(crate) samples: Vec<Sample>,
    /// Whether the text ended with `# EOF`.
    pub(crate) ended: bool,
}

impl Scrape {
    /// The exposition of `recorder`, parsed.
    pub(crate) fn of(recorder: &Prometheus) -> Self {
        Self::parse(&String::from_utf8(recorder.exposition().body).expect("the exposition is text"))
    }

    pub(crate) fn parse(text: &str) -> Self {
        let mut scrape = Self::default();
        for line in text.lines() {
            if line == "# EOF" {
                scrape.ended = true;
            } else if !line.starts_with('#') && !line.is_empty() {
                scrape.samples.push(parse_sample(line));
            }
        }
        scrape
    }

    /// The value of the series `name` carrying `agent_id` (or its first series when `agent_id`
    /// is empty) as written, or `0` when there is none (`sampleValueFor`).
    pub(crate) fn value(&self, name: &str, agent_id: &str) -> String {
        self.samples
            .iter()
            .find(|sample| {
                sample.name == name
                    && (agent_id.is_empty()
                        || sample
                            .labels
                            .iter()
                            .any(|(key, value)| key == "agent_id" && value == agent_id))
            })
            .map_or_else(|| "0".to_owned(), |sample| sample.value.clone())
    }

    /// Whether a sample is named `name`.
    pub(crate) fn has(&self, name: &str) -> bool {
        self.samples.iter().any(|sample| sample.name == name)
    }
}

fn parse_sample(line: &str) -> Sample {
    let (head, value) = line.rsplit_once(' ').expect("a sample line");
    let value = value.to_owned();
    let Some((name, rest)) = head.split_once('{') else {
        return Sample {
            name: head.to_owned(),
            labels: Vec::new(),
            value,
        };
    };
    let body = rest.strip_suffix('}').expect("closing brace");
    let mut labels = Vec::new();
    let mut remaining = body;
    while !remaining.is_empty() {
        let (key, after) = remaining.split_once("=\"").expect("a label");
        let mut text = String::new();
        let mut chars = after.char_indices();
        let end = loop {
            match chars.next().expect("a closing quote") {
                (_, '\\') => match chars.next().expect("an escape").1 {
                    'n' => text.push('\n'),
                    other => text.push(other),
                },
                (index, '"') => break index,
                (_, other) => text.push(other),
            }
        };
        labels.push((key.to_owned(), text));
        remaining = after[end + 1..].trim_start_matches(',');
    }
    Sample {
        name: name.to_owned(),
        labels,
        value,
    }
}
