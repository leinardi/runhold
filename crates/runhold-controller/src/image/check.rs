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

//! The image-check engine (`internal/imagecheck`): it resolves each tracked target's remote
//! digest per platform, derives its update state, persists one `image_checks` row per
//! (resolved reference, platform), reconciles the rows a target no longer runs, and, through
//! [`release`], answers whether a newer release of the running tag exists.
//!
//! A target is a Swarm service or a container ([`checkmodel::CheckTarget`]). Nothing here writes runtime
//! state or declared intent: a check reads a registry and writes the controller's own tables.

mod engine;
mod persist;
mod platform;
mod registry_warn;
pub mod release;
mod stale;
mod target;
#[cfg(test)]
pub(crate) mod testing;
#[cfg(test)]
mod tests;

use std::sync::Arc;
use std::time::Duration;

use clock::Clock;
use futures_util::future::BoxFuture;
use jiff::Timestamp;
use runhold_protocol::go_json::GoTime;
use runhold_protocol::image::Ref;
use runhold_protocol::labels::{Defaults, Policy, UpdatePolicy};
use runhold_protocol::platform::Platform;
use serde::{Serialize, Serializer};
use sqlx::SqlitePool;

pub use self::registry_warn::warn_unmatched_registry_hosts;
pub use self::release::{
    ReleaseCandidate, ReleaseEvent, ReleaseResult, ReleaseSummary, ReleaseTargetRef,
    release_exceeds_watermark,
};
pub use self::stale::{StaleImage, publish_stale_image_checks};
pub(crate) use self::target::is_backing;
pub use self::target::names_no_repository;
use super::checkmodel::{self, DecisionClass};
use super::registry::{self, Kind, RemoteDigest};
use crate::eventbus::Bus;
use crate::metrics::Recorder;

/// The platform a check falls back to when a target's own cannot be established.
const DEFAULT_PLATFORM_OS: &str = "linux";
/// See [`DEFAULT_PLATFORM_OS`].
const DEFAULT_PLATFORM_ARCH: &str = "amd64";
/// How many targets one sweep checks at once (`checkConcurrency`).
const CHECK_CONCURRENCY: usize = 4;

/// `linux/amd64`, the one row a policy-gated target records.
fn default_platform() -> String {
    format!("{DEFAULT_PLATFORM_OS}/{DEFAULT_PLATFORM_ARCH}")
}

/// What resolves a reference's digest for one platform (`registry.Client`).
pub trait Registry: Send + Sync + std::fmt::Debug {
    /// The current digest of `reference`'s tag for `platform` (`ResolveDigest`).
    fn resolve_digest<'call>(
        &'call self,
        reference: &'call Ref,
        platform: &'call Platform,
    ) -> BoxFuture<'call, Result<RemoteDigest, registry::Error>>;
}

/// What lists a repository's tags (`registry.TagLister`).
pub trait TagLister: Send + Sync + std::fmt::Debug {
    /// Every tag of the repository `reference` belongs to (`ListTags`).
    fn list_tags<'call>(
        &'call self,
        reference: &'call Ref,
    ) -> BoxFuture<'call, Result<Vec<String>, registry::Error>>;
}

impl Registry for registry::Client {
    fn resolve_digest<'call>(
        &'call self,
        reference: &'call Ref,
        platform: &'call Platform,
    ) -> BoxFuture<'call, Result<RemoteDigest, registry::Error>> {
        Box::pin(Self::resolve_digest(self, reference, platform))
    }
}

impl TagLister for registry::Client {
    fn list_tags<'call>(
        &'call self,
        reference: &'call Ref,
    ) -> BoxFuture<'call, Result<Vec<String>, registry::Error>> {
        Box::pin(Self::list_tags(self, reference))
    }
}

