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

//! The classification of every key of the pinned Compose plugin's schema.
//!
//! It is not consulted at scan time: the scanner's own `match` arms are what refuse and what
//! read. The manifest exists so that a plugin bump has somewhere to be reconciled against, and the
//! tests beside it are what tie the two together: every classification is checked against what
//! the scanner actually does, and every key the scanner acts on must appear here.

use std::collections::BTreeMap;
use std::fmt;

use runhold_protocol::go_text::quote;

use super::yaml::{self, Kind, Node, Tag};

/// The manifest this binary embeds, a copy of `internal/composescan/manifest.yaml` (a test holds
/// the two equal while the Go package ships).
pub const MANIFEST_SOURCE: &str = include_str!("manifest.yaml");

/// What the scanner does about one key of the pinned plugin's schema.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash, PartialOrd, Ord)]
pub enum Class {
    /// The scanner reads the key: it carries an image reference or a local path.
    Accept,
    /// The key's presence refuses the project.
    Deny,
    /// The scanner ignores the key, and ignoring it is safe.
    Inert,
}

impl Class {
    /// The manifest's spelling.
    #[must_use]
    pub const fn as_str(self) -> &'static str {
        match self {
            Self::Accept => "accept",
            Self::Deny => "deny",
            Self::Inert => "inert",
        }
    }

    fn parse(text: &str) -> Option<Self> {
        [Self::Accept, Self::Deny, Self::Inert]
            .into_iter()
            .find(|class| class.as_str() == text)
    }
}

/// The Compose plugin build the manifest classifies. "Outside the allowlist" is defined against
/// this exact artifact rather than an abstract schema, because the Compose Spec carries no
/// meaningful version key for a project file to be asserted against.
#[derive(Debug, Clone, Default, PartialEq, Eq)]
pub struct PinnedPlugin {
    pub version: String,
    pub image: String,
    pub digest: String,
}

/// The classification of every key of the pinned plugin's schema.
#[derive(Debug, Clone, Default, PartialEq, Eq)]
pub struct Manifest {
    pub plugin: PinnedPlugin,
    pub top_level: BTreeMap<String, Class>,
    pub service: BTreeMap<String, Class>,
}

/// Why a manifest could not be read.
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum ManifestError {
    /// The bytes are not a manifest: yaml.v3's syntax or `unmarshal errors` text.
    Parse(String),
    /// Go's `ErrManifest`: a key whose class is none of the three. A programming error rather
    /// than an operator's: the file ships inside the binary.
    UnknownClass {
        scope: &'static str,
        key: String,
        class: String,
    },
}

impl fmt::Display for ManifestError {
    fn fmt(&self, formatter: &mut fmt::Formatter<'_>) -> fmt::Result {
        match self {
            Self::Parse(cause) => {
                write!(formatter, "parse compose classification manifest: {cause}")
            }
            Self::UnknownClass { scope, key, class } => write!(
                formatter,
                "compose classification manifest: {scope}.{key} has unknown class {}",
                quote(class)
            ),
        }
    }
}

impl std::error::Error for ManifestError {}

/// Parses the embedded classification manifest.
///
/// # Errors
///
/// As [`parse_manifest`]; the shipped file is tested to parse.
pub fn load_manifest() -> Result<Manifest, ManifestError> {
    parse_manifest(MANIFEST_SOURCE.as_bytes())
}

/// Reads a classification manifest from bytes.
///
/// Separate from [`load_manifest`] so the validation can be exercised against a manifest that
/// breaks it: testing it through the embedded file alone would only ever assert that the file we
/// ship is well-formed, which says nothing about what happens to one that is not.
///
/// # Errors
///
/// [`ManifestError::Parse`] for bytes that are not a manifest, [`ManifestError::UnknownClass`]
/// for a class that is none of the three.
pub fn parse_manifest(source: &[u8]) -> Result<Manifest, ManifestError> {
    let root =
        yaml::parse(source, usize::MAX).map_err(|error| ManifestError::Parse(error.to_string()))?;
    let mut decoder = Decoder::default();
    let mut raw = RawManifest::default();
    if let Some(root) = &root {
        decoder.manifest(root, &mut raw);
    }
    if !decoder.errors.is_empty() {
        return Err(ManifestError::Parse(format!(
            "yaml: unmarshal errors:\n  {}",
            decoder.errors.join("\n  ")
        )));
    }

    let mut manifest = Manifest {
        plugin: raw.plugin,
        ..Manifest::default()
    };
    for (scope, keys, into) in [
        ("topLevel", raw.top_level, &mut manifest.top_level),
        ("service", raw.service, &mut manifest.service),
    ] {
        for (key, class) in keys {
            let Some(parsed) = Class::parse(&class) else {
                return Err(ManifestError::UnknownClass { scope, key, class });
            };
            into.insert(key, parsed);
        }
    }
    Ok(manifest)
}

