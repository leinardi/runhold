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

//! Hello and heartbeat intake over a real connection (`compose_capability_test.go`,
//! `compose_declarations_test.go`, `docker_health_test.go`, `telemetry_test.go`,
//! `agent_version_test.go`), the helpers the hub's other intake tests share, and the reference
//! values of the sanitizers, taken from Go runs.

use std::collections::BTreeMap;
use std::future::Future;
use std::sync::Arc;
use std::time::Duration;

use jiff::{SignedDuration, Timestamp};
use runhold_protocol::go_json::GoTime;
use runhold_protocol::selfid::SelfIdentity;
use runhold_protocol::wire::{
    AGENT_REPORT_VERSION, AgentReport, COMPOSE_CAPABILITY_VERSION,
    COMPOSE_PROJECTS_SNAPSHOT_VERSION, ComposeCapability, ComposeProjectCapability,
    ComposeProjectDeclarations, ComposeProjectsSnapshot, DiskTelemetry, Envelope, HeartbeatPayload,
    HelloPayload, MessageType, PROTOCOL_VERSION, ReclaimableBytes,
};
use serde::Serialize;
use sqlx::SqlitePool;
use tokio::time::Instant;

use super::super::session::Session;
use super::super::testing::{
    Client, Fixture, Gauges, Options, RAW_TOKEN, SESSION_WAIT, enroll, envelope, setup,
    sync_session, test_clock, token_digest, write,
};
use super::super::{Hub, PingConfig};
use super::{
    agent_version_of, declarations_collected_at, sanitize_reported_path, telemetry_collected_at,
};
use crate::compose_plan::cap::Capability;
use crate::db::repo::agent_telemetry::{self, AgentTelemetry};
use crate::db::repo::agents::{self, Agent};
use crate::db::repo::compose_declarations::{self, Coverage, ProjectDeclaration};
use crate::db::stamp;
use crate::db::testing::memory;
use crate::eventbus::{Bus, EventType, Subscription};
use crate::metrics::Recorder;

mod guard;

/// How long a heartbeat's reading has to reach the database (`telemetryWait`).
const TELEMETRY_WAIT: Duration = Duration::from_secs(2);

/// How often an eventual read is retried, as the Go helpers' 20 ms.
const RETRY: Duration = Duration::from_millis(20);

/// Writes `payload` as a `message_type` envelope (`sendEnvelope`). Go then sleeps 50 ms as an
/// ordering barrier; the read loop handles one socket's messages in order anyway, and every
/// caller here that needs the hub to have handled it waits with [`sync_session`] or a poll.
pub(crate) async fn send<T: Serialize>(
    client: &mut Client,
    message_type: MessageType,
    payload: &T,
) {
    let id = format!("{}-test", message_type.as_str());
    write(client, &envelope(message_type, &id, payload)).await;
}

/// Polls `probe` until it answers, failing after `timeout` with `what`.
pub(crate) async fn eventually<T, F, Fut>(timeout: Duration, what: &str, mut probe: F) -> T
where
    F: FnMut() -> Fut,
    Fut: Future<Output = Option<T>>,
{
    let deadline = Instant::now() + timeout;
    loop {
        if let Some(found) = probe().await {
            return found;
        }
        assert!(
            Instant::now() < deadline,
            "timed out after {timeout:?} waiting for {what}"
        );
        tokio::time::sleep(RETRY).await;
    }
}

/// The agent's row (`readAgent`).
pub(crate) async fn read_agent(db: &SqlitePool, agent_id: &str) -> Agent {
    agents::get_agent_by_id(db, agent_id)
        .await
        .expect("get agent")
        .expect("the agent row")
}

/// The hello the telemetry and capability tests send first.
pub(crate) fn hello() -> HelloPayload {
    HelloPayload {
        docker_available: true,
        engine_version: "27.0.0".to_owned(),
        hostname: "hub-test-host".to_owned(),
        protocol_version: PROTOCOL_VERSION,
        ..HelloPayload::default()
    }
}

/// One agent's Compose capability, as an agent would send it (`capabilityReport`).
fn capability_report(hosts: &[&str]) -> ComposeCapability {
    ComposeCapability {
        version: COMPOSE_CAPABILITY_VERSION,
        cli_version: "2.40.0".to_owned(),
        projects: vec![ComposeProjectCapability {
            project_name: "media".to_owned(),
            refresh_eligible: true,
            ..ComposeProjectCapability::default()
        }],
        capability_complete: true,
        credential_hosts: hosts.iter().map(|&host| host.to_owned()).collect(),
        credentials_complete: true,
        ..ComposeCapability::default()
    }
}

fn capability_heartbeat(capability: Option<ComposeCapability>) -> HeartbeatPayload {
    HeartbeatPayload {
        docker_available: true,
        report: AgentReport {
            version: AGENT_REPORT_VERSION,
            compose: capability,
            ..AgentReport::default()
        },
        ..HeartbeatPayload::default()
    }
}

