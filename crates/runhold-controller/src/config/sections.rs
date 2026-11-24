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

//! The sections of the controller's configuration (`internal/config/types.go`), one type per Go
//! type, each field named as its key. A value Go keeps as free text stays text; a closed set the
//! loader refuses anything outside of is an enum.

use std::collections::BTreeMap;
use std::fmt;
use std::path::PathBuf;

use jiff::SignedDuration;

use super::prefix::IpPrefix;

mod maintenance;

pub use maintenance::{
    DigestRefresh, DigestRefreshNotify, ImageScan, ImageScanNotify, Maintenance, Prune,
    PruneNotify, PrunePolicy, PruneTargets, TargetSelector, Targets,
};

/// `server.*`.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Server {
    /// The listen address, such as `:8080`.
    pub addr: String,
    /// The shutdown budget, in seconds.
    pub shutdown_timeout: i64,
    /// The CIDR networks of the reverse proxies in front of the controller. Only a peer inside
    /// one of them is believed about who the client is (`X-Forwarded-For`) or, in reverse-proxy
    /// mode, who the user is. Empty means no peer is trusted.
    pub trusted_proxies: Vec<String>,
}

impl Server {
    /// [`Server::trusted_proxies`] parsed. The loader has refused an invalid entry; one that
    /// reaches here anyway (a configuration built by hand) is dropped, so it is not trusted.
    #[must_use]
    pub fn trusted_proxy_prefixes(&self) -> Vec<IpPrefix> {
        self.trusted_proxies
            .iter()
            .filter_map(|cidr| IpPrefix::parse(cidr).ok())
            .collect()
    }
}

/// `db.*`.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Db {
    /// The SQLite file.
    pub path: PathBuf,
}

/// `auth.mode`. There is no default: an empty or unknown mode is refused at load, so a controller
/// never starts unauthenticated by omission.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum AuthMode {
    /// `none`: every request is an anonymous admin. For local development only.
    None,
    /// `reverse_proxy`: a header set by a trusted proxy names the user.
    ReverseProxy,
    /// `local_admin`: HTTP Basic against a bcrypt password file.
    LocalAdmin,
    /// `api_tokens`: Bearer tokens read from files.
    ApiTokens,
}

impl AuthMode {
    /// The mode `text` names, exactly as written.
    #[must_use]
    pub fn parse(text: &str) -> Option<Self> {
        match text {
            "none" => Some(Self::None),
            "reverse_proxy" => Some(Self::ReverseProxy),
            "local_admin" => Some(Self::LocalAdmin),
            "api_tokens" => Some(Self::ApiTokens),
            _ => None,
        }
    }

    /// The configuration value.
    #[must_use]
    pub const fn as_str(self) -> &'static str {
        match self {
            Self::None => "none",
            Self::ReverseProxy => "reverse_proxy",
            Self::LocalAdmin => "local_admin",
            Self::ApiTokens => "api_tokens",
        }
    }
}

/// `auth.*`.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Auth {
    /// The authentication mode.
    pub mode: AuthMode,
    /// The enrollment token agents present. Never logged.
    pub bootstrap_token: Secret,
    /// The reverse-proxy mode's settings.
    pub reverse_proxy: ReverseProxy,
    /// The local-admin mode's settings.
    pub local_admin: LocalAdmin,
    /// The API-token mode's tokens.
    pub api_tokens: Vec<ApiToken>,
}

/// `auth.reverse_proxy.*`.
#[derive(Debug, Clone, PartialEq, Eq, Default)]
pub struct ReverseProxy {
    /// The header that carries the user name; empty means the consumer's default,
    /// `X-Forwarded-User`.
    pub trusted_header_user: String,
    /// Actor names to roles (`viewer` or `admin`, checked in this mode only), keys as written.
    pub role_map: BTreeMap<String, String>,
}

/// `auth.local_admin.*`.
#[derive(Debug, Clone, PartialEq, Eq, Default)]
pub struct LocalAdmin {
    /// The file holding the bcrypt hash.
    pub password_file: PathBuf,
}

/// One `auth.api_tokens` entry.
#[derive(Debug, Clone, PartialEq, Eq, Default)]
pub struct ApiToken {
    /// The token's name, for the audit log.
    pub name: String,
    /// `viewer` or `admin`, checked in the API-token mode only.
    pub role: String,
    /// The file holding the token.
    pub token_file: PathBuf,
}

/// `image.update_policy`; unset is the built-in default.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum UpdatePolicy {
    /// `digest-refresh`.
    DigestRefresh,
    /// `monitor-only`.
    MonitorOnly,
    /// `disabled`.
    Disabled,
}

impl UpdatePolicy {
    /// The configuration value.
    #[must_use]
    pub const fn as_str(self) -> &'static str {
        match self {
            Self::DigestRefresh => "digest-refresh",
            Self::MonitorOnly => "monitor-only",
            Self::Disabled => "disabled",
        }
    }
}