/// The outcome of checking one target's image (`imagecheck.Result`). Its JSON form is Go's
/// `json.Marshal` of the struct, field names as declared, which is what the
/// `image.check_completed` event carries to the browser stream.
#[derive(Debug, Clone, Default, PartialEq, Eq, Serialize)]
#[serde(rename_all = "PascalCase")]
pub struct CheckResult {
    /// The target's ID: a service's, or for a container its container's.
    #[serde(rename = "ServiceID")]
    pub service_id: String,
    /// The target's name.
    pub service_name: String,
    /// The reference the target declares.
    pub image_ref: String,
    /// The reference resolved against the registry, which an override can make another.
    pub resolved_ref: String,
    /// The platform the reported digest belongs to.
    pub platform: String,
    /// The update state; empty when none was derived.
    pub update_state: String,
    /// Where the update policy came from.
    pub policy_source: String,
    /// The operator-facing explanation.
    pub reason: String,
    /// The resolved digest.
    pub remote_digest: String,
    /// The index digest above it.
    pub index_digest: String,
    /// The classified failure, empty on success.
    pub failure_class: String,
    /// The failure's text.
    pub failure_detail: String,
    /// A successful resolution matched no credential; meaningless on a failed check.
    pub anonymous: bool,
    /// The registry-declared size; zero when not established.
    pub size_bytes: i64,
    /// When the check began.
    #[serde(serialize_with = "go_time")]
    pub checked_at: Timestamp,
    /// The policy decision; `None` is Go's empty `DecisionClass`.
    #[serde(serialize_with = "decision_text")]
    pub decision: Option<DecisionClass>,
}

fn go_time<S: Serializer>(at: &Timestamp, serializer: S) -> Result<S::Ok, S::Error> {
    GoTime::utc(*at).serialize(serializer)
}

#[expect(
    clippy::ref_option,
    clippy::trivially_copy_pass_by_ref,
    reason = "serde's serialize_with hands the field by reference"
)]
fn decision_text<S: Serializer>(
    decision: &Option<DecisionClass>,
    serializer: S,
) -> Result<S::Ok, S::Error> {
    serializer.serialize_str(decision.map_or("", DecisionClass::as_str))
}

impl CheckResult {
    /// The decision's wire text, empty when none.
    #[must_use]
    pub fn decision_text(&self) -> &'static str {
        self.decision.map_or("", DecisionClass::as_str)
    }
}

/// The aggregate of a [`Engine::check_all`] sweep (`Summary`).
#[derive(Debug, Clone, Default, PartialEq, Eq)]
pub struct Summary {
    /// Every target checked.
    pub checked: usize,
    /// Those current.
    pub current: usize,
    /// Those with an update available.
    pub update_available: usize,
    /// Those whose credential the registry refused.
    pub auth_failed: usize,
    /// Those digest- or semver-pinned.
    pub pinned: usize,
    /// Those on monitor.
    pub monitor: usize,
    /// Every result, in target order.
    pub results: Vec<CheckResult>,
}

/// One target's answer from [`Engine::check_targets`] (`TargetCheck`).
#[derive(Debug, Clone)]
pub struct TargetCheck {
    /// The result.
    pub result: CheckResult,
    /// The check's own failure; a registry error is an answer, recorded in `result`.
    pub error: Option<CheckError>,
}

/// Why a sweep's target has no answer.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum Unchecked {
    /// The shutdown began before its check started.
    NotStarted,
    /// The shutdown's cutoff ended its check before the registry answered.
    Cut,
}

/// What ends a sweep's checks at the controller's shutdown: `admission` keeps a check still
/// queued from starting, `cutoff` ends one already waiting on the registry.
#[derive(Debug, Clone, Copy)]
pub struct SweepStops<'stop> {
    /// Cancelled when the shutdown begins.
    pub admission: &'stop service_kit::tokio_util::sync::CancellationToken,
    /// Cancelled when the runs' in-flight time is over.
    pub cutoff: &'stop service_kit::tokio_util::sync::CancellationToken,
}

/// An infrastructure failure of a check (the `error` Go's checks return): never a registry
/// error, which is an answer recorded in the result.
#[derive(Debug, Clone, thiserror::Error)]
pub enum CheckError {
    /// The services could not be listed.
    #[error("list services: {0}")]
    ListServices(String),
    /// The target's reference does not parse.
    #[error("parse image ref {}: {source}", runhold_protocol::go_text::quote(.image_ref))]
    Parse {
        /// The reference.
        image_ref: String,
        /// Why.
        source: runhold_protocol::image::ParseError,
    },
}

/// The engine (`imagecheck.Engine`), with release detection ([`release`]) beside it.
pub struct Engine {
    db: SqlitePool,
    registry: Arc<dyn Registry>,
    bus: Option<Bus>,
    defaults: Defaults,
    clock: Arc<dyn Clock>,
    metrics: Arc<dyn Recorder>,
    tag_lister: Option<Arc<dyn TagLister>>,
    release_interval: Duration,
    #[cfg(test)]
    hooks: testing::Hooks,
}

