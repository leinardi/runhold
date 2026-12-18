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

//! The differential corpus: every case Go's `Scan` was run on (portgen,
//! `testdata/corpus-written.json` and `corpus-mutations.json`), with its files, configuration and
//! limits, and Go's findings or error text.

use std::collections::BTreeMap;
use std::path::Path;

use serde::Deserialize;

use super::{Limits, Project, mkdir, resolved, scan_with, text, write};

#[derive(Deserialize)]
struct Case {
    name: String,
    files: BTreeMap<String, String>,
    #[serde(default)]
    files_bytes: BTreeMap<String, Vec<u8>>,
    #[serde(default)]
    dirs: Vec<String>,
    config_files: Option<Vec<String>>,
    #[serde(default)]
    env_files: Vec<String>,
    limits: Option<LimitOverrides>,
    generated: Option<Generated>,
    want: Outcome,
}

#[derive(Deserialize)]
#[expect(
    clippy::struct_field_names,
    reason = "the names are the corpus's JSON keys, which are Go's Limits fields"
)]
struct LimitOverrides {
    max_files: Option<usize>,
    max_bytes_per_file: Option<u64>,
    max_bytes_aggregate: Option<u64>,
    max_depth: Option<usize>,
    max_nodes_per_file: Option<usize>,
    max_nodes_aggregate: Option<usize>,
    max_paths: Option<usize>,
    max_path_bytes: Option<usize>,
}

/// compose.yaml as `prefix + unit * count + suffix`, for inputs too big to store.
#[derive(Deserialize)]
struct Generated {
    prefix: String,
    unit: String,
    count: usize,
    suffix: String,
}

#[derive(Deserialize, Debug, PartialEq, Eq, Default)]
struct Outcome {
    paths: Option<Vec<String>>,
    services: Option<Vec<String>>,
    images: Option<BTreeMap<String, String>>,
    external_networks: Option<BTreeMap<String, String>>,
    external_volumes: Option<BTreeMap<String, String>>,
    error: Option<String>,
    #[serde(default)]
    refused: bool,
}

/// The cases Go accepts and Rust refuses, or the other way round, by class
/// (`testdata/corpus-differences.txt`, which says what each class is).
fn known_differences() -> BTreeMap<&'static str, &'static str> {
    include_str!("../testdata/corpus-differences.txt")
        .lines()
        .filter(|line| !line.starts_with('#') && !line.is_empty())
        .filter_map(|line| line.split_once('\t'))
        .collect()
}

fn limits(overrides: Option<&LimitOverrides>) -> Limits {
    let mut limits = Limits::DEFAULT;
    let Some(over) = overrides else {
        return limits;
    };
    limits.max_files = over.max_files.unwrap_or(limits.max_files);
    limits.max_bytes_per_file = over.max_bytes_per_file.unwrap_or(limits.max_bytes_per_file);
    limits.max_bytes_aggregate = over
        .max_bytes_aggregate
        .unwrap_or(limits.max_bytes_aggregate);
    limits.max_depth = over.max_depth.unwrap_or(limits.max_depth);
    limits.max_nodes_per_file = over.max_nodes_per_file.unwrap_or(limits.max_nodes_per_file);
    limits.max_nodes_aggregate = over
        .max_nodes_aggregate
        .unwrap_or(limits.max_nodes_aggregate);
    limits.max_paths = over.max_paths.unwrap_or(limits.max_paths);
    limits.max_path_bytes = over.max_path_bytes.unwrap_or(limits.max_path_bytes);
    limits
}