/// The capability is stored sanitized and stamped with the session that reported it.
/// Go: `TestHeartbeat_PersistsComposeCapabilityAgainstItsSession`
#[tokio::test]
async fn heartbeat_persists_compose_capability_against_its_session() {
    let fixture = setup(Options::default()).await;
    let mut client = fixture.dial(fixture.agent_id).await;
    send(&mut client, MessageType::Hello, &hello()).await;
    // Two spellings of the same registry, which must land as one normalized host.
    let report = capability_report(&["GHCR.io", "https://ghcr.io"]);
    send(
        &mut client,
        MessageType::Heartbeat,
        &capability_heartbeat(Some(report)),
    )
    .await;
    sync_session(&fixture.hub, &mut client).await;

    let agent = read_agent(&fixture.db, fixture.agent_id).await;
    assert_eq!(agent.protocol_version, PROTOCOL_VERSION);
    assert_eq!(agent.compose_cli_version.as_deref(), Some("2.40.0"));
    let stored = agent
        .compose_capability
        .expect("the capability report was persisted");
    assert!(
        agent
            .compose_capability_session
            .is_some_and(|session| !session.is_empty()),
        "the persisted report names no session"
    );
    let stored: Capability = serde_json::from_str(&stored).expect("decode stored capability");
    assert!(
        stored.projects.len() == 1 && stored.projects[0].refresh_eligible,
        "stored projects = {:?}, want media reported eligible",
        stored.projects
    );
    assert_eq!(stored.credential_hosts, ["ghcr.io"]);
}

/// An absent report is not an absence of capability.
/// Go: `TestHeartbeat_WithoutACapabilityReportPersistsNothing`
#[tokio::test]
async fn heartbeat_without_a_capability_report_persists_nothing() {
    let fixture = setup(Options::default()).await;
    let mut client = fixture.dial(fixture.agent_id).await;
    send(
        &mut client,
        MessageType::Heartbeat,
        &capability_heartbeat(None),
    )
    .await;
    sync_session(&fixture.hub, &mut client).await;
    let agent = read_agent(&fixture.db, fixture.agent_id).await;
    assert_eq!(agent.compose_capability, None);
}

/// A report from a newer schema is left unstored rather than reinterpreted.
/// Go: `TestHeartbeat_RejectsACapabilityVersionThisBuildCannotRead`
#[tokio::test]
async fn heartbeat_rejects_a_capability_version_this_build_cannot_read() {
    let fixture = setup(Options::default()).await;
    let mut client = fixture.dial(fixture.agent_id).await;
    let mut future = capability_report(&[]);
    future.version = COMPOSE_CAPABILITY_VERSION + 1;
    send(
        &mut client,
        MessageType::Heartbeat,
        &capability_heartbeat(Some(future)),
    )
    .await;
    sync_session(&fixture.hub, &mut client).await;
    let agent = read_agent(&fixture.db, fixture.agent_id).await;
    assert_eq!(agent.compose_capability, None);
}

/// A reconnect clears what the previous connection said before the new one reports.
/// Go: `TestConnect_InvalidatesThePreviousSessionsCapability`
#[tokio::test]
async fn connect_invalidates_the_previous_sessions_capability() {
    let fixture = setup(Options::default()).await;
    let mut first = fixture.dial(fixture.agent_id).await;
    send(
        &mut first,
        MessageType::Heartbeat,
        &capability_heartbeat(Some(capability_report(&[]))),
    )
    .await;
    sync_session(&fixture.hub, &mut first).await;
    assert!(
        read_agent(&fixture.db, fixture.agent_id)
            .await
            .compose_capability
            .is_some(),
        "the first session's report was not persisted, so there is nothing to invalidate"
    );
    drop(first);

    let mut second = fixture.dial(fixture.agent_id).await;
    // The dial returns once the session is registered, before the connect-time clear may have
    // run; a barrier through the new session proves it has.
    sync_session(&fixture.hub, &mut second).await;
    let agent = read_agent(&fixture.db, fixture.agent_id).await;
    assert_eq!(agent.compose_capability, None);
    assert_eq!(agent.compose_capability_session, None);
    assert_eq!(agent.compose_cli_version, None);
}

/// A disconnect clears the report its session made.
/// Go: `TestDisconnect_InvalidatesTheCapabilityItsSessionReported`
#[tokio::test]
async fn disconnect_invalidates_the_capability_its_session_reported() {
    let fixture = setup(Options::default()).await;
    let mut client = fixture.dial(fixture.agent_id).await;
    send(
        &mut client,
        MessageType::Heartbeat,
        &capability_heartbeat(Some(capability_report(&[]))),
    )
    .await;
    sync_session(&fixture.hub, &mut client).await;
    assert!(
        read_agent(&fixture.db, fixture.agent_id)
            .await
            .compose_capability
            .is_some(),
        "the report was not persisted, so there is nothing to invalidate"
    );
    client.close(None).await.expect("close");
    eventually(
        Duration::from_secs(2),
        "the disconnect to clear the capability",
        || async {
            let agent = read_agent(&fixture.db, fixture.agent_id).await;
            agent.compose_capability.is_none().then_some(())
        },
    )
    .await;
}

