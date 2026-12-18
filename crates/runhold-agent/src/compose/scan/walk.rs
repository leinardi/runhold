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

//! Reading one config file and the structural walk over it: the byte, depth and node limits and
//! the outright rejections (anchors, aliases, merge keys, repeated keys).

use std::collections::HashSet;
use std::io::Read as _;

use runhold_protocol::go_text::quote;

use super::gofs::errno_text;
use super::yaml::{self, Kind, Node, Tag};
use super::{Error, Scanner, refuse};

impl Scanner<'_> {
    /// The file's one document, or `None` for a file with none.
    pub(super) fn read_document(&mut self, abs: &str, rel: &str) -> Result<Option<Node>, Error> {
        self.check_context()?;
        let unreadable = |op: &str, error: &std::io::Error| {
            refuse(format!(
                "config file {} cannot be read: {op} {abs}: {}",
                quote(rel),
                errno_text(error)
            ))
        };
        let file = std::fs::File::open(abs).map_err(|error| unreadable("open", &error))?;

        // One byte over the limit is read on purpose: it is how a file *at* the limit is told
        // apart from one that was truncated to it.
        let mut data = Vec::new();
        file.take(self.limits.max_bytes_per_file.saturating_add(1))
            .read_to_end(&mut data)
            .map_err(|error| unreadable("read", &error))?;
        let size = u64::try_from(data.len()).unwrap_or(u64::MAX);
        if size > self.limits.max_bytes_per_file {
            return Err(refuse(format!(
                "config file {} exceeds the {} byte limit",
                quote(rel),
                self.limits.max_bytes_per_file
            )));
        }
        self.total_bytes = self.total_bytes.saturating_add(size);
        if self.total_bytes > self.limits.max_bytes_aggregate {
            return Err(refuse(format!(
                "the project's config files exceed the {} byte aggregate limit",
                self.limits.max_bytes_aggregate
            )));
        }

        yaml::parse_within(&data, self.limits.max_depth.saturating_add(1), || {
            self.check_context()
        })?
        .map_err(|error| match error {
            yaml::YamlError::Syntax(problem) => refuse(format!(
                "config file {} is not valid YAML: {problem}",
                quote(rel)
            )),
            yaml::YamlError::Unsupported(reason) => {
                refuse(format!("config file {} {reason}", quote(rel)))
            }
        })
    }

    /// Enforces the structural limits and the outright rejections, in document order.
    ///
    /// Anchors, aliases and merge keys are refused anywhere in the document rather than in path
    /// positions only: an alias can carry a path into a position this scanner does not inspect,
    /// and partial rejection cannot bound how much an alias expands to.
    pub(super) fn walk(&mut self, root: &Node) -> Result<(), Error> {
        let mut pending: Vec<(&Node, usize)> = vec![(root, 0)];
        while let Some((node, depth)) = pending.pop() {
            self.check_context()?;
            if depth > self.limits.max_depth {
                return Err(refuse(format!(
                    "YAML nesting in {} exceeds the depth limit of {}",
                    quote(&self.file_rel),
                    self.limits.max_depth
                )));
            }
            self.file_nodes += 1;
            if self.file_nodes > self.limits.max_nodes_per_file {
                return Err(refuse(format!(
                    "config file {} exceeds the {} node limit",
                    quote(&self.file_rel),
                    self.limits.max_nodes_per_file
                )));
            }
            self.total_nodes += 1;
            if self.total_nodes > self.limits.max_nodes_aggregate {
                return Err(refuse(format!(
                    "the project's config files exceed the {} node aggregate limit",
                    self.limits.max_nodes_aggregate
                )));
            }
            if !node.anchor.is_empty() {
                return Err(refuse(format!(
                    "YAML anchors are not supported (&{})",
                    node.anchor
                )));
            }
            if node.kind == Kind::Alias {
                return Err(refuse("YAML aliases are not supported"));
            }
            if node.kind == Kind::Mapping {
                check_mapping(node)?;
            }
            // Reversed onto the stack, so children are visited first to last.
            pending.extend(node.content.iter().rev().map(|child| (child, depth + 1)));
        }
        Ok(())
    }
}

/// Rejects a merge key or a repeated key. Both make the effective value ambiguous, and a scanner
/// that guessed which one wins would be guessing about the file the daemon will read.
fn check_mapping(node: &Node) -> Result<(), Error> {
    let mut keys: HashSet<&str> = HashSet::with_capacity(node.content.len() / 2);
    for key in node.content.as_chunks::<2>().0.iter().map(|[key, _]| key) {
        if key.tag == Tag::Merge || key.value == "<<" {
            return Err(refuse("YAML merge keys are not supported"));
        }
        if !keys.insert(&key.value) {
            return Err(refuse(format!(
                "duplicate mapping key {}",
                quote(&key.value)
            )));
        }
    }
    Ok(())
}
