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

//! The controller's configuration (`internal/config`): typed defaults, then the YAML file given
//! with `--config`, then the `RUNHOLD_*` environment, merged as koanf merges them, typed by
//! config-layer and validated with Go's rules.
//!
//! Where it differs from Go, on purpose: every problem is reported, each with its source
//! (difference 5); an unknown key or `RUNHOLD_*` variable is a problem (difference 13), but for a
//! variable a registry's `*_env` key names and `RUNHOLD_DEBUG_ENDPOINTS`; `RUNHOLD_PPROF_ADDR` is
//! one of them (difference 8); scalars are typed as written (difference 14); durations take
//! config-layer's syntax (difference 3); a schedule is five fields or an `@` alias (difference 4);
//! and `log.format` defaults to `text`, with `plain` a problem (difference 1, finding 15). A
//! `null` (or a key written without a value) is the type's zero value, as koanf's merge and
//! mapstructure leave it, and a `null` section zeroes every field below it. A mapping where a
//! list of sections is expected is that list's one item, as mapstructure's weak decode lifts it.
//!
//! The loader reads no secret: a `*_file` key holds a path, read by the subsystem that uses it
//! (through config-layer's `read_secret_file`), as Go's `Load` leaves them.

mod bytesize;
mod decode;
mod prefix;
mod sections;
pub(crate) mod validate;

#[cfg(test)]
mod conversion_tests;
#[cfg(test)]
mod delivery_tests;
#[cfg(test)]
mod section_tests;
#[cfg(test)]
mod tests;

use std::path::{Path, PathBuf};

use config_layer::yaml::{self, Booleans, MissingFile};
use config_layer::{Problem, Problems};
use jiff::SignedDuration;

pub use bytesize::{ByteSizeError, parse_byte_size};
pub use prefix::IpPrefix;
pub use sections::{
    Agents, ApiToken, Apprise, Audit, AuditSink, AuditSinkKind, Auth, AuthMode, Channels, Db,
    DigestRefresh, DigestRefreshNotify, Email, Image, ImageScan, ImageScanNotify, Inventory,
    LocalAdmin, Maintenance, Metrics, Notifications, Prometheus, Prune, PruneNotify, PrunePolicy,
    PruneTargets, Registry, RegistryAuth, ReleaseCheck, Resources, Retention, ReverseProxy, Route,
    RouteMatch, Secret, Server, TargetSelector, Targets, Telemetry, TelemetryContainer,
    TelemetryDisk, Terminal, TokenChannel, UpdatePolicy,
};

/// The start of every environment variable the controller reads.
pub const ENV_PREFIX: &str = "RUNHOLD_";

/// `RUNHOLD_*` variables that are not configuration and are allowed (difference 13, finding 11):
/// the test-only `/_debug/audit` gate.
const KNOWN_NON_CONFIG: &[&str] = &["RUNHOLD_DEBUG_ENDPOINTS"];

/// The controller's configuration, validated.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct ControllerConfig {
    /// The HTTP server.
    pub server: Server,
    /// The log output.
    pub log: Log,
    /// The database.
    pub db: Db,
    /// How callers authenticate.
    pub auth: Auth,
    /// Image-intelligence defaults.
    pub image: Image,
    /// Agent-session liveness.
    pub agents: Agents,
    /// The thresholds agent readings are judged against.
    pub telemetry: Telemetry,
    /// Browser terminal sessions.
    pub terminal: Terminal,
    /// Scheduled maintenance.
    pub maintenance: Maintenance,
    /// Inventory freshness.
    pub inventory: Inventory,
    /// Reclaim candidacy.
    pub resources: Resources,
    /// The persisted Docker events' retention.
    pub events: Retention,
    /// The finished Swarm tasks' retention.
    pub tasks: Retention,
    /// The rollout-state transitions' retention.
    pub service_update_history: Retention,
    /// Runhold's own metrics endpoint.
    pub metrics: Metrics,
    /// Notification channels and routing.
    pub notifications: Notifications,
    /// Audit export.
    pub audit: Audit,
    /// Private registry credentials.
    pub registries: Vec<Registry>,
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
    /// `plain`, which the Rust controller does not have (difference 1).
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