/// One agent's whole project set, as an agent sends it: no agent and no session
/// (`declarationsSnapshot`).
fn declarations_snapshot(
    fixture: &Fixture,
    generation: i64,
    complete: bool,
) -> ComposeProjectsSnapshot {
    ComposeProjectsSnapshot {
        version: COMPOSE_PROJECTS_SNAPSHOT_VERSION,
        generation,
        collected_at: GoTime::utc(fixture.hub.clock().now()),
        complete,
        incomplete_reason: String::new(),
        projects: vec![ComposeProjectDeclarations {
            project: "media".to_owned(),
            services: vec!["web".to_owned()],
            network_keys: vec!["backend".to_owned()],
            volume_keys: vec!["data".to_owned()],
        }],
    }
}

/// Waits for the stored declarations to carry `want` projects (`awaitDeclarations`).
async fn await_declarations(db: &SqlitePool, want: usize) -> Vec<ProjectDeclaration> {
    eventually(
        Duration::from_secs(10),
        &format!("declarations to reach {want} projects"),
        || async {
            let projects = compose_declarations::list_project_declarations(db)
                .await
                .expect("list declarations");
            (projects.len() == want).then_some(projects)
        },
    )
    .await
}

/// The agent's declaration coverage, once there is one (`readDeclarationCoverage`).
async fn read_declaration_coverage(db: &SqlitePool, agent_id: &str) -> Coverage {
    eventually(
        Duration::from_secs(10),
        "declaration coverage to be recorded",
        || async {
            compose_declarations::list_coverage(db)
                .await
                .expect("list coverage")
                .into_iter()
                .find(|row| row.agent_id == agent_id)
        },
    )
    .await
}

/// The set is stored against the connection's own agent and session.
/// Go: `TestComposeDeclarations_StoredAgainstTheConnectionsOwnIdentity`
#[tokio::test]
async fn compose_declarations_stored_against_the_connections_own_identity() {
    let fixture = setup(Options::default()).await;
    let mut client = fixture.dial(fixture.agent_id).await;
    let snapshot = declarations_snapshot(&fixture, 1, true);
    send(&mut client, MessageType::ComposeProjectsSnapshot, &snapshot).await;

    let projects = await_declarations(&fixture.db, 1).await;
    assert_eq!(projects[0].agent_id, fixture.agent_id);
    assert_eq!(projects[0].network_keys, ["backend"]);
    let coverage = read_declaration_coverage(&fixture.db, fixture.agent_id).await;
    assert!(
        !coverage.session_id.is_empty() && coverage.complete,
        "coverage = {coverage:?}, want a complete set stamped with the session"
    );
}

/// A newer schema leaves no trace.
/// Go: `TestComposeDeclarations_RefusesASchemaThisBuildCannotRead`
#[tokio::test]
async fn compose_declarations_refuses_a_schema_this_build_cannot_read() {
    let fixture = setup(Options::default()).await;
    let mut client = fixture.dial(fixture.agent_id).await;
    let mut future = declarations_snapshot(&fixture, 1, true);
    future.version = COMPOSE_PROJECTS_SNAPSHOT_VERSION + 1;
    send(&mut client, MessageType::ComposeProjectsSnapshot, &future).await;
    // Then one this build understands, so the test waits on an outcome.
    let current = declarations_snapshot(&fixture, 2, true);
    send(&mut client, MessageType::ComposeProjectsSnapshot, &current).await;

    let coverage = read_declaration_coverage(&fixture.db, fixture.agent_id).await;
    assert_eq!(coverage.generation, 2);
}

/// An out-of-order snapshot within one session does not resurrect a replaced set.
/// Go: `TestComposeDeclarations_ASupersededSnapshotDoesNotResurrectAProject`
#[tokio::test]
async fn compose_declarations_a_superseded_snapshot_does_not_resurrect_a_project() {
    let fixture = setup(Options::default()).await;
    let mut client = fixture.dial(fixture.agent_id).await;
    let newer = declarations_snapshot(&fixture, 5, true);
    send(&mut client, MessageType::ComposeProjectsSnapshot, &newer).await;
    await_declarations(&fixture.db, 1).await;

    let mut stale = declarations_snapshot(&fixture, 4, true);
    "gone".clone_into(&mut stale.projects[0].project);
    send(&mut client, MessageType::ComposeProjectsSnapshot, &stale).await;
    let heartbeat = HeartbeatPayload {
        docker_available: true,
        ..HeartbeatPayload::default()
    };
    send(&mut client, MessageType::Heartbeat, &heartbeat).await;
    sync_session(&fixture.hub, &mut client).await;

    let projects = await_declarations(&fixture.db, 1).await;
    assert_eq!(projects[0].project, "media");
}