/// The Rust scan of one case, in the corpus's shape: paths and texts with the project directory
/// as `<wd>` and its parent as `<parent>`.
fn run(case: &Case) -> Outcome {
    let dir = tempfile::tempdir().expect("tempdir");
    for sub in &case.dirs {
        mkdir(&dir.path().join(sub));
    }
    for (name, content) in &case.files {
        let content = match (&case.generated, name.as_str()) {
            (Some(generated), "compose.yaml") => format!(
                "{}{}{}",
                generated.prefix,
                generated.unit.repeat(generated.count),
                generated.suffix
            ),
            _ => content.clone(),
        };
        write(&dir.path().join(name), content.as_bytes());
    }
    for (name, content) in &case.files_bytes {
        write(&dir.path().join(name), content);
    }
    let working_dir = text(dir.path());
    let project = Project {
        working_dir: working_dir.clone(),
        config_files: case
            .config_files
            .clone()
            .unwrap_or_else(|| vec!["compose.yaml".to_owned()]),
        env_files: case.env_files.clone(),
    };
    let real = resolved(dir.path());
    let parents: Vec<String> = [&real, &working_dir]
        .iter()
        .filter_map(|path| Path::new(path).parent().map(text))
        .collect();
    let normalize = |value: &str| {
        let mut value = value.replace(&real, "<wd>").replace(&working_dir, "<wd>");
        for parent in &parents {
            value = value.replace(parent, "<parent>");
        }
        value
    };
    let empty_to_none = |map: &BTreeMap<String, String>| (!map.is_empty()).then(|| map.clone());

    match scan_with(&project, &limits(case.limits.as_ref())) {
        Ok(findings) => Outcome {
            paths: Some(findings.paths.iter().map(|path| normalize(path)).collect()),
            services: (!findings.services.is_empty()).then_some(findings.services),
            images: empty_to_none(&findings.images),
            external_networks: empty_to_none(&findings.external_networks),
            external_volumes: empty_to_none(&findings.external_volumes),
            ..Outcome::default()
        },
        Err(error) => Outcome {
            error: Some(normalize(&error.to_string())),
            refused: error.is_refused(),
            ..Outcome::default()
        },
    }
}

/// The refusals of a file's YAML rather than of its Compose shape: a syntax error, a second
/// document, UTF-16, a character Compose reads as a line break.
const YAML_REFUSALS: [&str; 4] = [
    " is not valid YAML: ",
    " holds more than one YAML document ",
    " is UTF-16: ",
    ", which Compose reads as a line break and the scan as text",
];

/// A refusal of the file's YAML. Its wording is granit's or the scan's, not yaml.v3's, so only
/// the refusal itself is compared.
fn yaml_refusal(outcome: &Outcome) -> bool {
    outcome
        .error
        .as_deref()
        .is_some_and(|error| YAML_REFUSALS.iter().any(|refusal| error.contains(refusal)))
}

/// The classes of `corpus-differences.txt`, and whether the Rust scan refuses the cases of each
/// (where Go accepts) or accepts them (where Go refuses). The file says why for each.
const CLASSES: [(&str, bool); 5] = [
    ("flow-root-then-content", true),
    ("libyaml-refuses", false),
    ("tag-uri", true),
    ("utf-16", true),
    ("whole-stream", true),
];

/// Every corpus case gives Go's answer: the same findings, or the same refusal (any refusal where
/// either side refuses the YAML), but for the listed differences, which must still accept where Go
/// refuses or refuse where Go accepts, as their class says.
#[test]
fn scan_matches_the_go_corpus() {
    // Split in two files, each under the repository's large-file limit: the written cases and
    // the seeded mutations, together Go's output as it was captured.
    let mut cases: Vec<Case> =
        serde_json::from_str(include_str!("../testdata/corpus-written.json")).expect("corpus");
    let mutations: Vec<Case> =
        serde_json::from_str(include_str!("../testdata/corpus-mutations.json")).expect("corpus");
    cases.extend(mutations);
    assert!(cases.len() > 1500, "the corpus lost its cases");
    let known = known_differences();
    let mut failures = Vec::new();
    for case in &cases {
        let got = run(case);
        let refuses = known.get(case.name.as_str()).map(|class| {
            CLASSES
                .iter()
                .find(|(name, _)| name == class)
                .map(|&(_, refuses)| refuses)
        });
        let same = got == case.want
            || (got.refused
                && case.want.refused
                && (yaml_refusal(&got) || yaml_refusal(&case.want)));
        match (same, refuses) {
            (true, None) => {}
            (_, Some(None)) => {
                failures.push(format!("{} is listed with no known class", case.name));
            }
            (false, Some(Some(refuses)))
                if got.refused == refuses && case.want.refused != refuses => {}
            (true, Some(_)) => {
                failures.push(format!(
                    "{} is listed as a difference but matches Go",
                    case.name
                ));
            }
            (false, _) => failures.push(format!(
                "{}\n   go:   {:?}\n   rust: {:?}",
                case.name, case.want, got
            )),
        }
    }
    let names: Vec<&str> = cases.iter().map(|case| case.name.as_str()).collect();
    for name in known.keys() {
        if !names.contains(name) {
            failures.push(format!(
                "{name} is listed as a difference but is not in the corpus"
            ));
        }
    }
    assert!(
        failures.is_empty(),
        "{} of {} cases differ from Go:\n{}",
        failures.len(),
        cases.len(),
        failures.join("\n")
    );
}