/// `image.release_check`; unset behaves as semver but is reported as the built-in default rather
/// than as configuration.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum ReleaseCheck {
    /// `semver`.
    Semver,
    /// `off`.
    Off,
}

/// `image.*`.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Image {
    /// The default for services without a `runhold.update` label; `None` when unset.
    pub update_policy: Option<UpdatePolicy>,
    /// The default release detection for targets without a `runhold.release-check` label;
    /// `None` when unset.
    pub release_check: Option<ReleaseCheck>,
    /// How long a repository's tag list is reused.
    pub release_check_interval: SignedDuration,
    /// The tag count past which a repository is recorded as check-failed rather than listed.
    pub release_tag_hard_limit: i64,
}

impl Image {
    /// The label fallbacks this section configures (`Engine.Defaults`): an unset value is the
    /// empty one, which reads as the built-in default.
    #[must_use]
    pub fn label_defaults(&self) -> runhold_protocol::labels::Defaults {
        use runhold_protocol::labels::{ReleaseCheckPolicy, UpdatePolicy as Label};
        runhold_protocol::labels::Defaults {
            update: match self.update_policy {
                Some(UpdatePolicy::DigestRefresh) => Label::DigestRefresh,
                Some(UpdatePolicy::MonitorOnly) => Label::MonitorOnly,
                Some(UpdatePolicy::Disabled) => Label::Disabled,
                None => Label::Unspecified,
            },
            release_check: match self.release_check {
                Some(ReleaseCheck::Semver) => ReleaseCheckPolicy::Semver,
                Some(ReleaseCheck::Off) => ReleaseCheckPolicy::Off,
                None => ReleaseCheckPolicy::from_text(""),
            },
        }
    }
}

/// `agents.*`: the controller's own liveness probe of each agent session.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Agents {
    /// How often each session is probed.
    pub ping_interval: SignedDuration,
    /// How long one probe waits for its pong.
    pub ping_timeout: SignedDuration,
}

/// `telemetry.*`.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Telemetry {
    /// The disk-pressure ladder.
    pub disk: TelemetryDisk,
    /// How long an observed restart stays a problem.
    pub container: TelemetryContainer,
}

/// `telemetry.disk.*`, percentages of the Docker data root's filesystem.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct TelemetryDisk {
    /// The used percentage from which a node is under pressure, as a warning.
    pub warn_used_percent: i64,
    /// The used percentage from which it is a danger; strictly above the warning.
    pub critical_used_percent: i64,
    /// How old a stored reading may be and still count as current.
    pub stale_after: SignedDuration,
}

/// `telemetry.container.*`.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct TelemetryContainer {
    /// How recently a restart counter must have grown for the container to be restarting.
    pub restart_recent_window: SignedDuration,
}

/// `terminal.*`. `require_reauth` and `record_metadata` are accepted and not enforced; setting
/// either is a warning.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Terminal {
    /// Whether terminal sessions may be opened.
    pub enabled: bool,
    /// The shells tried in order.
    pub default_shells: Vec<String>,
    /// The idle bound; zero disables it.
    pub max_idle: SignedDuration,
    /// The lifetime bound; zero disables it.
    pub max_session_lifetime: SignedDuration,
    /// Live sessions across the controller.
    pub max_sessions: i64,
    /// Live sessions for one identity.
    pub max_sessions_per_owner: i64,
    /// Live sessions on one node.
    pub max_sessions_per_agent: i64,
    /// Accepted, not enforced.
    pub require_reauth: bool,
    /// Accepted, not enforced.
    pub record_metadata: bool,
}

/// `inventory.*`.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Inventory {
    /// How long a kind's coverage row may age before that kind is not fresh; zero is refused.
    pub completeness_stale_after: SignedDuration,
}

/// `resources.*`.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Resources {
    /// How long a volume must have been observed, and gone unused, to be a reclaim candidate.
    pub reclaim_candidate_after: SignedDuration,
}

/// `events.*`, `tasks.*` and `service_update_history.*`: an append-only table's sweep.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub struct Retention {
    /// How long a row is kept.
    pub retention: SignedDuration,
    /// How often the sweep runs.
    pub prune_interval: SignedDuration,
}

/// `metrics.*`.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Metrics {
    /// The Prometheus endpoint.
    pub prometheus: Prometheus,
}

/// `metrics.prometheus.*`. Unauthenticated once enabled, so off by default.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Prometheus {
    /// Whether the endpoint is mounted.
    pub enabled: bool,
    /// Where it is mounted.
    pub path: String,
}

/// `notifications.channels.email.*`.
#[derive(Debug, Clone, PartialEq, Eq, Default)]
pub struct Email {
    /// Whether the channel delivers.
    pub enabled: bool,
    /// The SMTP server.
    pub smtp_host: String,
    /// Its port.
    pub smtp_port: i64,
    /// The sender address.
    pub from: String,
    /// The recipients.
    pub to: Vec<String>,
    /// The file holding the SMTP password.
    pub password_file: PathBuf,
    /// `allow_plaintext`: deliver to a server that offers no STARTTLS, in plain text, for a relay
    /// on a trusted network. Off by default, so such a server is refused (difference 35). Go has
    /// no such key and ignores it.
    pub allow_plaintext: bool,
}

