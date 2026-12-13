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

//! What an agent says about itself (`intake.go`): its hello, its heartbeat and the facts the
//! heartbeat carries (Docker health, node binding, Compose capability, disk telemetry), and its
//! declared Compose projects.

use std::sync::Arc;

use jiff::{SignedDuration, Timestamp};
use runhold_protocol::go_json::{self, GoTime};
use runhold_protocol::selfid::SelfIdentity;
use runhold_protocol::wire::{
    ComposeCapability, ComposeProjectsSnapshot, DiskTelemetry, Envelope, HeartbeatPayload,
    HelloPayload,
};
use runhold_protocol::{compose_decl, redact};

use super::Hub;
use super::connect::HandleError;
use super::node_binding::{heartbeat_state, hello_state};
use super::session::Session;
use crate::compose_plan::cap;
use crate::db::repo::agent_telemetry::{self, AgentTelemetry};
use crate::db::repo::agents::{self, ComposeCapabilityReport, EngineInfo};
use crate::db::repo::compose_declarations::{self, ProjectDeclaration, Snapshot};
use crate::db::stamp;

#[cfg(test)]
pub(crate) mod tests;

/// The telemetry row a session last wrote, its collection time included.
pub(crate) type TelemetryRow = AgentTelemetry;

/// The longest path an agent may make the controller store (`maxReportedPathBytes`): long
/// enough for any real path, short enough that a hostile report cannot bloat its row.
pub const MAX_REPORTED_PATH_BYTES: usize = 512;

/// How far ahead of the controller a sample's time may be before it is replaced
/// (`maxTelemetryClockSkew`): clocks in a cluster are never identical.
pub const MAX_TELEMETRY_CLOCK_SKEW: SignedDuration = SignedDuration::from_mins(5);

/// The longest agent version stored (`maxAgentVersionLen`); a build version is a tag or a
/// commit, far shorter.
pub const MAX_AGENT_VERSION_BYTES: usize = 128;

/// `path` bounded and cleaned (`sanitizeReportedPath`): it lands in the database and then in an
/// API response, like a capability string. Control characters and U+FFFD (Go's `RuneError`,
/// which an invalid byte also decodes to) are dropped rather than escaped, and the result is cut
/// to [`MAX_REPORTED_PATH_BYTES`] on a character boundary.
#[must_use]
pub fn sanitize_reported_path(path: &str) -> String {
    let mut cleaned: String = path
        .chars()
        .filter(|&ch| ch != char::REPLACEMENT_CHARACTER && !ch.is_control())
        .collect();
    let cut = cleaned.floor_char_boundary(MAX_REPORTED_PATH_BYTES);
    cleaned.truncate(cut);
    cleaned
}

/// When a sample was taken, as far as the controller believes it (`telemetryCollectedAt`): a
/// missing time or one more than [`MAX_TELEMETRY_CLOCK_SKEW`] ahead of `now` is replaced with
/// `now`, since a reading's whole purpose is that a consumer can tell how old it is.
#[must_use]
pub fn telemetry_collected_at(reported: GoTime, now: Timestamp) -> Timestamp {
    let limit = now.checked_add(MAX_TELEMETRY_CLOCK_SKEW).unwrap_or(now);
    match reported.timestamp() {
        Some(at) if !reported.is_zero() && at <= limit => at,
        _ => now,
    }
}

/// A declaration set's collection time as stored: Go's `UTC().Format(time.RFC3339Nano)`. A time
/// jiff cannot hold (the last day of year 9999 at a negative offset) keeps its own offset.
#[must_use]
pub fn declarations_collected_at(collected_at: GoTime) -> String {
    collected_at
        .timestamp()
        .map_or_else(|| collected_at.rfc3339_nano(), stamp::rfc3339_nano)
}

/// The version the hello reports, cut to [`MAX_AGENT_VERSION_BYTES`] (`agentVersionOf`). Cut on
/// a character boundary, where Go cuts the bytes and may store a split character.
#[must_use]
pub fn agent_version_of(hello: &HelloPayload) -> &str {
    &hello.version[..hello.version.floor_char_boundary(MAX_AGENT_VERSION_BYTES)]
}

