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
 *
 * Adapted from swarm-device-access/src/metrics/recorder.rs at 9b3e2a885c13, originally Apache-2.0, Copyright (c) 2026 Roberto Leinardi.
 * Adapted from swarm-device-access/src/metrics/mod.rs at 9b3e2a885c13, originally Apache-2.0, Copyright (c) 2026 Roberto Leinardi.
 */

//! The thirteen `runhold_*` families of `internal/metrics` on prometheus-client, with their Go
//! names, types, labels and help texts.
//!
//! The recorder owns its [`Registry`], so `/metrics` exposes exactly what it was given: these
//! families and service-kit's `process_*` collector. Counters are registered without the `_total`
//! suffix, which prometheus-client appends; help texts are registered without their final period,
//! which the encoder adds.

use jiff::Timestamp;
use service_kit::process::ProcessCollector;
use service_kit::prometheus_client::encoding::{EncodeLabelSet, LabelSetEncoder};
use service_kit::prometheus_client::metrics::counter::Counter;
use service_kit::prometheus_client::metrics::family::Family;
use service_kit::prometheus_client::metrics::gauge::Gauge;
use service_kit::prometheus_client::registry::{Metric, Registry};

use super::Recorder;

/// The content type of the exposition: OpenMetrics text 1.0.0 (difference 6).
pub const CONTENT_TYPE: &str = "application/openmetrics-text; version=1.0.0; charset=utf-8";

/// What a scrape of `/metrics` is answered with.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Exposition {
    /// The `Content-Type`.
    pub content_type: &'static str,
    /// The body.
    pub body: Vec<u8>,
}

/// The label set of the two agent families (`labelAgentID`): the enrolled agent list bounds it.
/// Encoded by hand: the derive expands to `::prometheus_client` paths, and the crate comes
/// through service-kit.
#[derive(Debug, Clone, PartialEq, Eq, Hash)]
struct AgentLabels {
    agent_id: String,
}

impl EncodeLabelSet for AgentLabels {
    fn encode(&self, encoder: &mut LabelSetEncoder) -> Result<(), std::fmt::Error> {
        [("agent_id", self.agent_id.as_str())].encode(encoder)
    }
}

/// The controller's Prometheus families and the registry that exposes them.
#[derive(Debug)]
pub struct Prometheus {
    registry: Registry,
    agent_connected: Family<AgentLabels, Gauge>,
    agent_last_seen: Family<AgentLabels, Gauge>,
    image_scans: Counter,
    release_checks: Counter,
    image_digest_refreshes: Counter,
    image_digest_refresh_failures: Counter,
    prune_runs: Counter,
    prune_failures: Counter,
    prune_reclaimed_bytes: Counter,
    service_restarts: Counter,
    service_removals: Counter,
    rollbacks_detected: Counter,
    terminal_sessions: Gauge,
}

impl Default for Prometheus {
    fn default() -> Self {
        Self::new()
    }
}

