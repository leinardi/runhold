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

//! Go's `internal/composescan`: a Compose project's own files read to answer one question, which
//! local paths the project depends on, and whether it is a shape Runhold can refresh at all.
//!
//! It exists because the Compose CLI cannot answer it. `--hash`, `--services`, `--networks` and
//! `--volumes` say nothing about `include:`, `extends.file`, per-service `env_file`, file-backed
//! `configs:`/`secrets:`, or bind-mount sources, so a refresh that trusted the CLI alone would be
//! reading one set of files while the daemon read another.
//!
//! Everything here is bounded and fails closed. The input is an operator's file, but it is also a
//! file a compromised or merely careless repository can shape, so every limit refuses rather than
//! truncates: a scan that gave up halfway would report fewer paths than the project has, and a
//! missing path is exactly the one nobody proves the agent and the daemon agree on.
//!
//! It never renders the project. Files are read un-interpolated, so no environment value is ever
//! resolved, and no file's contents are logged, only the paths derived from them.
//!
//! [`scan`] reads files and blocks; an async caller runs it on `spawn_blocking`.

pub(crate) mod gofs;
mod inspect;
mod manifest;
mod paths;
mod walk;
mod yaml;

use std::collections::{BTreeMap, HashSet};
use std::fmt::{self, Write as _};
use std::time::Duration;

use runhold_docker::{CallContext, ContextError};
use runhold_protocol::go_text::quote;

pub use self::manifest::{
    Class, MANIFEST_SOURCE, Manifest, ManifestError, PinnedPlugin, load_manifest, parse_manifest,
};

/// Bounds on the whole scan. Every one of them refuses on breach; none truncates.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub struct Limits {
    pub max_files: usize,
    pub max_bytes_per_file: u64,
    pub max_bytes_aggregate: u64,
    pub max_depth: usize,
    pub max_nodes_per_file: usize,
    pub max_nodes_aggregate: usize,
    pub deadline: Duration,
    pub max_paths: usize,
    pub max_path_bytes: usize,
}

impl Limits {
    /// Go's `DefaultLimits()`: the values the milestone fixes. They are deliberately small: a
    /// Compose project that exceeds any of them is not a project this scanner can reason about
    /// within a bound, and "refuse with a reason" is the honest answer to that.
    pub const DEFAULT: Self = Self {
        max_files: 16,
        max_bytes_per_file: 1 << 20,
        max_bytes_aggregate: 4 << 20,
        max_depth: 32,
        max_nodes_per_file: 20_000,
        max_nodes_aggregate: 100_000,
        deadline: Duration::from_secs(2),
        max_paths: 256,
        max_path_bytes: 4096,
    };
}

impl Default for Limits {
    fn default() -> Self {
        Self::DEFAULT
    }
}

/// What the agent's configuration says about one Compose project.
#[derive(Debug, Clone, Default, PartialEq, Eq)]
pub struct Project {
    /// Absolute; every other path here is relative to it.
    pub working_dir: String,
    pub config_files: Vec<String>,
    pub env_files: Vec<String>,
}

/// Go's `Result`: what a project's own files say about it.
#[derive(Debug, Clone, Default, PartialEq, Eq)]
pub struct Findings {
    /// Every local path the project depends on, absolute and canonical, sorted. The configured
    /// config and env files are included: they are paths the daemon reads too.
    pub paths: Vec<String>,
    /// The service names seen, sorted.
    pub services: Vec<String>,
    /// The single image reference each service names. A service that named more than one image
    /// source would have been refused, so this is one entry per service or none.
    pub images: BTreeMap<String, String>,
    /// A declared model key to the real Docker name the project expects to find, for networks
    /// declared `external: true`.
    ///
    /// Compose does not create these and does not stamp its own labels on them, so nothing may
    /// prove one exists by looking for a Compose label. The name is the identity, which is exactly
    /// what Compose itself matches on, and an external resource that is absent makes `up` fail
    /// rather than create anything.
    pub external_networks: BTreeMap<String, String>,
    /// The same for volumes declared `external: true`.
    pub external_volumes: BTreeMap<String, String>,
}