impl ControllerConfig {
    /// Configuration that loads and runs but is unlikely to be what an operator intended, in Go's
    /// words (`Config.Warnings`). None is severe enough to refuse to start, and the loader cannot
    /// log them itself: the logger is configured from the very configuration being loaded, so the
    /// caller logs these once logging is up.
    #[must_use]
    pub fn warnings(&self) -> Vec<String> {
        let mut warnings = Vec::new();
        let terminal = &self.terminal;
        if terminal.enabled
            && terminal.max_idle.is_zero()
            && terminal.max_session_lifetime.is_zero()
        {
            warnings.push(
                "terminal.max_idle and terminal.max_session_lifetime are both 0: terminal \
                 sessions are never expired by time and a detached session lives until its \
                 agent or the controller restarts, or terminal.max_sessions refuses new ones"
                    .to_owned(),
            );
        }
        if self.auth.mode == AuthMode::None {
            warnings.push(
                "auth.mode is none: authentication is disabled and every request is served as \
                 an anonymous admin; use it only for local development"
                    .to_owned(),
            );
        }
        // The effective values, not whether a key was written: both default to false, so a
        // configuration that never mentions them claims nothing.
        let unenforced: Vec<&str> = [
            (terminal.require_reauth, "terminal.require_reauth"),
            (terminal.record_metadata, "terminal.record_metadata"),
        ]
        .into_iter()
        .filter_map(|(set, key)| set.then_some(key))
        .collect();
        if terminal.enabled && !unenforced.is_empty() {
            let verb = if unenforced.len() > 1 { "are" } else { "is" };
            warnings.push(format!(
                "{} {verb} accepted but not enforced: the controller does not re-authenticate an \
                 operator before a terminal session, and records nothing about a session beyond \
                 the terminal audit events it always writes; do not count either as a control \
                 until the terminal security policy work lands (roadmap §16.8)",
                unenforced.join(" and ")
            ));
        }
        warnings
    }
}

impl Default for ControllerConfig {
    /// Go's `defaultConfigYAML`, but for `log.format` (`text`, finding 15) and `auth.mode`, which
    /// Go leaves empty and refuses: here it is `local_admin` with no password file, a mode that
    /// authenticates no one, so a configuration built without the loader fails closed.
    fn default() -> Self {
        let hours = |count: i64| SignedDuration::from_secs(count.saturating_mul(3600));
        let minutes = |count: i64| SignedDuration::from_secs(count.saturating_mul(60));
        let retention = Retention {
            retention: hours(168),
            prune_interval: hours(1),
        };
        Self {
            server: Server {
                addr: ":8080".to_owned(),
                shutdown_timeout: 30,
                trusted_proxies: Vec::new(),
            },
            log: Log {
                format: LogFormat::Text,
                level: LogLevel::Info,
                include_time: true,
            },
            db: Db {
                path: PathBuf::from("runhold.db"),
            },
            auth: Auth {
                mode: AuthMode::LocalAdmin,
                bootstrap_token: Secret::default(),
                reverse_proxy: ReverseProxy::default(),
                local_admin: LocalAdmin::default(),
                api_tokens: Vec::new(),
            },
            image: Image {
                update_policy: None,
                release_check: None,
                release_check_interval: hours(6),
                release_tag_hard_limit: 50_000,
            },
            agents: Agents {
                ping_interval: SignedDuration::from_secs(30),
                ping_timeout: SignedDuration::from_secs(10),
            },
            telemetry: Telemetry {
                disk: TelemetryDisk {
                    warn_used_percent: 85,
                    critical_used_percent: 95,
                    stale_after: minutes(30),
                },
                container: TelemetryContainer {
                    restart_recent_window: minutes(15),
                },
            },
            terminal: Terminal {
                enabled: true,
                default_shells: vec!["/bin/bash".to_owned(), "/bin/sh".to_owned()],
                max_idle: minutes(30),
                max_session_lifetime: hours(4),
                max_sessions: 32,
                max_sessions_per_owner: 8,
                max_sessions_per_agent: 8,
                require_reauth: false,
                record_metadata: false,
            },
            maintenance: Maintenance::default(),
            inventory: Inventory {
                completeness_stale_after: minutes(15),
            },
            resources: Resources {
                reclaim_candidate_after: hours(720),
            },
            events: retention,
            tasks: retention,
            service_update_history: retention,
            metrics: Metrics {
                prometheus: Prometheus {
                    enabled: false,
                    path: "/metrics".to_owned(),
                },
            },
            notifications: Notifications {
                channels: Channels::default(),
                routes: Vec::new(),
                dedup_window: minutes(15),
                flap_suppression_window: minutes(5),
                history_retention: hours(720),
                history_prune_interval: hours(1),
            },
            audit: Audit::default(),
            registries: Vec::new(),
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
) -> Result<ControllerConfig, LoadError> {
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
) -> Result<ControllerConfig, LoadError> {
    let mut problems = Problems::new();
    let overlay = decode::overlay().overlay(environment.iter().map(|(name, value)| (name, value)));
    config_layer::merge(&mut tree, overlay.tree);
    let mut decoded = decode::decode(&tree, file, &mut problems);
    // A variable a registry's `*_env` key names is the operator's secret, not configuration, and
    // so is allowed under the prefix; only the merged tree says which ones are named.
    let named = decoded.named_variables();
    for var in overlay.unknown {
        if KNOWN_NON_CONFIG.contains(&var.name.as_str()) || named.contains(&var.name) {
            continue;
        }
        problems.push(Problem::new(
            var.dotted(),
            config_layer::Source::Environment { variable: var.name },
            decode::RULE_UNKNOWN,
        ));
    }
    validate::validate(&mut decoded, &mut problems);
    if problems.is_empty() {
        Ok(decoded.config)
    } else {
        Err(LoadError::Problems(problems.into_sorted()))
    }
}