impl Prometheus {
    /// Every family, in a registry of its own beside the process collector. The two agent
    /// families have no series until an agent is observed; the others read 0 from the start.
    #[must_use]
    pub fn new() -> Self {
        let mut registry = Registry::default();
        registry.register_collector(Box::new(ProcessCollector::new()));
        Self {
            agent_connected: register(
                &mut registry,
                "runhold_agent_connected",
                "1 while an agent holds a live controller WebSocket session, 0 once it disconnects.",
            ),
            agent_last_seen: register(
                &mut registry,
                "runhold_agent_last_seen_timestamp_seconds",
                "Unix timestamp of the last heartbeat the controller received from an agent.",
            ),
            image_scans: register(
                &mut registry,
                "runhold_image_scans",
                "Registry image checks performed, whether by the scheduled scan job, a \
                 digest-refresh evaluation, or an on-demand check.",
            ),
            release_checks: register(
                &mut registry,
                "runhold_release_checks",
                "Release checks computed for one image reference, whether from a freshly fetched \
                 tag list or a cached one. Counted separately from image scans: release detection \
                 is informational and never sits on the digest path.",
            ),
            image_digest_refreshes: register(
                &mut registry,
                "runhold_image_digest_refreshes",
                "Same-reference image digest refreshes dispatched to an agent, successful or not.",
            ),
            image_digest_refresh_failures: register(
                &mut registry,
                "runhold_image_digest_refresh_failures",
                "Subset of runhold_image_digest_refreshes_total that failed.",
            ),
            prune_runs: register(
                &mut registry,
                "runhold_prune_runs",
                "Node prune dispatches (one per targeted node, dry runs included), successful or \
                 not.",
            ),
            prune_failures: register(
                &mut registry,
                "runhold_prune_failures",
                "Subset of runhold_prune_runs_total that failed.",
            ),
            prune_reclaimed_bytes: register(
                &mut registry,
                "runhold_prune_reclaimed_bytes",
                "Bytes reclaimed by real (non-dry-run) node prunes, summed over every prune \
                 category.",
            ),
            service_restarts: register(
                &mut registry,
                "runhold_service_restarts",
                "Service restart actions that completed successfully.",
            ),
            service_removals: register(
                &mut registry,
                "runhold_service_removals",
                "Service removal actions that completed successfully.",
            ),
            rollbacks_detected: register(
                &mut registry,
                "runhold_rollback_detected",
                "Times a service was observed entering a Swarm rollback state.",
            ),
            terminal_sessions: register(
                &mut registry,
                "runhold_terminal_sessions_active",
                "Number of currently active browser terminal sessions.",
            ),
            registry,
        }
    }

    /// The registry as OpenMetrics text, uncompressed whatever the scrape accepts.
    #[must_use]
    pub fn exposition(&self) -> Exposition {
        let mut body = String::new();
        // Writing to a String cannot fail.
        let _ = service_kit::prometheus_client::encoding::text::encode(&mut body, &self.registry);
        Exposition {
            content_type: CONTENT_TYPE,
            body: body.into_bytes(),
        }
    }

    fn agent(family: &Family<AgentLabels, Gauge>, agent_id: &str, value: i64) {
        family
            .get_or_create(&AgentLabels {
                agent_id: agent_id.to_owned(),
            })
            .set(value);
    }
}

impl Recorder for Prometheus {
    /// The series is kept, at 0, after a disconnect, so a scrape tells "agent gone" from "agent
    /// never enrolled".
    fn set_agent_connected(&self, agent_id: &str, connected: bool) {
        Self::agent(&self.agent_connected, agent_id, i64::from(connected));
    }

    /// Whole seconds, rounded down as Go's `Time.Unix` does.
    fn set_agent_last_seen(&self, agent_id: &str, seen_at: Timestamp) {
        let mut seconds = seen_at.as_second();
        // jiff truncates toward zero; Go floors.
        if seen_at.subsec_nanosecond() < 0 {
            seconds -= 1;
        }
        Self::agent(&self.agent_last_seen, agent_id, seconds);
    }

    fn record_service_restart(&self) {
        self.service_restarts.inc();
    }

    fn record_service_removal(&self) {
        self.service_removals.inc();
    }

    fn inc_terminal_sessions(&self) {
        self.terminal_sessions.inc();
    }

    fn dec_terminal_sessions(&self) {
        self.terminal_sessions.dec();
    }

    fn record_image_scan(&self) {
        self.image_scans.inc();
    }

    fn record_release_check(&self) {
        self.release_checks.inc();
    }

    /// The failure counter moves with the total, so the two never drift apart.
    fn record_digest_refresh(&self, failed: bool) {
        self.image_digest_refreshes.inc();
        if failed {
            self.image_digest_refresh_failures.inc();
        }
    }

    fn record_prune_run(&self, failed: bool) {
        self.prune_runs.inc();
        if failed {
            self.prune_failures.inc();
        }
    }

    fn add_prune_reclaimed_bytes(&self, bytes: u64) {
        self.prune_reclaimed_bytes.inc_by(bytes);
    }

    fn record_rollback_detected(&self) {
        self.rollbacks_detected.inc();
    }
}

/// Registers a new metric of the default kind under `name` and returns a handle to it.
fn register<M: Default + Clone + Metric>(registry: &mut Registry, name: &str, help: &str) -> M {
    let metric = M::default();
    // The encoder ends the help text with a period.
    registry.register(name, help.trim_end_matches('.'), metric.clone());
    metric
}