/// Go's `ErrRefused` text: the class of every refusal.
pub const REFUSED: &str = "compose project refused";

/// Why a scan gave no [`Findings`].
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum Error {
    /// Go's `ErrRefused`: the project is a shape this scanner does not support, or breaches a
    /// limit. It is never "scan failed, try again": the answer will not change. The reason is the
    /// text after `compose project refused: `.
    Refused(String),
    /// The caller's context ended mid-scan (an agent shutting down): transient, never a refusal,
    /// so the caller does not record it as the project's permanent reason.
    Interrupted(ContextError),
}

impl Error {
    /// Go's `errors.Is(err, ErrRefused)`.
    #[must_use]
    pub const fn is_refused(&self) -> bool {
        matches!(self, Self::Refused(_))
    }
}

impl fmt::Display for Error {
    fn fmt(&self, formatter: &mut fmt::Formatter<'_>) -> fmt::Result {
        match self {
            Self::Refused(reason) => write!(formatter, "{REFUSED}: {reason}"),
            Self::Interrupted(cause) => write!(formatter, "compose scan interrupted: {cause}"),
        }
    }
}

impl std::error::Error for Error {}

/// Go's `refuse`: a refusal with this reason.
fn refuse(reason: impl Into<String>) -> Error {
    Error::Refused(reason.into())
}

/// Reads the project's configured files and returns the paths it depends on.
///
/// A refusal is a decision, not a failure: the caller reports it as the reason Compose refresh is
/// unavailable for that project, and refresh stays unavailable until the project changes.
///
/// # Errors
///
/// [`Error::Refused`] for every unsupported shape and every breached limit, the deadline
/// included; [`Error::Interrupted`] when `cx` ends first.
pub fn scan(cx: &CallContext, project: &Project, limits: &Limits) -> Result<Findings, Error> {
    if !gofs::is_abs(&project.working_dir) {
        return Err(refuse(format!(
            "working_dir {} is not absolute",
            quote(&project.working_dir)
        )));
    }
    if project.config_files.is_empty() {
        return Err(refuse("the project names no config files"));
    }
    if project.config_files.len() > limits.max_files {
        return Err(refuse(format!(
            "{} config files exceeds the limit of {}",
            project.config_files.len(),
            limits.max_files
        )));
    }

    let deadline = cx.with_timeout(limits.deadline);
    let mut scanner = Scanner {
        project,
        limits,
        parent: cx,
        deadline: &deadline,
        findings: Findings::default(),
        seen: HashSet::new(),
        seen_services: HashSet::new(),
        total_bytes: 0,
        total_nodes: 0,
        file_nodes: 0,
        file_rel: String::new(),
    };

    // The configured files themselves are paths the daemon reads, so they are proven like any
    // other. env_files are configuration, not discovery: they are added before scanning so a
    // project whose files list is already at the path limit fails on the limit, not silently.
    for rel in project.config_files.iter().chain(&project.env_files) {
        scanner.add_path(rel, &format!("configured file {}", quote(rel)))?;
    }
    for rel in &project.config_files {
        scanner.scan_file(rel)?;
    }

    // Every accepted service must resolve to exactly one image, and that is a property of the
    // merged project rather than of any one file: an override file routinely redeclares a service
    // to change its environment and names no image, which is not the same as the project naming
    // none. `image` is the only key that produces one (`build`, `extends` and `provider` are
    // refused), so a service still without one here is a service whose image nothing downstream
    // could name, bind a dispatch to, or verify afterwards. Where two files both name one, the
    // later file wins, which is Compose's own override order.
    let mut findings = scanner.findings;
    if let Some(name) = findings
        .services
        .iter()
        .find(|name| !findings.images.contains_key(*name))
    {
        return Err(refuse(format!("service {} names no image", quote(name))));
    }
    findings.paths.sort_unstable();
    findings.services.sort_unstable();
    Ok(findings)
}