/// A partial acquisition deletes nothing and is recorded as incomplete.
/// Go: `TestComposeDeclarations_AnIncompleteSnapshotKeepsWhatItCouldNotEnumerate`
#[tokio::test]
async fn compose_declarations_an_incomplete_snapshot_keeps_what_it_could_not_enumerate() {
    let fixture = setup(Options::default()).await;
    let mut client = fixture.dial(fixture.agent_id).await;
    let complete = declarations_snapshot(&fixture, 1, true);
    send(&mut client, MessageType::ComposeProjectsSnapshot, &complete).await;
    await_declarations(&fixture.db, 1).await;

    let mut partial = declarations_snapshot(&fixture, 2, false);
    partial.projects.clear();
    "the Compose CLI could not be resolved".clone_into(&mut partial.incomplete_reason);
    send(&mut client, MessageType::ComposeProjectsSnapshot, &partial).await;

    let coverage = eventually(
        Duration::from_secs(10),
        "the incomplete snapshot to be recorded",
        || async {
            let coverage = read_declaration_coverage(&fixture.db, fixture.agent_id).await;
            (coverage.generation == 2).then_some(coverage)
        },
    )
    .await;
    let projects = compose_declarations::list_project_declarations(&fixture.db)
        .await
        .expect("list declarations");
    assert_eq!(
        projects.len(),
        1,
        "want the previous set kept: {projects:?}"
    );
    assert!(
        !coverage.complete && !coverage.incomplete_reason.is_empty(),
        "coverage = {coverage:?}, want it marked incomplete with a reason"
    );
}

/// The Docker error is stored with its URL credentials redacted.
/// Go: `TestHello_DockerUnavailableStoresRedactedError`
#[tokio::test]
async fn hello_docker_unavailable_stores_redacted_error() {
    let fixture = setup(Options::default()).await;
    let mut client = fixture.dial(fixture.agent_id).await;
    let unavailable = HelloPayload {
        docker_available: false,
        docker_error: r#"Get "tcp://admin:hunter2@docker.internal:2376/v1.47/_ping": dial tcp: connection refused"#.to_owned(),
        hostname: "hub-test-host".to_owned(),
        protocol_version: PROTOCOL_VERSION,
        ..HelloPayload::default()
    };
    send(&mut client, MessageType::Hello, &unavailable).await;

    let agent = eventually(SESSION_WAIT, "the agent to be marked degraded", || async {
        let agent = read_agent(&fixture.db, fixture.agent_id).await;
        (agent.status == "degraded").then_some(agent)
    })
    .await;
    let last_error = agent.last_error.unwrap_or_default();
    assert!(
        !last_error.contains("hunter2") && !last_error.contains("admin:"),
        "last_error stores credentials: {last_error:?}"
    );
    assert!(
        last_error.contains("tcp://***@docker.internal:2376"),
        "last_error = {last_error:?}, want the host kept with userinfo redacted"
    );
}

/// Counts and can fail the Docker-health write, the only handled write that sets `status` or
/// `last_error`; the `last_seen_at` update of every heartbeat is not counted.
const DOCKER_HEALTH_SCHEMA: [&str; 4] = [
    "CREATE TABLE docker_health_writes (n INTEGER NOT NULL)",
    "INSERT INTO docker_health_writes (n) VALUES (0)",
    "CREATE TRIGGER count_docker_health AFTER UPDATE OF status, last_error ON agents
     BEGIN UPDATE docker_health_writes SET n = n + 1; END",
    "CREATE TRIGGER fail_docker_health BEFORE UPDATE OF status, last_error ON agents
     WHEN EXISTS (SELECT 1 FROM sqlite_master WHERE type = 'table' AND name = 'fail_docker_health')
     BEGIN SELECT RAISE(ABORT, 'forced docker health failure'); END",
];

const HEALTH_AGENT_ID: &str = "agent-docker-health";

/// An error embedding `DOCKER_HOST` credentials, as an agent behind a TCP engine reports it.
const CREDENTIALED_ERROR: &str =
    r#"Get "tcp://admin:hunter2@docker.internal:2376/v1.47/_ping": dial tcp: connection refused"#;

/// The hello and heartbeat handlers on one installed session, against a database that counts
/// the Docker-health writes, with a bus whose status events the test reads.
struct HealthFixture {
    db: SqlitePool,
    hub: Hub,
    session: Arc<Session>,
    events: Subscription,
}

impl HealthFixture {
    async fn new() -> Self {
        let db = memory().await;
        for statement in DOCKER_HEALTH_SCHEMA {
            sqlx::query(statement)
                .execute(&db)
                .await
                .unwrap_or_else(|error| {
                    panic!("install docker health counter: {error}\n{statement}")
                });
        }
        let bus = Bus::new();
        let events = bus.subscribe();
        let hub = Hub::new(
            db.clone(),
            Some(bus),
            test_clock(),
            Arc::new(Gauges::default()) as Arc<dyn Recorder>,
            PingConfig::default(),
        );
        enroll(&db, HEALTH_AGENT_ID, "agent-docker-health-host").await;
        let (session, _receive) = Session::new(
            HEALTH_AGENT_ID.to_owned(),
            "session-docker-health".to_owned(),
            token_digest(RAW_TOKEN),
        );
        hub.install_session_for_test(&session);
        Self {
            db,
            hub,
            session,
            events,
        }
    }

    async fn hello(&self, available: bool, docker_error: &str) {
        let payload = HelloPayload {
            docker_available: available,
            docker_error: docker_error.to_owned(),
            hostname: "agent-docker-health-host".to_owned(),
            protocol_version: PROTOCOL_VERSION,
            ..HelloPayload::default()
        };
        let message: Envelope = envelope(MessageType::Hello, "", &payload);
        self.hub.handle_hello(&self.session, &message).await;
    }

