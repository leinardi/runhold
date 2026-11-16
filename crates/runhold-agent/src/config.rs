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

//! The agent's configuration (`internal/config/agent.go`): typed defaults, then the YAML file
//! given with `--config`, then the `RUNHOLD_*` environment, merged as koanf merges them, typed by
//! config-layer and validated with Go's rules.
//!
//! Where it differs from Go, on purpose: every problem is reported, each with its source
//! (difference 5); an unknown key or `RUNHOLD_*` variable is a problem (difference 13); scalars are
//! typed as written (difference 14); durations take config-layer's syntax (difference 3); and
//! `log.format` defaults to `text`, with `plain` a problem (difference 1, finding 15). A `null`
//! (or a key written without a value) is the type's zero value, as koanf's merge and
//! mapstructure leave it, and a `null` section zeroes every field below it.

mod decode;
mod validate;

#[cfg(test)]
mod conversion_tests;
#[cfg(test)]
mod tests;

use std::collections::BTreeMap;
use std::fmt;
use std::path::{Path, PathBuf};

use config_layer::yaml::{self, Booleans, MissingFile};
use config_layer::{Problem, Problems};
use jiff::SignedDuration;

/// The start of every environment variable the agent reads.
pub const ENV_PREFIX: &str = "RUNHOLD_";

/// `RUNHOLD_*` variables that are not configuration and are allowed (difference 13, finding 11).
/// The agent reads none of them; the controller reads this one, and a deployment may set it for
/// both.
const KNOWN_NON_CONFIG: &[&str] = &["RUNHOLD_DEBUG_ENDPOINTS"];

/// The agent's configuration, validated.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct AgentConfig {
    /// How to reach the controller.
    pub controller: Controller,
    /// What the agent samples about its own host.
    pub telemetry: Telemetry,
    /// The log output.
    pub log: Log,
    /// Where the agent keeps its enrollment state.
    pub data_dir: PathBuf,
    /// The Compose projects this agent may refresh, keyed by an operator-chosen name. Empty by
    /// default: Compose refresh is opt-in, per project.
    pub compose_projects: BTreeMap<String, ComposeProject>,
}

/// `controller.*`.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Controller {
    /// The controller's base URL, `ws://` or `wss://` (or `http(s)://`).
    pub url: String,
    /// The single-use enrollment token. Never logged.
    pub bootstrap_token: BootstrapToken,
    /// How often the agent pushes a heartbeat.
    pub heartbeat_interval: SignedDuration,
    /// TLS options for the controller connection.
    pub tls: Tls,
}

/// `controller.tls.*`.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Tls {
    /// A PEM file of CA certificates that replaces the system roots, when set.
    pub ca_file: PathBuf,
    /// Accept any certificate; ignored, with a warning, when `ca_file` is set.
    pub skip_verify: bool,
}

/// `telemetry.*`.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Telemetry {
    /// How often the host's disk is sampled; zero disables sampling.
    pub disk_interval: SignedDuration,
    /// How long a measured volume figure is reused; zero disables the engine's estimate.
    pub volume_interval: SignedDuration,
}

/// `log.*`.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub struct Log {
    /// The line format.
    pub format: LogFormat,
    /// The least severe level written.
    pub level: LogLevel,
    /// Whether a line carries its time.
    pub include_time: bool,
}

/// `log.format`: Go's `json` and `text`, matched in any case. Go's `plain` is a problem
/// (difference 1); any other value is `text`, as Go's `newHandler` reads it.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum LogFormat {
    /// tracing-setup's text lines.
    Text,
    /// tracing-setup's flat JSON.
    Json,
}

/// `log.level`: Go's `parseLevel`, matched in any case: `warning` is `warn`, `fatal` and `panic`
/// are `error`, and any other value is `info`.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum LogLevel {
    /// `debug`.
    Debug,
    /// `info`, and anything unknown.
    Info,
    /// `warn` or `warning`.
    Warn,
    /// `error`, `fatal` or `panic`.
    Error,
}

impl LogFormat {
    /// Go's reading of `text`, in any case: `json`, `text` or anything else as text; `None` for
    /// `plain`, which the Rust agent does not have (difference 1).
    #[must_use]
    pub fn parse(text: &str) -> Option<Self> {
        match text.to_lowercase().as_str() {
            "json" => Some(Self::Json),
            "plain" => None,
            _ => Some(Self::Text),
        }
    }
}

impl LogLevel {
    /// Go's `parseLevel`: any case, `warning` for `warn`, `fatal` and `panic` for `error`, and
    /// `info` for anything else.
    #[must_use]
    pub fn parse(text: &str) -> Self {
        match text.to_lowercase().as_str() {
            "debug" => Self::Debug,
            "warn" | "warning" => Self::Warn,
            "error" | "fatal" | "panic" => Self::Error,
            _ => Self::Info,
        }
    }
}