struct Scanner<'scan> {
    project: &'scan Project,
    limits: &'scan Limits,
    /// The caller's context, kept apart from the deadline-bearing one so that a caller going away
    /// is reported as the transient thing it is rather than as a refusal.
    parent: &'scan CallContext,
    deadline: &'scan CallContext,
    findings: Findings,
    seen: HashSet<String>,
    /// Dedupes names across config files: a service redeclared by an override is one service.
    seen_services: HashSet<String>,
    total_bytes: u64,
    total_nodes: usize,
    /// Reset per file: the per-file and aggregate node limits are separate bounds, and a single
    /// file at the aggregate limit is a different problem from sixteen that add up to it.
    file_nodes: usize,
    /// The file being walked, so a structural refusal can name it.
    file_rel: String,
}

impl Scanner<'_> {
    /// Separates the two ways a scan can run out of context.
    ///
    /// The derived deadline is a property of the project (it is too big to reason about within a
    /// bound), and refusing it is a decision that will not change. The caller's own context going
    /// away is not about the project at all, and reporting it as a refusal would have the caller
    /// record a shutdown as the project's permanent reason for being unrefreshable.
    fn check_context(&self) -> Result<(), Error> {
        if let Some(cause) = self.parent.err() {
            return Err(Error::Interrupted(cause));
        }
        if self.deadline.err().is_some() {
            return Err(refuse(format!(
                "scan deadline exceeded after {}",
                go_duration(self.limits.deadline)
            )));
        }
        Ok(())
    }

    fn scan_file(&mut self, rel: &str) -> Result<(), Error> {
        let abs = self.resolve(rel)?;
        let Some(doc) = self.read_document(&abs, rel)? else {
            // A file that parsed to nothing at all is a legitimate (if odd) Compose file rather
            // than a refusal: it contributes no services and no paths.
            return Ok(());
        };
        self.file_nodes = 0;
        rel.clone_into(&mut self.file_rel);
        self.walk(&doc)?;
        self.inspect_top_level(&doc, rel)
    }
}

/// Go's `time.Duration.String` (`2s`, `1ns`, `1.5ms`), for the deadline refusal.
fn go_duration(duration: Duration) -> String {
    let nanos = duration.as_nanos();
    if nanos == 0 {
        return "0s".to_owned();
    }
    let mut text = String::new();
    if nanos < 1_000_000_000 {
        let (precision, unit) = match nanos {
            0..1_000 => (0, "ns"),
            1_000..1_000_000 => (3, "\u{b5}s"),
            _ => (6, "ms"),
        };
        let (fraction, whole) = go_fraction(nanos, precision);
        let _ = write!(text, "{whole}{fraction}{unit}");
        return text;
    }
    let (fraction, seconds) = go_fraction(nanos, 9);
    let minutes = seconds / 60;
    let hours = minutes / 60;
    if hours > 0 {
        let _ = write!(text, "{hours}h");
    }
    if minutes > 0 {
        let _ = write!(text, "{}m", minutes % 60);
    }
    let _ = write!(text, "{}{fraction}s", seconds % 60);
    text
}

/// Go's `fmtFrac`: the last `precision` digits of `value` as a fraction without its trailing
/// zeros (empty when all are zero), and what is left of `value`.
fn go_fraction(value: u128, precision: u32) -> (String, u128) {
    let divisor = 10_u128.pow(precision);
    let digits = value % divisor;
    if digits == 0 {
        return (String::new(), value / divisor);
    }
    let width = usize::try_from(precision).unwrap_or_default();
    let written = format!("{digits:0width$}");
    (
        format!(".{}", written.trim_end_matches('0')),
        value / divisor,
    )
}

#[cfg(test)]
mod tests;