/// The row a reading becomes. The byte figures stay `None` where nothing was measured: a
/// reading that could not be taken is not a disk of zero bytes, and an engine that did not
/// answer is not a prune that would free nothing. The two halves are independent.
fn telemetry_row(agent_id: &str, disk: &DiskTelemetry, now: Timestamp) -> AgentTelemetry {
    let mut row = AgentTelemetry {
        agent_id: agent_id.to_owned(),
        disk_available: disk.available,
        docker_root_dir: sanitize_reported_path(&disk.docker_root_dir),
        collected_at: stamp::rfc3339(telemetry_collected_at(disk.collected_at, now)),
        ..AgentTelemetry::default()
    };
    if disk.available {
        row.disk_total_bytes = Some(disk.total_bytes);
        row.disk_used_bytes = Some(disk.used_bytes);
    }
    if let Some(reclaimable) = &disk.reclaimable {
        row.reclaimable_bytes = Some(reclaimable.total());
        row.images_reclaimable_bytes = Some(reclaimable.images);
        row.containers_reclaimable_bytes = Some(reclaimable.containers);
        row.volumes_reclaimable_bytes = Some(reclaimable.volumes);
        row.build_cache_reclaimable_bytes = Some(reclaimable.build_cache);
    }
    row
}

impl Hub {
    /// Refreshes `last_seen_at`, then applies what the heartbeat says (`handleHeartbeat`): the
    /// Docker health, the node binding from its report, the Compose capability and the disk
    /// reading. A payload that does not decode is ignored.
    pub(crate) async fn handle_heartbeat(
        &self,
        session: &Arc<Session>,
        envelope: &Envelope,
    ) -> Result<(), HandleError> {
        let agent_id = session.agent_id();
        let seen_at = self.clock().now();
        agents::update_agent_last_seen(self.db(), agent_id, seen_at)
            .await
            .map_err(|error| HandleError::wrap("update last_seen_at", error))?;
        self.metrics().set_agent_last_seen(agent_id, seen_at);
        let Ok(heartbeat) = envelope.payload::<HeartbeatPayload>() else {
            return Ok(());
        };
        self.update_docker_health(session, heartbeat.docker_available, &heartbeat.docker_error)
            .await;
        let (state, node_id) = heartbeat_state(&heartbeat);
        self.bind_agent_node(session, state, node_id).await;
        self.accept_compose_capability(session, heartbeat.report.compose.as_ref())
            .await;
        self.accept_disk_telemetry(session, heartbeat.report.disk.as_ref())
            .await;
        self.accept_self_identity(session, heartbeat.report.self_identity.as_ref())
            .await;
        Ok(())
    }

    /// Persists the identity a heartbeat repeats. An absent one writes nothing: the hello already
    /// recorded what this session said, and an agent that predates the field never sends it.
    async fn accept_self_identity(&self, session: &Arc<Session>, reported: Option<&SelfIdentity>) {
        let Some(reported) = reported else {
            return;
        };
        // A superseded session must not overwrite what the current one reported.
        if !self.is_current(session) {
            return;
        }
        let agent_id = session.agent_id();
        let identity = reported.to_column();
        if let Err(error) =
            agents::set_agent_self_identity(self.db(), agent_id, Some(&identity)).await
        {
            tracing::warn!(agent_id, err = %error, "set agent self identity");
        }
    }

    /// Persists one disk reading against its agent (`acceptDiskTelemetry`). No reading writes
    /// nothing: it means not sampled yet, or not configured, and the missing row says so. An
    /// unavailable reading is written, since "the agent cannot see this host's data root" is a
    /// fact an operator needs. A failure is logged: the next sample is minutes away.
    async fn accept_disk_telemetry(&self, session: &Arc<Session>, disk: Option<&DiskTelemetry>) {
        let Some(disk) = disk else {
            return;
        };
        // A superseded session must not overwrite what the current one reported.
        if !self.is_current(session) {
            return;
        }
        let row = telemetry_row(session.agent_id(), disk, self.clock().now());
        // The agent repeats its last sample until it takes the next, and nothing else writes
        // this row, so an identical one would change nothing.
        if session.state().last_telemetry.as_ref() == Some(&row) {
            return;
        }
        if let Err(error) = agent_telemetry::upsert_agent_telemetry(self.db(), &row).await {
            session.state().last_telemetry = None;
            tracing::warn!(
                agent_id = session.agent_id(),
                err = %error,
                "persist agent telemetry"
            );
            return;
        }
        session.state().last_telemetry = Some(row);
    }