/// The manifest as yaml.v3 decodes it, before the classes are checked.
#[derive(Default)]
struct RawManifest {
    plugin: PinnedPlugin,
    top_level: BTreeMap<String, String>,
    service: BTreeMap<String, String>,
}

/// yaml.v3's decode of the manifest's shape: a type error is collected and decoding goes on, a
/// repeated key fails its mapping, and an unknown field is ignored.
#[derive(Default)]
struct Decoder {
    errors: Vec<String>,
}

impl Decoder {
    fn manifest(&mut self, node: &Node, out: &mut RawManifest) {
        for (key, value) in self.fields(node, "composescan.Manifest") {
            match key {
                "plugin" => self.plugin(value, &mut out.plugin),
                "topLevel" => self.classes(value, &mut out.top_level),
                "service" => self.classes(value, &mut out.service),
                _ => {}
            }
        }
    }

    fn plugin(&mut self, node: &Node, out: &mut PinnedPlugin) {
        for (key, value) in self.fields(node, "composescan.PinnedPlugin") {
            let field = match key {
                "version" => &mut out.version,
                "image" => &mut out.image,
                "digest" => &mut out.digest,
                _ => continue,
            };
            if let Some(text) = self.string(value, "string") {
                *field = text;
            }
        }
    }

    fn classes(&mut self, node: &Node, out: &mut BTreeMap<String, String>) {
        for (key, value) in self.fields(node, "map[string]composescan.Class") {
            if let Some(class) = self.string(value, "composescan.Class") {
                out.insert(key.to_owned(), class);
            }
        }
    }

    /// A mapping's entries in order, or none (with yaml.v3's error) for a node that is not a
    /// mapping or that repeats a key. A null decodes to nothing.
    fn fields<'node>(&mut self, node: &'node Node, into: &str) -> Vec<(&'node str, &'node Node)> {
        if node.kind == Kind::Scalar && node.tag == Tag::Null {
            return Vec::new();
        }
        if node.kind != Kind::Mapping {
            self.type_error(node, into);
            return Vec::new();
        }
        let keys: Vec<&Node> = node.content.iter().step_by(2).collect();
        let before = self.errors.len();
        for (index, first) in keys.iter().enumerate() {
            for later in keys.iter().skip(index + 1) {
                if first.kind == later.kind && first.value == later.value {
                    self.errors.push(format!(
                        "line {}: mapping key {} already defined at line {}",
                        later.line,
                        quote(&later.value),
                        first.line
                    ));
                }
            }
        }
        if self.errors.len() > before {
            return Vec::new();
        }
        node.content
            .as_chunks::<2>()
            .0
            .iter()
            .filter_map(|[key, value]| {
                if key.kind == Kind::Scalar {
                    return Some((key.value.as_str(), value));
                }
                self.type_error(key, "string");
                None
            })
            .collect()
    }

    /// A scalar's text; a null is the empty string, anything else a type error.
    fn string(&mut self, node: &Node, into: &str) -> Option<String> {
        match node.kind {
            Kind::Scalar if node.tag == Tag::Null => Some(String::new()),
            Kind::Scalar => Some(node.value.clone()),
            Kind::Sequence | Kind::Mapping | Kind::Alias => {
                self.type_error(node, into);
                None
            }
        }
    }

    /// yaml.v3's `terror`: `line N: cannot unmarshal <tag>[ `value`] into <type>`.
    fn type_error(&mut self, node: &Node, into: &str) {
        let tag = match (node.kind, node.tag) {
            (Kind::Sequence, _) => "!!seq",
            (Kind::Mapping, _) => "!!map",
            (_, Tag::Bool) => "!!bool",
            (_, Tag::Null) => "!!null",
            (_, Tag::Merge) => "!!merge",
            (_, Tag::Other) => "!!str",
        };
        let value = match node.kind {
            Kind::Sequence | Kind::Mapping => String::new(),
            Kind::Scalar | Kind::Alias if node.value.len() > 10 => {
                format!(" `{}...`", node.value.get(..7).unwrap_or(&node.value))
            }
            Kind::Scalar | Kind::Alias => format!(" `{}`", node.value),
        };
        self.errors.push(format!(
            "line {}: cannot unmarshal {tag}{value} into {into}",
            node.line
        ));
    }
}
