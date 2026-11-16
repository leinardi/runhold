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

//! The schema walk: every key read through config-layer's typing, a problem for every value
//! that does not read and every key the schema does not hold, and the source of each value kept
//! for validation.

use std::collections::BTreeMap;
use std::path::{Path, PathBuf};

use config_layer::{
    BareZero, BoolSpelling, DayUnit, DurationSyntax, EnvOverlay, IntegerSyntax, IntegerText, Map,
    Node, Problem, Problems, Raw, ScalarLists, Source, Typing, Unseparated,
};
use jiff::SignedDuration;

use super::{AgentConfig, BootstrapToken, ComposeProject, ENV_PREFIX, LogFormat, LogLevel};

pub(super) const RULE_UNKNOWN: &str = "unknown key";

const ROOT_KEYS: &[&str] = &[
    "controller",
    "telemetry",
    "log",
    "data_dir",
    "compose_projects",
];
const CONTROLLER_KEYS: &[&str] = &["url", "bootstrap_token", "heartbeat_interval", "tls"];
const TLS_KEYS: &[&str] = &["ca_file", "skip_verify"];
const TELEMETRY_KEYS: &[&str] = &["disk_interval", "volume_interval"];
const LOG_KEYS: &[&str] = &["format", "level", "include_time"];
const PROJECT_KEYS: &[&str] = &[
    "project_name",
    "working_dir",
    "config_files",
    "env_files",
    "profiles",
];

/// Go's loader as difference 14 keeps it: `strconv.ParseBool` spellings for an environment
/// boolean, decimal environment integers (finding 33), an integer read as its text, a scalar
/// lifted into a list, and a bare `0` and the day unit in a duration.
const fn typing() -> Typing {
    Typing::strict()
        .booleans(BoolSpelling::GoParseBool)
        .integers(IntegerSyntax::Decimal)
        .integer_text(IntegerText::Decimal)
        .scalar_lists(ScalarLists::Lifted)
        .durations(DurationSyntax::new(
            BareZero::Zero,
            DayUnit::TwentyFourHours,
        ))
}

/// Whether `path` (lowercased, a project key as written) is a key the agent reads.
fn is_known(path: &[&str]) -> bool {
    match path {
        ["data_dir"] => true,
        ["controller", key] => CONTROLLER_KEYS.contains(key) && *key != "tls",
        ["controller", "tls", key] => TLS_KEYS.contains(key),
        ["telemetry", key] => TELEMETRY_KEYS.contains(key),
        ["log", key] => LOG_KEYS.contains(key),
        ["compose_projects", project, key] => !project.contains('.') && PROJECT_KEYS.contains(key),
        _ => false,
    }
}

/// Go's `envKey`: `RUNHOLD_A__B` is `a.b`, a variable without `__` a one-segment key, and the
/// segment after `compose_projects` keeps its case. No agent key splits a list value: a list
/// variable is one item, lifted.
pub(super) fn overlay() -> EnvOverlay<'static> {
    EnvOverlay::new(ENV_PREFIX, "__", Unseparated::Mapped, is_known)
        .map_paths(|path| path == ["compose_projects"])
}

/// The configuration as read, before validation, with where each value came from.
#[derive(Debug)]
pub(super) struct Decoded {
    pub(super) config: AgentConfig,
    sources: BTreeMap<String, Source>,
}

impl Decoded {
    /// Where the value at `path` came from: its own node, else the first of `fallbacks` that was
    /// read (a project entry for its missing field), else nowhere.
    pub(super) fn source(&self, path: &str, fallbacks: &[&str]) -> Source {
        std::iter::once(path)
            .chain(fallbacks.iter().copied())
            .find_map(|path| self.sources.get(path))
            .cloned()
            .unwrap_or(Source::Missing)
    }
}