/// `notifications.channels.webhook.*` and `notifications.channels.gotify.*`.
#[derive(Debug, Clone, PartialEq, Eq, Default)]
pub struct TokenChannel {
    /// Whether the channel delivers.
    pub enabled: bool,
    /// The endpoint.
    pub url: String,
    /// The file holding the bearer token.
    pub token_file: PathBuf,
}

/// `notifications.channels.apprise.*`.
#[derive(Debug, Clone, PartialEq, Eq, Default)]
pub struct Apprise {
    /// Whether the channel delivers.
    pub enabled: bool,
    /// The Apprise API endpoint.
    pub url: String,
}

/// `notifications.channels.*`.
#[derive(Debug, Clone, PartialEq, Eq, Default)]
pub struct Channels {
    /// SMTP.
    pub email: Email,
    /// The generic webhook.
    pub webhook: TokenChannel,
    /// Gotify.
    pub gotify: TokenChannel,
    /// Apprise.
    pub apprise: Apprise,
}

/// `notifications.routes[].match.*`; an empty field matches anything.
#[derive(Debug, Clone, PartialEq, Eq, Default)]
pub struct RouteMatch {
    /// A canonical event name.
    pub event: String,
    /// `info`, `warning` or `critical`.
    pub severity: String,
    /// A resource type.
    pub resource_type: String,
}

/// One `notifications.routes` entry.
#[derive(Debug, Clone, PartialEq, Eq, Default)]
pub struct Route {
    /// `match`: which notifications the route applies to.
    pub matcher: RouteMatch,
    /// The channels (`email`, `webhook`, `gotify`, `apprise` or `ui-only`); empty suppresses
    /// delivery.
    pub send_to: Vec<String>,
}

/// `notifications.*`. A zero window disables it; the notification engine applies its own
/// defaults.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Notifications {
    /// The channels.
    pub channels: Channels,
    /// The routes.
    pub routes: Vec<Route>,
    /// The deduplication window.
    pub dedup_window: SignedDuration,
    /// The flap-suppression window.
    pub flap_suppression_window: SignedDuration,
    /// How long a dispatch record is kept.
    pub history_retention: SignedDuration,
    /// How often the history sweep runs.
    pub history_prune_interval: SignedDuration,
}

/// `audit.sinks[].type`.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum AuditSinkKind {
    /// `webhook`: an HTTP POST to `url`.
    Webhook,
    /// `syslog`: a remote syslog at `address`.
    Syslog,
}

/// One `audit.sinks` entry. A secret comes from `token_file`; an inline `token` is refused.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct AuditSink {
    /// `type`.
    pub kind: AuditSinkKind,
    /// The webhook's endpoint.
    pub url: String,
    /// The syslog endpoint, `udp://host:port` or `tcp://host:port`.
    pub address: String,
    /// The file holding the webhook's bearer token.
    pub token_file: PathBuf,
    /// Always refused when set. Never logged.
    pub token: Secret,
}

/// `audit.*`.
#[derive(Debug, Clone, PartialEq, Eq, Default)]
pub struct Audit {
    /// The external sinks.
    pub sinks: Vec<AuditSink>,
}

/// `registries[].auth.*`. Only file- and environment-backed credentials; an inline `password` is
/// refused by the registry store.
#[derive(Debug, Clone, PartialEq, Eq, Default)]
pub struct RegistryAuth {
    /// `type`: `file` or `env`, as written.
    pub kind: String,
    /// The file holding the user name.
    pub username_file: PathBuf,
    /// The file holding the password or token.
    pub password_file: PathBuf,
    /// The variable holding the user name.
    pub username_env: String,
    /// The variable holding the password or token.
    pub password_env: String,
    /// Always refused by the registry store. Never logged.
    pub password: Secret,
}

/// One `registries` entry.
#[derive(Debug, Clone, PartialEq, Eq, Default)]
pub struct Registry {
    /// The registry host, such as `ghcr.io`.
    pub host: String,
    /// Its credentials.
    pub auth: RegistryAuth,
}

/// A secret value: shown as its length only, so a `Debug` of the configuration cannot leak it.
#[derive(Clone, PartialEq, Eq, Default)]
pub struct Secret(String);

impl Secret {
    /// The secret.
    #[must_use]
    pub fn expose(&self) -> &str {
        &self.0
    }

    /// Whether none is set.
    #[must_use]
    pub const fn is_empty(&self) -> bool {
        self.0.is_empty()
    }
}

impl From<String> for Secret {
    fn from(secret: String) -> Self {
        Self(secret)
    }
}

impl fmt::Debug for Secret {
    fn fmt(&self, formatter: &mut fmt::Formatter<'_>) -> fmt::Result {
        write!(formatter, "Secret({} bytes)", self.0.len())
    }
}