impl std::fmt::Debug for Engine {
    fn fmt(&self, formatter: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        formatter
            .debug_struct("Engine")
            .field("defaults", &self.defaults)
            .field("release_interval", &self.release_interval)
            .finish_non_exhaustive()
    }
}

impl Engine {
    /// An engine over `db` resolving through `registry`, announcing on `bus`, with `defaults`
    /// for targets carrying no `runhold.*` policy label (`New`). Release detection answers
    /// nothing until [`Engine::set_tag_lister`] installs a lister.
    #[must_use]
    pub fn new(
        db: SqlitePool,
        registry: Arc<dyn Registry>,
        bus: Option<Bus>,
        defaults: Defaults,
        clock: Arc<dyn Clock>,
        metrics: Arc<dyn Recorder>,
    ) -> Self {
        Self {
            db,
            registry,
            bus,
            defaults,
            clock,
            metrics,
            tag_lister: None,
            release_interval: Duration::ZERO,
            #[cfg(test)]
            hooks: testing::Hooks::default(),
        }
    }

    /// Installs the tag lister release detection reads repositories with (`SetTagLister`); called
    /// during wiring, before the engine is shared.
    pub fn set_tag_lister(&mut self, lister: Arc<dyn TagLister>) {
        self.tag_lister = Some(lister);
    }

    /// Installs the tag-list TTL (`SetReleaseCheckInterval`); zero keeps the default.
    pub const fn set_release_check_interval(&mut self, interval: Duration) {
        self.release_interval = interval;
    }

    /// The controller-wide label defaults every policy is read with (`Defaults`).
    #[must_use]
    pub const fn defaults(&self) -> &Defaults {
        &self.defaults
    }

    fn now(&self) -> Timestamp {
        self.clock.now()
    }
}

/// The failure class of a registry error (`classifyFailure`).
pub(crate) const fn classify_failure(error: &registry::Error) -> &'static str {
    match error.kind() {
        Kind::NoCredential => checkmodel::FAILURE_CLASS_NO_CREDENTIAL,
        Kind::AuthFailed => checkmodel::FAILURE_CLASS_AUTH,
        Kind::Forbidden => checkmodel::FAILURE_CLASS_FORBIDDEN,
        Kind::NotFound => checkmodel::FAILURE_CLASS_NOT_FOUND,
        Kind::RateLimited => checkmodel::FAILURE_CLASS_RATE_LIMITED,
        Kind::Tls => checkmodel::FAILURE_CLASS_TLS,
        Kind::ManifestMismatch => checkmodel::FAILURE_CLASS_MANIFEST_MISMATCH,
        Kind::Transport | Kind::Other => checkmodel::FAILURE_CLASS_TRANSPORT,
    }
}

/// The update state and reason of one platform's resolution (`computeState`).
fn compute_state(
    policy: &Policy,
    running_digest: &str,
    remote: &RemoteDigest,
    image_ref: &str,
) -> (String, String) {
    let (state, reason) = checkmodel::compare_running(
        running_digest,
        &remote.digest,
        &remote.index_digest,
        image_ref,
    );
    // An unknown running digest is read before the monitor-only policy: a forced check lifts that
    // policy, and must not then refresh an image whose digest nobody compared.
    if state != checkmodel::STATE_UNKNOWN && policy.update == UpdatePolicy::MonitorOnly {
        return (
            checkmodel::STATE_MONITOR.to_owned(),
            "monitor-only policy; showing status without updating".to_owned(),
        );
    }
    (state.to_owned(), reason)
}

/// Whether a target short-circuits before resolution and records one default-platform row
/// (`isPolicyGated`), in step with the three gates of a check.
fn is_policy_gated(resolve_ref: &Ref, policy: &Policy) -> bool {
    runhold_protocol::image::is_digest_pinned(resolve_ref)
        || runhold_protocol::image::is_semver_pinned(resolve_ref)
        || policy.update == UpdatePolicy::Disabled
}

/// The label policy of `labels`, the JSON a row stores, read strictly with `defaults`.
fn policy_of(labels: &str, defaults: &Defaults) -> Policy {
    runhold_protocol::labels::read(
        &runhold_protocol::labels::decode_json_strict(labels).unwrap_or_default(),
        defaults,
    )
}

/// [`policy_of`] for a nullable column.
fn policy_of_null(labels: Option<&str>, defaults: &Defaults) -> Policy {
    runhold_protocol::labels::read(
        &runhold_protocol::labels::decode_null_json_strict(labels).unwrap_or_default(),
        defaults,
    )
}