    async fn heartbeat(&self, available: bool, docker_error: &str) {
        let payload = HeartbeatPayload {
            docker_available: available,
            docker_error: docker_error.to_owned(),
            ..HeartbeatPayload::default()
        };
        let message: Envelope = envelope(MessageType::Heartbeat, "", &payload);
        self.hub
            .handle_heartbeat(&self.session, &message)
            .await
            .expect("handle heartbeat");
    }

    /// The Docker-health writes since the previous call, and the statuses published since then.
    async fn since_last(&mut self) -> (i64, Vec<String>) {
        let writes: i64 = sqlx::query_scalar("SELECT n FROM docker_health_writes")
            .fetch_one(&self.db)
            .await
            .expect("read docker health writes");
        sqlx::query("UPDATE docker_health_writes SET n = 0")
            .execute(&self.db)
            .await
            .expect("reset docker health writes");
        let mut statuses = Vec::new();
        while let Ok(event) = self.events.try_recv() {
            if event.event_type != EventType::AgentStatusChanged {
                continue;
            }
            let payload = event
                .payload::<BTreeMap<&'static str, String>>()
                .expect("an agent status payload");
            statuses.push(payload["status"].clone());
        }
        (writes, statuses)
    }

    async fn expect(&mut self, what: &str, writes: i64, statuses: &[&str]) {
        let (got_writes, got_statuses) = self.since_last().await;
        assert_eq!(
            (got_writes, got_statuses.as_slice()),
            (
                writes,
                statuses
                    .iter()
                    .map(|&status| status.to_owned())
                    .collect::<Vec<_>>()
                    .as_slice()
            ),
            "{what}: (writes, published statuses)"
        );
    }

    async fn fail_writes(&self, fail: bool) {
        let statement = if fail {
            "CREATE TABLE fail_docker_health (n INTEGER)"
        } else {
            "DROP TABLE fail_docker_health"
        };
        sqlx::query(statement)
            .execute(&self.db)
            .await
            .expect("set fail_docker_health");
    }

    async fn stored(&self) -> (String, String) {
        let agent = read_agent(&self.db, HEALTH_AGENT_ID).await;
        (agent.status, agent.last_error.unwrap_or_default())
    }
}

/// A hello sent before the agent's first Docker check says unavailable with no error; the
/// heartbeat that carries the error under the same status stores it, and publishes nothing
/// (finding 195, difference 40).
/// No Go test: difference 40 changed what Go does here.
#[tokio::test]
async fn docker_health_error_after_the_status_change_is_stored_without_an_event() {
    let mut fixture = HealthFixture::new().await;
    fixture.hello(false, "").await;
    fixture.heartbeat(false, "").await;
    fixture
        .expect(
            "an errorless degraded hello and heartbeat",
            1,
            &["degraded"],
        )
        .await;
    fixture.heartbeat(false, "docker daemon down").await;
    fixture
        .expect("the error under the same status", 1, &[])
        .await;
    assert_eq!(
        fixture.stored().await,
        ("degraded".to_owned(), "docker daemon down".to_owned())
    );
}

/// The same report twice is written once.
/// No Go test: difference 40 changed what Go does here.
#[tokio::test]
async fn docker_health_the_same_error_twice_is_written_once() {
    let mut fixture = HealthFixture::new().await;
    fixture.heartbeat(false, "docker daemon down").await;
    fixture.heartbeat(false, "docker daemon down").await;
    fixture
        .expect("two identical reports", 1, &["degraded"])
        .await;
}

/// A new error text under the same status is written, with no event.
/// No Go test: difference 40 changed what Go does here.
#[tokio::test]
async fn docker_health_an_error_text_change_is_stored_without_an_event() {
    let mut fixture = HealthFixture::new().await;
    fixture.heartbeat(false, "docker daemon down").await;
    fixture.since_last().await;
    fixture.heartbeat(false, "permission denied").await;
    fixture.expect("a changed error text", 1, &[]).await;
    assert_eq!(
        fixture.stored().await,
        ("degraded".to_owned(), "permission denied".to_owned())
    );
}

/// A status change is one write and one event, each way.
/// No Go test: difference 40 changed what Go does here.
#[tokio::test]
async fn docker_health_a_status_change_is_one_write_and_one_event() {
    let mut fixture = HealthFixture::new().await;
    fixture.hello(true, "").await;
    fixture.expect("the first hello", 1, &["online"]).await;
    fixture.heartbeat(false, "docker daemon down").await;
    fixture.expect("online to degraded", 1, &["degraded"]).await;
    fixture.heartbeat(true, "").await;
    fixture.expect("degraded to online", 1, &["online"]).await;
    assert_eq!(fixture.stored().await, ("online".to_owned(), String::new()));
}