/// Reads `tree` over the defaults, pushing a problem for each key that does not read; such a key
/// keeps its default, so validation does not report it a second time.
pub(super) fn decode(tree: &Map, file: &Path, problems: &mut Problems) -> Decoded {
    let mut walker = Walker {
        typing: typing(),
        file,
        problems,
        sources: BTreeMap::new(),
    };
    let mut config = AgentConfig::default();
    walker.unknown_keys(tree, "", ROOT_KEYS);
    let root = Parent::Map(tree);

    let controller = walker.section(root, "controller", CONTROLLER_KEYS);
    let defaults = &mut config.controller;
    defaults.url = walker.text(controller, "controller.url", &defaults.url);
    let token = walker.text(controller, "controller.bootstrap_token", "");
    defaults.bootstrap_token = BootstrapToken(token);
    defaults.heartbeat_interval = walker.duration(
        controller,
        "controller.heartbeat_interval",
        defaults.heartbeat_interval,
    );
    let tls = walker.section(controller, "controller.tls", TLS_KEYS);
    let ca_file = walker.text(tls, "controller.tls.ca_file", "");
    defaults.tls.ca_file = PathBuf::from(ca_file);
    defaults.tls.skip_verify = walker.boolean(tls, "controller.tls.skip_verify", false);

    let telemetry = walker.section(root, "telemetry", TELEMETRY_KEYS);
    let defaults = &mut config.telemetry;
    defaults.disk_interval =
        walker.duration(telemetry, "telemetry.disk_interval", defaults.disk_interval);
    defaults.volume_interval = walker.duration(
        telemetry,
        "telemetry.volume_interval",
        defaults.volume_interval,
    );

    let log = walker.section(root, "log", LOG_KEYS);
    config.log.format = walker.log_format(log);
    config.log.level = walker.log_level(log);
    config.log.include_time = walker.boolean(log, "log.include_time", true);

    let data_dir = walker.text(root, "data_dir", "/var/lib/runhold/agent");
    config.data_dir = PathBuf::from(data_dir);
    config.compose_projects = walker.compose_projects(root);

    Decoded {
        config,
        sources: walker.sources,
    }
}

