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

//! The one path-root policy: every path a project names is literal, relative, and resolves,
//! symlinks included, beneath `working_dir`.

use std::io;

use runhold_protocol::go_text::quote;

use super::gofs::{self, eval_symlinks, is_abs, join};
use super::{Error, Scanner, refuse};

impl Scanner<'_> {
    /// A value whose own shape decides whether it is a path at all: a volume source, which is
    /// either a bind path or the name of a named volume. A named volume is not a path and there is
    /// nothing to prove about it.
    pub(super) fn add_maybe_path(&mut self, raw: &str, what: &str) -> Result<(), Error> {
        reject_interpolation(raw, what)?;
        if !is_local_path(raw) {
            return Ok(());
        }
        self.add_path(raw, what)
    }

    /// A value that is a path by definition: an `env_file`, a `label_file`, a file-backed config or
    /// secret, an explicitly bind-typed volume source. `.env` names a path even though its shape
    /// looks like a bare word, so no shape test is applied here.
    pub(super) fn add_literal_path(&mut self, raw: &str, what: &str) -> Result<(), Error> {
        reject_interpolation(raw, what)?;
        self.add_path(raw, what)
    }

    /// A path Compose is explicitly told it may not find. Absent, there is nothing to prove:
    /// nothing reads it. Present, it is proven exactly like a required one.
    pub(super) fn add_optional_path(&mut self, raw: &str, what: &str) -> Result<(), Error> {
        reject_interpolation(raw, what)?;
        let root = self.root()?;
        if !is_abs(raw)
            && !raw.starts_with('~')
            && let Err(error) = std::fs::symlink_metadata(join(&root, raw))
            && error.kind() == io::ErrorKind::NotFound
        {
            return Ok(());
        }
        self.add_path(raw, what)
    }

    pub(super) fn add_path(&mut self, raw: &str, what: &str) -> Result<(), Error> {
        if raw.len() > self.limits.max_path_bytes {
            return Err(refuse(format!(
                "{what} exceeds the {} byte path limit",
                self.limits.max_path_bytes
            )));
        }
        if is_abs(raw) {
            return Err(refuse(format!(
                "{what} is absolute ({}); every project path must resolve beneath working_dir",
                quote(raw)
            )));
        }
        // `~` is expanded against the invoking user's home directory, which is a property of
        // whoever runs Compose rather than of the project: the agent and the operator need not
        // share one.
        if raw.starts_with('~') {
            return Err(refuse(format!(
                "{what} is home-relative ({}); every project path must resolve beneath working_dir",
                quote(raw)
            )));
        }
        let abs = self.resolve(raw)?;
        if self.seen.contains(&abs) {
            return Ok(());
        }
        if self.findings.paths.len() >= self.limits.max_paths {
            return Err(refuse(format!(
                "the project references more than {} paths",
                self.limits.max_paths
            )));
        }
        self.seen.insert(abs.clone());
        self.findings.paths.push(abs);
        Ok(())
    }

    /// Canonicalizes a project-relative path and proves it still lands beneath `working_dir`.
    ///
    /// Symlinks are resolved first, because `..` and a symlink escape a relative path equally
    /// well, and a path that resolves outside the project root is a path the agent and the daemon
    /// may not agree about, which is the whole thing this scan exists to prevent.
    pub(super) fn resolve(&self, rel: &str) -> Result<String, Error> {
        let root = self.root()?;
        let resolved = eval_symlinks(&join(&root, rel)).map_err(|error| {
            // A path that does not exist cannot be proven; a project that names one is not
            // refreshable.
            refuse(format!("{} cannot be resolved: {error}", quote(rel)))
        })?;
        let inside = gofs::rel(&root, &resolved);
        let escapes = inside
            .as_deref()
            .is_none_or(|inside| inside == ".." || inside.starts_with("../"));
        if escapes {
            return Err(refuse(format!(
                "{} resolves to {}, outside working_dir",
                quote(rel),
                quote(&resolved)
            )));
        }
        Ok(resolved)
    }

    /// `working_dir` with its own symlinks resolved, re-read on every use as Go does.
    fn root(&self) -> Result<String, Error> {
        eval_symlinks(&self.project.working_dir).map_err(|error| {
            refuse(format!(
                "working_dir {} cannot be resolved: {error}",
                quote(&self.project.working_dir)
            ))
        })
    }
}

/// Refuses an interpolated value. Interpolation is not resolved here: resolving it would mean
/// rendering the project, and a path this scanner cannot read literally is a path it cannot
/// prove.
pub(super) fn reject_interpolation(raw: &str, what: &str) -> Result<(), Error> {
    if raw.contains('$') {
        return Err(refuse(format!(
            "{what} is interpolated ({}), which this scanner does not resolve",
            quote(raw)
        )));
    }
    Ok(())
}

/// Whether a Compose value denotes a path on this machine rather than a named volume or another
/// Docker object.
///
/// The test is Compose's own: a named volume is a bare word with no separator in it, so anything
/// carrying one, or spelled `.`, `..`, or `~…`, is a path.
fn is_local_path(value: &str) -> bool {
    value == "." || value == ".." || value.starts_with('~') || value.contains('/')
}