/// One `compose_projects` entry.
#[derive(Debug, Clone, PartialEq, Eq, Default)]
pub struct ComposeProject {
    /// The Compose project name, matched against `com.docker.compose.project`.
    pub project_name: String,
    /// The absolute directory Compose runs in.
    pub working_dir: PathBuf,
    /// The project's Compose files, relative to `working_dir`.
    pub config_files: Vec<String>,
    /// The project's env files, relative to `working_dir`; never read.
    pub env_files: Vec<String>,
    /// The Compose profiles to activate.
    pub profiles: Vec<String>,
}

/// The enrollment token: shown as its length only, so a `Debug` of the configuration cannot leak
/// it.
#[derive(Clone, PartialEq, Eq, Default)]
pub struct BootstrapToken(String);

impl BootstrapToken {
    /// The token.
    #[must_use]
    pub fn expose(&self) -> &str {
        &self.0
    }

    /// Whether none is configured.
    #[must_use]
    pub const fn is_empty(&self) -> bool {
        self.0.is_empty()
    }
}

impl From<String> for BootstrapToken {
    fn from(token: String) -> Self {
        Self(token)
    }
}

impl fmt::Debug for BootstrapToken {
    fn fmt(&self, formatter: &mut fmt::Formatter<'_>) -> fmt::Result {
        write!(formatter, "BootstrapToken({} bytes)", self.0.len())
    }
}

impl Default for AgentConfig {
    /// Go's `defaultAgentConfigYAML`, but for `log.format` (`text`, finding 15).
    fn default() -> Self {
        Self {
            controller: Controller {
                url: "ws://localhost:8080".to_owned(),
                bootstrap_token: BootstrapToken::default(),
                heartbeat_interval: SignedDuration::from_secs(30),
                tls: Tls {
                    ca_file: PathBuf::new(),
                    skip_verify: false,
                },
            },
            telemetry: Telemetry {
                disk_interval: SignedDuration::from_secs(600),
                volume_interval: SignedDuration::from_secs(6 * 3600),
            },
            log: Log {
                format: LogFormat::Text,
                level: LogLevel::Info,
                include_time: true,
            },
            data_dir: PathBuf::from("/var/lib/runhold/agent"),
            compose_projects: BTreeMap::new(),
        }
    }
}

/// Why the configuration could not be loaded.
#[derive(Debug, thiserror::Error)]
#[non_exhaustive]
pub enum LoadError {
    /// The file given with `--config` is missing, unreadable or not valid YAML.
    #[error(transparent)]
    File(#[from] yaml::FileError),
    /// The file and the environment were read, and these keys are wrong.
    #[error("{}", problem_lines(.0))]
    Problems(Vec<Problem>),
}

fn problem_lines(problems: &[Problem]) -> String {
    let lines: Vec<String> = problems.iter().map(Problem::to_string).collect();
    format!("invalid configuration:\n  {}", lines.join("\n  "))
}

/// Loads the configuration from the defaults, the YAML file at `path` (if given, it must exist)
/// and `environment`, then validates it.
///
/// # Errors
///
/// [`LoadError::File`] for a file that cannot be read, [`LoadError::Problems`] with every problem
/// otherwise, sorted by key path.
pub fn load(
    path: Option<&Path>,
    environment: &[(String, String)],
) -> Result<AgentConfig, LoadError> {
    let (file, tree) = match path {
        Some(path) => (
            path.to_owned(),
            yaml::read_file(path, MissingFile::Refused, Booleans::GoYamlV3)?,
        ),
        None => (PathBuf::new(), config_layer::Map::new()),
    };
    from_tree(tree, &file, environment)
}

/// [`load`] after the file is read: `tree` is its content, `file` its path for the sources.
fn from_tree(
    mut tree: config_layer::Map,
    file: &Path,
    environment: &[(String, String)],
) -> Result<AgentConfig, LoadError> {
    let mut problems = Problems::new();
    let overlay = decode::overlay().overlay(environment.iter().map(|(name, value)| (name, value)));
    for var in overlay.unknown {
        if KNOWN_NON_CONFIG.contains(&var.name.as_str()) {
            continue;
        }
        problems.push(Problem::new(
            var.dotted(),
            config_layer::Source::Environment { variable: var.name },
            decode::RULE_UNKNOWN,
        ));
    }
    config_layer::merge(&mut tree, overlay.tree);
    let decoded = decode::decode(&tree, file, &mut problems);
    validate::validate(&decoded, &mut problems);
    if problems.is_empty() {
        Ok(decoded.config)
    } else {
        Err(LoadError::Problems(problems.into_sorted()))
    }
}