    /// Persists one capability report against the session that sent it
    /// (`acceptComposeCapability`). No report writes nothing; a schema from a newer build is
    /// refused rather than reinterpreted; what is stored is the sanitized form, every string in
    /// it being input from another program that reaches an API response.
    async fn accept_compose_capability(
        &self,
        session: &Arc<Session>,
        reported: Option<&ComposeCapability>,
    ) {
        let Some(reported) = reported else {
            return;
        };
        let agent_id = session.agent_id();
        let Some(capability) = cap::sanitize(Some(reported)) else {
            tracing::warn!(
                agent_id,
                version = reported.version,
                "compose capability report rejected"
            );
            return;
        };
        // A superseded session must not resurrect capability the reconnect just cleared.
        if !self.is_current(session) {
            return;
        }
        let encoded = match go_json::to_string(&capability) {
            Ok(encoded) => encoded,
            Err(error) => {
                tracing::warn!(agent_id, err = %error, "encode compose capability");
                return;
            }
        };
        // Nothing else writes this row while the session lives (the connect-time clear ran
        // before the guard was first set; the disconnect and revoke clears end the session), so
        // an identical report would only move `compose_capability_at`, which nothing reads.
        if session.state().last_capability.as_deref() == Some(encoded.as_bytes()) {
            return;
        }
        let report = ComposeCapabilityReport {
            agent_id,
            session_id: session.session_id(),
            capability_json: &encoded,
            cli_version: &capability.cli_version,
            reported_at: self.clock().now(),
        };
        if let Err(error) = agents::update_agent_compose_capability(self.db(), &report).await {
            session.state().last_capability = None;
            tracing::warn!(agent_id, err = %error, "persist compose capability");
            return;
        }
        session.state().last_capability = Some(encoded.into_bytes());
    }

    /// Records one whole declared project set against the session that sent it
    /// (`handleComposeDeclarations`). The agent and the session come from the authenticated
    /// connection, never the envelope, so no agent can overwrite another's set or resurrect a
    /// replaced session's. Failures are logged: the next publication is minutes away.
    pub(crate) async fn handle_compose_declarations(
        &self,
        session: &Arc<Session>,
        envelope: &Envelope,
    ) {
        let agent_id = session.agent_id();
        let reported: ComposeProjectsSnapshot = match envelope.payload() {
            Ok(reported) => reported,
            Err(error) => {
                tracing::warn!(agent_id, err = %error, "compose declarations unmarshal");
                return;
            }
        };
        // A newer schema is refused rather than reinterpreted: guessing would silently change
        // which resources read as in use, the one thing this data exists to get right.
        let Some(snapshot) = compose_decl::sanitize(&reported) else {
            tracing::warn!(
                agent_id,
                version = reported.version,
                "compose declarations rejected"
            );
            return;
        };
        if !self.is_current(session) {
            return;
        }
        let projects = snapshot
            .projects
            .into_iter()
            .map(|project| ProjectDeclaration {
                agent_id: agent_id.to_owned(),
                project: project.project,
                services: project.services,
                network_keys: project.network_keys,
                volume_keys: project.volume_keys,
                collected_at: String::new(),
            })
            .collect();
        let now = self.clock().now();
        let record = Snapshot {
            agent_id: agent_id.to_owned(),
            session_id: session.session_id().to_owned(),
            generation: snapshot.generation,
            complete: snapshot.complete,
            incomplete_reason: snapshot.incomplete_reason,
            collected_at: declarations_collected_at(snapshot.collected_at),
            projects,
        };
        match compose_declarations::apply_compose_declarations(
            self.db(),
            &record,
            &stamp::rfc3339_nano(now),
        )
        .await
        {
            Err(error) => {
                tracing::warn!(agent_id, err = %error, "persist compose declarations");
            }
            // Superseded within its own session: an out-of-order snapshot would otherwise
            // resurrect a set the agent has already replaced.
            Ok(false) => {
                tracing::debug!(
                    agent_id,
                    generation = snapshot.generation,
                    "compose declarations superseded"
                );
            }
            Ok(true) => {}
        }
    }