/// A failed write is retried by the next identical report, which publishes nothing: the event
/// went out with the failed write, as Go publishes whatever the write did.
/// No Go test: difference 40 changed what Go does here.
#[tokio::test]
async fn docker_health_a_failed_write_is_retried_by_the_next_identical_report() {
    let mut fixture = HealthFixture::new().await;
    fixture.hello(true, "").await;
    fixture.since_last().await;
    fixture.fail_writes(true).await;
    fixture.heartbeat(false, "docker daemon down").await;
    fixture
        .expect("the failed write still publishes", 0, &["degraded"])
        .await;
    assert_eq!(fixture.stored().await, ("online".to_owned(), String::new()));
    fixture.fail_writes(false).await;
    fixture.heartbeat(false, "docker daemon down").await;
    fixture
        .expect("the identical report after it", 1, &[])
        .await;
    assert_eq!(
        fixture.stored().await,
        ("degraded".to_owned(), "docker daemon down".to_owned())
    );
}

/// The error is compared and stored redacted: a password change alone writes nothing.
/// No Go test: difference 40 changed what Go does here.
#[tokio::test]
async fn docker_health_the_error_is_compared_and_stored_redacted() {
    let mut fixture = HealthFixture::new().await;
    fixture.heartbeat(false, CREDENTIALED_ERROR).await;
    fixture
        .heartbeat(false, &CREDENTIALED_ERROR.replace("hunter2", "hunter3"))
        .await;
    fixture
        .expect("errors differing only in the password", 1, &["degraded"])
        .await;
    let (_, last_error) = fixture.stored().await;
    assert!(
        !last_error.contains("hunter") && !last_error.contains("admin:"),
        "last_error stores credentials: {last_error:?}"
    );
    assert!(
        last_error.contains("tcp://***@docker.internal:2376"),
        "last_error = {last_error:?}, want the host kept with userinfo redacted"
    );
}

/// Each hello writes the build it reports, an empty one included.
/// Go: `TestHello_PersistsTheAgentVersionAndAVersionlessReconnectClearsIt`
#[tokio::test]
async fn hello_persists_the_agent_version_and_a_versionless_reconnect_clears_it() {
    let fixture = setup(Options::default()).await;
    let mut first = fixture.dial(fixture.agent_id).await;
    let versioned = HelloPayload {
        version: "v0.9.0".to_owned(),
        ..hello()
    };
    send(&mut first, MessageType::Hello, &versioned).await;
    wait_for_agent_version(&fixture.db, fixture.agent_id, "v0.9.0").await;
    drop(first);

    let mut second = fixture.dial(fixture.agent_id).await;
    send(&mut second, MessageType::Hello, &hello()).await;
    wait_for_agent_version(&fixture.db, fixture.agent_id, "").await;
}

/// The hello records what the agent runs as, a heartbeat's repeat of it is written when it
/// differs, and a reconnect from a build that does not say clears it to unknown.
#[tokio::test]
async fn hello_and_heartbeat_persist_the_self_identity_and_an_older_build_clears_it() {
    let id = "3f2b1c4d5e6f708192a3b4c5d6e7f8091a2b3c4d5e6f708192a3b4c5d6e7f809";
    let fixture = setup(Options::default()).await;
    let mut first = fixture.dial(fixture.agent_id).await;
    let identified = HelloPayload {
        self_identity: Some(SelfIdentity::Container { id: id.to_owned() }),
        ..hello()
    };
    send(&mut first, MessageType::Hello, &identified).await;
    let container = format!("container:{id}");
    wait_for_self_identity(&fixture.db, fixture.agent_id, Some(&container)).await;

    let native = HeartbeatPayload {
        docker_available: true,
        report: AgentReport {
            version: AGENT_REPORT_VERSION,
            self_identity: Some(SelfIdentity::Native),
            ..AgentReport::default()
        },
        ..HeartbeatPayload::default()
    };
    send(&mut first, MessageType::Heartbeat, &native).await;
    wait_for_self_identity(&fixture.db, fixture.agent_id, Some("native")).await;
    drop(first);

    let mut second = fixture.dial(fixture.agent_id).await;
    send(&mut second, MessageType::Hello, &hello()).await;
    wait_for_self_identity(&fixture.db, fixture.agent_id, None).await;
}

async fn wait_for_self_identity(db: &SqlitePool, agent_id: &str, want: Option<&str>) {
    eventually(
        SESSION_WAIT,
        &format!("the stored self identity to become {want:?}"),
        || async {
            let stored: Option<String> =
                sqlx::query_scalar("SELECT self_identity FROM agents WHERE agent_id = ?")
                    .bind(agent_id)
                    .fetch_one(db)
                    .await
                    .expect("read the self identity");
            (stored.as_deref() == want).then_some(())
        },
    )
    .await;
}

async fn wait_for_agent_version(db: &SqlitePool, agent_id: &str, want: &str) {
    eventually(
        SESSION_WAIT,
        &format!("the stored agent version to become {want:?}"),
        || async { (read_agent(db, agent_id).await.agent_version == want).then_some(()) },
    )
    .await;
}

/// This agent's stored reading, once there is one (`telemetryRow`).
async fn telemetry_row(db: &SqlitePool, agent_id: &str, what: &str) -> AgentTelemetry {
    eventually(TELEMETRY_WAIT, what, || async {
        agent_telemetry::list_agent_telemetry(db)
            .await
            .expect("list agent telemetry")
            .into_iter()
            .find(|row| row.agent_id == agent_id)
    })
    .await
}

