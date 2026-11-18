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
//! for validation. The keys are listed in [`keys`], and the sections read in [`schema`].

mod keys;
mod schema;

use std::collections::{BTreeMap, BTreeSet};
use std::path::Path;

use config_layer::{
    BareZero, BoolSpelling, DayUnit, DurationSyntax, EmptyValue, EnvOverlay, IntegerSyntax,
    IntegerText, ItemTrim, ListSplit, Map, Node, Problem, Problems, Raw, ScalarLists, Source,
    Typing, Unseparated,
};
use jiff::SignedDuration;

use super::{ControllerConfig, ENV_PREFIX};

pub(super) use schema::decode;

pub(super) const RULE_UNKNOWN: &str = "unknown key";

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

/// Go's `envKey` and its list split: `RUNHOLD_A__B` is `a.b`, a variable without `__` a
/// one-segment key, the segment after a role map, a label map or `compose_projects` keeps its
/// case, and only `terminal.default_shells` and `server.trusted_proxies` are split at commas (as
/// Go's `strings.Split`, untrimmed). Any other list variable is one item, lifted.
pub(super) fn overlay() -> EnvOverlay<'static> {
    EnvOverlay::new(ENV_PREFIX, "__", Unseparated::Mapped, keys::is_known)
        .map_paths(|path| {
            matches!(
                path,
                ["auth", "reverse_proxy", "role_map"] | ["compose_projects"]
            ) || matches!(path.last(), Some(&("include_labels" | "exclude_labels")))
        })
        .lists(
            |path| {
                matches!(
                    path,
                    ["terminal", "default_shells"] | ["server", "trusted_proxies"]
                )
            },
            ListSplit::new(',', ItemTrim::Untrimmed, EmptyValue::OneEmptyItem),
        )
}

/// The configuration as read, before validation, with where each value came from.
#[derive(Debug)]
pub(super) struct Decoded {
    pub(super) config: ControllerConfig,
    sources: BTreeMap<String, Source>,
    /// The paths whose value did not read: already a problem, so no rule is checked on them.
    refused: BTreeSet<String>,
}

impl Decoded {
    /// Where the value at `path` came from: its own node, else the first of `fallbacks` that was
    /// read (a section for its missing field), else nowhere.
    pub(super) fn source(&self, path: &str, fallbacks: &[&str]) -> Source {
        std::iter::once(path)
            .chain(fallbacks.iter().copied())
            .find_map(|path| self.sources.get(path))
            .cloned()
            .unwrap_or(Source::Missing)
    }

    /// Whether the value at `path` did not read.
    pub(super) fn is_refused(&self, path: &str) -> bool {
        self.refused.contains(path)
    }

    /// The variables a registry's `username_env` or `password_env` names.
    pub(super) fn named_variables(&self) -> BTreeSet<String> {
        self.config
            .registries
            .iter()
            .flat_map(|registry| [&registry.auth.username_env, &registry.auth.password_env])
            .filter(|name| !name.is_empty())
            .cloned()
            .collect()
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
    refused: BTreeSet<String>,
}

impl<'run> Walker<'run> {
    fn new(file: &'run Path, problems: &'run mut Problems) -> Self {
        Self {
            typing: typing(),
            file,
            problems,
            sources: BTreeMap::new(),
            refused: BTreeSet::new(),
        }
    }

    fn finish(self, config: ControllerConfig) -> Decoded {
        Decoded {
            config,
            sources: self.sources,
            refused: self.refused,
        }
    }

    fn problem(&mut self, path: &str, node: &Node, message: impl Into<String>) {
        self.refused.insert(path.to_owned());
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

    fn integer(&mut self, parent: Parent<'_>, path: &str, default: i64) -> i64 {
        match self.slot(parent, path) {
            Slot::Absent => default,
            Slot::Zero(_) => 0,
            Slot::Value(node) => self.typing.integer(node).unwrap_or_else(|error| {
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

    /// A list of text, `default` when not written; a `null` item is the empty text, as
    /// mapstructure leaves it.
    fn texts(&mut self, parent: Parent<'_>, path: &str, default: &[&str]) -> Vec<String> {
        let node = match self.slot(parent, path) {
            Slot::Absent => return default.iter().map(|&text| text.to_owned()).collect(),
            Slot::Zero(_) => return Vec::new(),
            Slot::Value(node) => node,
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

    /// A map of text to text, its keys as written; a `null` value is the empty text.
    fn text_map(&mut self, parent: Parent<'_>, path: &str) -> BTreeMap<String, String> {
        let mut entries = BTreeMap::new();
        let Parent::Map(map) = self.mapping(parent, path) else {
            return entries;
        };
        for (key, node) in map {
            let entry_path = format!("{path}.{key}");
            self.record(&entry_path, node);
            if node.origin.is_environment() && key.contains('.') {
                // koanf splits a variable's key at its dots, and Go then refuses the nested map
                // it made where text is expected.
                self.problem(
                    &entry_path,
                    node,
                    "a key set from the environment cannot hold a dot",
                );
                continue;
            }
            let value = if node.value == Raw::Null {
                String::new()
            } else {
                match self.typing.text(node) {
                    Ok(text) => text,
                    Err(error) => {
                        self.problem(&entry_path, node, error.to_string());
                        continue;
                    }
                }
            };
            entries.insert(key.clone(), value);
        }
        entries
    }

    /// The entries of a list of sections, each with its path and its fields' parent; a mapping
    /// is the list's one entry, as mapstructure's weak decode lifts it, and a `null` entry has
    /// every field at its zero value.
    fn entries<'tree>(
        &mut self,
        parent: Parent<'tree>,
        path: &str,
        known: &[&str],
    ) -> Vec<(String, Parent<'tree>)> {
        let Slot::Value(node) = self.slot(parent, path) else {
            return Vec::new();
        };
        let items: Vec<&Node> = match &node.value {
            Raw::List(items) => items.iter().collect(),
            Raw::Map(_) => vec![node],
            Raw::Null
            | Raw::Bool(_)
            | Raw::Int(_)
            | Raw::Wide(_)
            | Raw::Float(_)
            | Raw::Text(_) => {
                let message = format!("expected a list, got {}", node.value.kind());
                self.problem(path, node, message);
                return Vec::new();
            }
        };
        let mut entries = Vec::with_capacity(items.len());
        for (index, item) in items.into_iter().enumerate() {
            let item_path = format!("{path}[{index}]");
            self.record(&item_path, item);
            match &item.value {
                Raw::Null => entries.push((item_path, Parent::Zero(item))),
                Raw::Map(fields) => {
                    self.unknown_keys(fields, &item_path, known);
                    entries.push((item_path, Parent::Map(fields)));
                }
                Raw::Bool(_)
                | Raw::Int(_)
                | Raw::Wide(_)
                | Raw::Float(_)
                | Raw::Text(_)
                | Raw::List(_) => {
                    let message = format!("expected a map, got {}", item.value.kind());
                    self.problem(&item_path, item, message);
                }
            }
        }
        entries
    }
}

fn joined(prefix: &str, name: &str) -> String {
    if prefix.is_empty() {
        name.to_owned()
    } else {
        format!("{prefix}.{name}")
    }
}