/// A section as the walk found it.
#[derive(Clone, Copy)]
enum Parent<'tree> {
    /// A mapping.
    Map(&'tree Map),
    /// A `null` section (or a null above it): every field below is its zero value.
    Zero(&'tree Node),
    /// Not written, or not a mapping (already a problem): every field keeps its default.
    Absent,
}

/// A field as the walk found it.
enum Slot<'tree> {
    Value(&'tree Node),
    Zero(&'tree Node),
    Absent,
}

struct Walker<'run> {
    typing: Typing,
    file: &'run Path,
    problems: &'run mut Problems,
    sources: BTreeMap<String, Source>,
}

impl Walker<'_> {
    fn problem(&mut self, path: &str, node: &Node, message: impl Into<String>) {
        self.problems
            .push(Problem::new(path, Source::of(node, self.file), message));
    }

    fn record(&mut self, path: &str, node: &Node) {
        self.sources
            .insert(path.to_owned(), Source::of(node, self.file));
    }

    /// The node for the last segment of `path` below `parent`.
    fn slot<'tree>(&mut self, parent: Parent<'tree>, path: &str) -> Slot<'tree> {
        let key = path.rsplit('.').next().unwrap_or(path);
        let slot = match parent {
            Parent::Absent => Slot::Absent,
            Parent::Zero(node) => Slot::Zero(node),
            Parent::Map(map) => match map.get(key) {
                None => Slot::Absent,
                Some(node) if node.value == Raw::Null => Slot::Zero(node),
                Some(node) => Slot::Value(node),
            },
        };
        if let Slot::Value(node) | Slot::Zero(node) = slot {
            self.record(path, node);
        }
        slot
    }

    fn section<'tree>(
        &mut self,
        parent: Parent<'tree>,
        path: &str,
        known: &[&str],
    ) -> Parent<'tree> {
        let section = self.mapping(parent, path);
        if let Parent::Map(map) = section {
            self.unknown_keys(map, path, known);
        }
        section
    }

    /// The mapping at `path`, with no check of its keys.
    fn mapping<'tree>(&mut self, parent: Parent<'tree>, path: &str) -> Parent<'tree> {
        match self.slot(parent, path) {
            Slot::Absent => Parent::Absent,
            Slot::Zero(node) => Parent::Zero(node),
            Slot::Value(node) => {
                if let Raw::Map(map) = &node.value {
                    Parent::Map(map)
                } else {
                    let message = format!("expected a map, got {}", node.value.kind());
                    self.problem(path, node, message);
                    Parent::Absent
                }
            }
        }
    }

    fn unknown_keys(&mut self, map: &Map, prefix: &str, known: &[&str]) {
        for (name, node) in map {
            if !known.contains(&name.as_str()) {
                let path = joined(prefix, name);
                self.problem(&path, node, RULE_UNKNOWN);
            }
        }
    }

    fn text(&mut self, parent: Parent<'_>, path: &str, default: &str) -> String {
        match self.slot(parent, path) {
            Slot::Absent => default.to_owned(),
            Slot::Zero(_) => String::new(),
            Slot::Value(node) => self.typing.text(node).unwrap_or_else(|error| {
                self.problem(path, node, error.to_string());
                default.to_owned()
            }),
        }
    }

    fn boolean(&mut self, parent: Parent<'_>, path: &str, default: bool) -> bool {
        match self.slot(parent, path) {
            Slot::Absent => default,
            Slot::Zero(_) => false,
            Slot::Value(node) => self.typing.boolean(node).unwrap_or_else(|error| {
                self.problem(path, node, error.to_string());
                default
            }),
        }
    }

    fn duration(
        &mut self,
        parent: Parent<'_>,
        path: &str,
        default: SignedDuration,
    ) -> SignedDuration {
        match self.slot(parent, path) {
            Slot::Absent => default,
            Slot::Zero(_) => SignedDuration::ZERO,
            Slot::Value(node) => self.typing.duration(node).unwrap_or_else(|error| {
                self.problem(path, node, error.to_string());
                default
            }),
        }
    }

    /// A list of text; a `null` item is the empty text, as mapstructure leaves it.
    fn texts(&mut self, parent: Parent<'_>, path: &str) -> Vec<String> {
        let Slot::Value(node) = self.slot(parent, path) else {
            return Vec::new();
        };
        let items = match self.typing.list(node) {
            Ok(items) => items,
            Err(error) => {
                self.problem(path, node, error.to_string());
                return Vec::new();
            }
        };
        let mut texts = Vec::with_capacity(items.len());
        for (index, item) in items.into_iter().enumerate() {
            let item_path = format!("{path}[{index}]");
            self.record(&item_path, item);
            if item.value == Raw::Null {
                texts.push(String::new());
                continue;
            }
            match self.typing.text(item) {
                Ok(text) => texts.push(text),
                Err(error) => self.problem(&item_path, item, error.to_string()),
            }
        }
        texts
    }

    fn log_format(&mut self, log: Parent<'_>) -> LogFormat {
        let path = "log.format";
        let text = self.text(log, path, "text");
        LogFormat::parse(&text).unwrap_or_else(|| {
            if let Slot::Value(node) = self.slot(log, path) {
                self.problem(
                    path,
                    node,
                    "the plain format is not supported: use text or json",
                );
            }
            LogFormat::Text
        })
    }

    fn log_level(&mut self, log: Parent<'_>) -> LogLevel {
        LogLevel::parse(&self.text(log, "log.level", "info"))
    }

    fn compose_projects(&mut self, root: Parent<'_>) -> BTreeMap<String, ComposeProject> {
        let path = "compose_projects";
        let mut projects = BTreeMap::new();
        // The keys are the operator's names, so there is no unknown key here.
        let Parent::Map(entries) = self.mapping(root, path) else {
            return projects;
        };
        for (name, node) in entries {
            let entry_path = format!("{path}.{name}");
            if name.contains('.') {
                // koanf splits a key at its dots, so Go read `a.b` as a nested project `a`.
                self.problem(&entry_path, node, "a project key cannot hold a dot");
                continue;
            }
            let entry = match &node.value {
                Raw::Null => {
                    self.record(&entry_path, node);
                    Parent::Zero(node)
                }
                Raw::Map(fields) => {
                    self.record(&entry_path, node);
                    self.unknown_keys(fields, &entry_path, PROJECT_KEYS);
                    Parent::Map(fields)
                }
                Raw::Bool(_)
                | Raw::Int(_)
                | Raw::Wide(_)
                | Raw::Float(_)
                | Raw::Text(_)
                | Raw::List(_) => {
                    let message = format!("expected a map, got {}", node.value.kind());
                    self.problem(&entry_path, node, message);
                    continue;
                }
            };
            let project = ComposeProject {
                project_name: self.text(entry, &format!("{entry_path}.project_name"), ""),
                working_dir: PathBuf::from(self.text(
                    entry,
                    &format!("{entry_path}.working_dir"),
                    "",
                )),
                config_files: self.texts(entry, &format!("{entry_path}.config_files")),
                env_files: self.texts(entry, &format!("{entry_path}.env_files")),
                profiles: self.texts(entry, &format!("{entry_path}.profiles")),
            };
            projects.insert(name.clone(), project);
        }
        projects
    }
}

fn joined(prefix: &str, name: &str) -> String {
    if prefix.is_empty() {
        name.to_owned()
    } else {
        format!("{prefix}.{name}")
    }
}