fn telemetry_heartbeat(disk: Option<DiskTelemetry>) -> HeartbeatPayload {
    HeartbeatPayload {
        docker_available: true,
        report: AgentReport {
            version: AGENT_REPORT_VERSION,
            disk,
            ..AgentReport::default()
        },
        ..HeartbeatPayload::default()
    }
}

/// One session that has said hello (`connectTelemetryAgent`): telemetry is fenced to the
/// current session, so the heartbeat must ride this one.
async fn connect_telemetry_agent(fixture: &Fixture) -> Client {
    let mut client = fixture.dial(fixture.agent_id).await;
    send(&mut client, MessageType::Hello, &hello()).await;
    client
}

/// The agent's reading is stored, with the sample's own time.
/// Go: `TestHeartbeat_PersistsDiskTelemetry`
#[tokio::test]
async fn heartbeat_persists_disk_telemetry() {
    let fixture = setup(Options::default()).await;
    let mut client = connect_telemetry_agent(&fixture).await;
    let now = fixture.hub.clock().now();
    let sampled_at = Timestamp::from_second(now.as_second()).expect("a whole second");
    let disk = DiskTelemetry {
        available: true,
        docker_root_dir: "/var/lib/docker".to_owned(),
        total_bytes: 500,
        used_bytes: 420,
        reclaimable: Some(ReclaimableBytes {
            images: 4,
            containers: 3,
            volumes: 2,
            build_cache: 1,
        }),
        collected_at: GoTime::utc(sampled_at),
    };
    send(
        &mut client,
        MessageType::Heartbeat,
        &telemetry_heartbeat(Some(disk)),
    )
    .await;

    let row = telemetry_row(&fixture.db, fixture.agent_id, "the reading to be persisted").await;
    assert!(row.disk_available);
    assert_eq!(
        (row.disk_total_bytes, row.disk_used_bytes),
        (Some(500), Some(420))
    );
    assert_eq!(row.reclaimable_bytes, Some(10));
    assert_eq!(row.images_reclaimable_bytes, Some(4));
    assert_eq!(row.build_cache_reclaimable_bytes, Some(1));
    // The sample's own time, not the heartbeat's.
    assert_eq!(row.collected_at, stamp::rfc3339(sampled_at));
}

/// An unavailable reading is stored, without byte figures nobody measured.
/// Go: `TestHeartbeat_UnavailableReadingIsStoredWithoutBytes`
#[tokio::test]
async fn heartbeat_unavailable_reading_is_stored_without_bytes() {
    let fixture = setup(Options::default()).await;
    let mut client = connect_telemetry_agent(&fixture).await;
    let disk = DiskTelemetry {
        available: false,
        docker_root_dir: "/var/lib/docker".to_owned(),
        reclaimable: Some(ReclaimableBytes {
            images: 4,
            ..ReclaimableBytes::default()
        }),
        collected_at: GoTime::utc(fixture.hub.clock().now()),
        ..DiskTelemetry::default()
    };
    send(
        &mut client,
        MessageType::Heartbeat,
        &telemetry_heartbeat(Some(disk)),
    )
    .await;

    let row = telemetry_row(
        &fixture.db,
        fixture.agent_id,
        "the reading to be persisted, since an unavailable reading is still a reading",
    )
    .await;
    assert!(!row.disk_available);
    assert_eq!((row.disk_total_bytes, row.disk_used_bytes), (None, None));
    assert_eq!(row.docker_root_dir, "/var/lib/docker");
    assert_eq!(row.images_reclaimable_bytes, Some(4));
}

/// An engine that did not answer leaves every reclaimable figure NULL.
/// Go: `TestHeartbeat_UnansweredEngineLeavesReclaimableNull`
#[tokio::test]
async fn heartbeat_unanswered_engine_leaves_reclaimable_null() {
    let fixture = setup(Options::default()).await;
    let mut client = connect_telemetry_agent(&fixture).await;
    let disk = DiskTelemetry {
        available: true,
        docker_root_dir: "/var/lib/docker".to_owned(),
        total_bytes: 500,
        used_bytes: 420,
        reclaimable: None,
        collected_at: GoTime::utc(fixture.hub.clock().now()),
    };
    send(
        &mut client,
        MessageType::Heartbeat,
        &telemetry_heartbeat(Some(disk)),
    )
    .await;

    let row = telemetry_row(
        &fixture.db,
        fixture.agent_id,
        "the reading to be persisted, since the filesystem half of it succeeded",
    )
    .await;
    assert_eq!(
        [
            row.reclaimable_bytes,
            row.images_reclaimable_bytes,
            row.containers_reclaimable_bytes,
            row.volumes_reclaimable_bytes,
            row.build_cache_reclaimable_bytes,
        ],
        [None; 5]
    );
    assert!(row.disk_total_bytes.is_some());
}