    /// Applies a hello (`handleHello`): the Docker health, the protocol version on the session
    /// and in the database, the agent build, the display name when none is set, the engine
    /// metadata, and the node binding. A payload that does not decode is ignored, and failures
    /// are logged: a partly processable hello must not end the session.
    pub(crate) async fn handle_hello(&self, session: &Arc<Session>, envelope: &Envelope) {
        let Ok(hello) = envelope.payload::<HelloPayload>() else {
            return;
        };
        session.set_names_itself(hello.self_identity.is_some());
        session.set_capabilities(&hello.capabilities);
        let agent_id = session.agent_id();
        self.update_docker_health(session, hello.docker_available, &hello.docker_error)
            .await;
        if let Err(error) =
            agents::set_agent_protocol_version(self.db(), agent_id, hello.protocol_version).await
        {
            tracing::warn!(agent_id, err = %error, "set agent protocol version");
        }
        // Written on every hello, an empty one included: a downgraded agent that reports no
        // version must not keep the one it was upgraded away from.
        if let Err(error) =
            agents::set_agent_version(self.db(), agent_id, agent_version_of(&hello)).await
        {
            tracing::warn!(agent_id, err = %error, "set agent version");
        }
        // Written on every hello, an absent one as unknown: an agent downgraded to a build that
        // does not report it must not keep the identity its newer build claimed.
        let identity = hello.self_identity.as_ref().map(SelfIdentity::to_column);
        if let Err(error) =
            agents::set_agent_self_identity(self.db(), agent_id, identity.as_deref()).await
        {
            tracing::warn!(agent_id, err = %error, "set agent self identity");
        }
        // Set once from the host's own name, never overwritten: a hello after a rename must not
        // undo a name someone chose.
        if !hello.hostname.is_empty()
            && let Err(error) =
                agents::set_agent_display_name_if_empty(self.db(), agent_id, &hello.hostname).await
        {
            tracing::warn!(agent_id, err = %error, "set agent display name");
        }
        if hello.docker_available && !hello.engine_version.is_empty() {
            let info = EngineInfo {
                agent_id,
                hostname: &hello.hostname,
                os: &hello.os,
                arch: &hello.arch,
                engine_version: &hello.engine_version,
                swarm_role: &hello.swarm_role,
            };
            if let Err(error) = agents::update_agent_engine_info(self.db(), &info).await {
                tracing::warn!(agent_id, err = %error, "update agent engine info");
            }
        }
        let (state, node_id) = hello_state(&hello);
        self.bind_agent_node(session, state, node_id).await;
    }

    /// Flips the agent between online and degraded on whether its engine answers
    /// (`updateDockerHealth`). The row is written when the status or the redacted error differs
    /// from what this session last wrote, so an error that arrives after the status changed (a
    /// hello sent before the agent's first Docker check) is still stored, and a failed write is
    /// retried by the next identical report (difference 40). The status event is published only
    /// when the status differs from the one last published, whether the write succeeded or not,
    /// as Go publishes. The error is stored redacted: it embeds the agent's `DOCKER_HOST`, and a
    /// `tcp://user:password@host` one would otherwise reach `agents.last_error` and every API
    /// response reading it.
    async fn update_docker_health(
        &self,
        session: &Arc<Session>,
        available: bool,
        docker_error: &str,
    ) {
        let status = if available { "online" } else { "degraded" };
        let last_error = redact::credentials(docker_error);
        let (store, publish) = {
            let state = session.state();
            let stored = state
                .last_stored
                .as_ref()
                .is_some_and(|(stored_status, stored_error)| {
                    stored_status == status && *stored_error == last_error
                });
            (!stored, state.last_published_status != status)
        };
        let agent_id = session.agent_id();
        if store {
            match agents::update_agent_status(
                self.db(),
                agent_id,
                status,
                &last_error,
                self.clock().now(),
            )
            .await
            {
                Ok(()) => session.state().last_stored = Some((status.to_owned(), last_error)),
                Err(error) => {
                    tracing::warn!(agent_id, status, err = %error, "update agent docker health");
                }
            }
        }
        if publish {
            status.clone_into(&mut session.state().last_published_status);
            self.publish_agent_status(agent_id, status);
        }
    }
}