/// The reported path is bounded and stripped, and a future sample time replaced.
/// Go: `TestHeartbeat_ReportedPathAndTimeAreNotTakenOnTrust`
#[tokio::test]
async fn heartbeat_reported_path_and_time_are_not_taken_on_trust() {
    let fixture = setup(Options::default()).await;
    let mut client = connect_telemetry_agent(&fixture).await;
    let sent_at = fixture.hub.clock().now();
    let disk = DiskTelemetry {
        available: true,
        docker_root_dir: format!("/var/lib/\ndocker{}", "x".repeat(4000)),
        collected_at: GoTime::utc(sent_at + SignedDuration::from_hours(24)),
        ..DiskTelemetry::default()
    };
    send(
        &mut client,
        MessageType::Heartbeat,
        &telemetry_heartbeat(Some(disk)),
    )
    .await;

    let row = telemetry_row(&fixture.db, fixture.agent_id, "the reading to be persisted").await;
    assert!(!row.docker_root_dir.contains(['\n', '\r', '\0']));
    assert!(row.docker_root_dir.len() <= 512);
    let stored = stamp::parse(&row.collected_at).expect("parse collected_at");
    assert!(
        stored <= sent_at + SignedDuration::from_mins(1),
        "collected_at = {}, want a future-dated sample replaced with the arrival time",
        row.collected_at
    );
}

/// No reading writes no row.
/// Go: `TestHeartbeat_NoReadingWritesNoRow`
#[tokio::test]
async fn heartbeat_no_reading_writes_no_row() {
    let fixture = setup(Options::default()).await;
    let mut client = connect_telemetry_agent(&fixture).await;
    send(
        &mut client,
        MessageType::Heartbeat,
        &telemetry_heartbeat(None),
    )
    .await;
    // A barrier where Go sleeps 50 ms: the heartbeat has been handled when it returns.
    sync_session(&fixture.hub, &mut client).await;
    let rows = agent_telemetry::list_agent_telemetry(&fixture.db)
        .await
        .expect("list agent telemetry");
    assert!(rows.is_empty(), "stored {rows:?}, want none");
}

/// `sanitizeReportedPath` on the inputs a Go run printed (portgen): lengths and tails as Go
/// gave them. An invalid byte cannot reach a Rust `String`, so U+FFFD, the rune Go reads it as
/// and drops, stands in for it.
#[test]
fn sanitize_reported_path_matches_go() {
    let long = sanitize_reported_path(&format!("/var/lib/\ndocker{}", "x".repeat(4000)));
    assert_eq!(long.len(), 512);
    assert!(long.starts_with("/var/lib/dockerx"));
    assert_eq!(
        sanitize_reported_path("/var/lib/\0do\u{85}ck\u{200b}er\u{fffd}/é"),
        "/var/lib/dock\u{200b}er/é"
    );
    let split_two = sanitize_reported_path(&format!("{}éz", "a".repeat(511)));
    assert_eq!(split_two, "a".repeat(511));
    let split_three = sanitize_reported_path(&format!("{}€", "a".repeat(510)));
    assert_eq!(split_three, "a".repeat(510));
    assert_eq!(sanitize_reported_path("bad\u{fffd}byte"), "badbyte");
}

/// `telemetryCollectedAt(...).Format(time.RFC3339)` and the declarations'
/// `UTC().Format(time.RFC3339Nano)` of `2026-11-18T11:30:15.999999999-05:00`, as a Go run
/// printed them (portgen); a zero or future time is replaced with the arrival time.
#[test]
fn collected_at_stamps_match_go() {
    let offset = jiff::tz::Offset::from_hours(-5).expect("an offset");
    let sample: Timestamp = "2026-11-18T16:30:15.999999999Z"
        .parse()
        .expect("a timestamp");
    let reported = GoTime::with_offset(sample, offset);
    let now: Timestamp = "2026-11-18T17:00:00Z".parse().expect("a timestamp");
    assert_eq!(
        stamp::rfc3339(telemetry_collected_at(reported, now)),
        "2026-11-18T16:30:15Z"
    );
    assert_eq!(
        declarations_collected_at(reported),
        "2026-11-18T16:30:15.999999999Z"
    );
    assert_eq!(telemetry_collected_at(GoTime::default(), now), now);
    let ahead = GoTime::utc(now + SignedDuration::from_mins(5));
    assert_eq!(
        telemetry_collected_at(ahead, now),
        now + SignedDuration::from_mins(5)
    );
    let beyond = GoTime::utc(now + SignedDuration::from_mins(5) + SignedDuration::from_nanos(1));
    assert_eq!(telemetry_collected_at(beyond, now), now);
}

/// The version is cut on a character boundary, where Go's `hello.Version[:128]` keeps the
/// first byte of a split `é` (a Go run printed `"vvvvvvv\xc3"`, invalid UTF-8): a behaviour
/// difference, recorded as such.
#[test]
fn agent_version_is_cut_on_a_character_boundary() {
    let split = HelloPayload {
        version: format!("{}é", "v".repeat(127)),
        protocol_version: PROTOCOL_VERSION,
        ..HelloPayload::default()
    };
    assert_eq!(agent_version_of(&split), "v".repeat(127));
    let exact = HelloPayload {
        version: "v".repeat(200),
        protocol_version: PROTOCOL_VERSION,
        ..HelloPayload::default()
    };
    assert_eq!(agent_version_of(&exact), "v".repeat(128));
}
