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
 */

//! The hub's test fixture (`hub_test.go`'s `setupHubServer` and `hub_sync_test.go`): a hub on an
//! in-memory database with one agent enrolled, its connect route on a real loopback server, and
//! a client that dials it as an agent would.

use std::collections::HashMap;
use std::net::SocketAddr;
use std::sync::atomic::{AtomicU64, Ordering};
use std::sync::{Arc, Mutex};
use std::time::Duration;

use axum::body::Body;
use clock::{Clock, TokioClock};
use futures_util::{SinkExt as _, StreamExt as _};
use http::Request;
use jiff::Timestamp;
use runhold_protocol::go_json::GoTime;
use runhold_protocol::wire::{
    CAPABILITY_PINNED_REFRESH, Envelope, HelloPayload, MessageType, PROTOCOL_VERSION,
};
use sha2::{Digest as _, Sha256};
use sqlx::SqlitePool;
use tokio::net::TcpStream;
use tokio::time::Instant;
use tokio_tungstenite::WebSocketStream;
use tokio_tungstenite::tungstenite::Message;
use tokio_tungstenite::tungstenite::client::IntoClientRequest as _;

use super::{Hub, PingConfig};
use crate::db::testing::memory;
use crate::eventbus::Bus;
use crate::http::server::HttpServer;
use crate::http::server::tests::serve;
use crate::metrics::Recorder;

/// The agent every fixture enrolls.
pub(crate) const AGENT_ID: &str = "test-agent-hub";

/// Its raw token.
pub(crate) const RAW_TOKEN: &str = "rawtoken";

/// How long a test waits for the hub to reach a state its own API reports (`sessionWait`).
pub(crate) const SESSION_WAIT: Duration = Duration::from_secs(5);

/// How often a wait re-checks its condition (`testsync.PollInterval`).
const POLL: Duration = Duration::from_millis(5);

/// A client socket, as an agent holds it.
pub(crate) type Client = WebSocketStream<TcpStream>;

/// A metric recorder that remembers each agent's connection gauge.
#[derive(Debug, Default)]
pub(crate) struct Gauges {
    connected: Mutex<HashMap<String, bool>>,
}

impl Gauges {
    /// The agent's `runhold_agent_connected`, 0 or 1; 0 when never set.
    pub(crate) fn connected(&self, agent_id: &str) -> u8 {
        u8::from(
            self.connected
                .lock()
                .unwrap()
                .get(agent_id)
                .copied()
                .unwrap_or(false),
        )
    }
}

impl Recorder for Gauges {
    fn set_agent_connected(&self, agent_id: &str, connected: bool) {
        self.connected
            .lock()
            .unwrap()
            .insert(agent_id.to_owned(), connected);
    }

    fn set_agent_last_seen(&self, _agent_id: &str, _seen_at: Timestamp) {}

    fn record_service_restart(&self) {}

    fn record_service_removal(&self) {}

    fn inc_terminal_sessions(&self) {}

    fn dec_terminal_sessions(&self) {}

    fn record_image_scan(&self) {}

    fn record_release_check(&self) {}

    fn record_digest_refresh(&self, _failed: bool) {}

    fn record_prune_run(&self, _failed: bool) {}

    fn add_prune_reclaimed_bytes(&self, _bytes: u64) {}

    fn record_rollback_detected(&self) {}
}

/// What [`setup`] builds (`hubServerOptions`).
#[derive(Debug, Default)]
pub(crate) struct Options {
    /// The probe cadence; the default's when `None`.
    pub(crate) ping: Option<PingConfig>,
    /// Whether the hub publishes on a bus the test can watch.
    pub(crate) with_bus: bool,
}

/// The fixture (`hubServer`).
pub(crate) struct Fixture {
    pub(crate) addr: SocketAddr,
    /// Held so the server outlives the test.
    pub(crate) _server: HttpServer,
    pub(crate) hub: Hub,
    pub(crate) agent_id: &'static str,
    pub(crate) db: SqlitePool,
    pub(crate) bus: Option<Bus>,
    pub(crate) gauges: Arc<Gauges>,
}

/// The SHA-256 digest stored for a raw agent token (difference 10).
pub(crate) fn token_digest(raw: &str) -> String {
    use std::fmt::Write as _;
    Sha256::digest(raw.as_bytes())
        .iter()
        .fold(String::new(), |mut hex, byte| {
            write!(hex, "{byte:02x}").expect("writing to a String");
            hex
        })
}

/// The clock every fixture reads: a fixed base plus tokio's elapsed time.
pub(crate) fn test_clock() -> Arc<dyn Clock> {
    Arc::new(TokioClock::new(
        "2026-11-18T10:00:00Z".parse().expect("a timestamp"),
    ))
}

/// Enrolls `agent_id` with `hostname` and the [`RAW_TOKEN`] credential.
pub(crate) async fn enroll(db: &SqlitePool, agent_id: &str, hostname: &str) {
    sqlx::query(
        "INSERT INTO agents (agent_id, token_hash, hostname, display_name, os, arch, \
         engine_version, swarm_role, enrolled_at) \
         VALUES (?, ?, ?, ?, 'linux', 'amd64', '27.0.0', 'worker', '2026-11-18T09:00:00Z')",
    )
    .bind(agent_id)
    .bind(token_digest(RAW_TOKEN))
    .bind(hostname)
    .bind(hostname)
    .execute(db)
    .await
    .expect("the agent is enrolled");
}

/// A hub on a fresh database with [`AGENT_ID`] enrolled, its connect route served on loopback
/// (`setupHubServer`).
pub(crate) async fn setup(options: Options) -> Fixture {
    let db = memory().await;
    enroll(&db, AGENT_ID, "hub-test-host").await;
    serve_on(db, options).await
}

/// A fresh hub on `db`, whose [`AGENT_ID`] is already enrolled, its connect route served on
/// loopback (`freshHub`): a test can run many rounds, each on a new hub, against one database.
pub(crate) async fn serve_on(db: SqlitePool, options: Options) -> Fixture {
    let bus = options.with_bus.then(Bus::new);
    let gauges = Arc::new(Gauges::default());
    let hub = Hub::new(
        db.clone(),
        bus.clone(),
        test_clock(),
        Arc::clone(&gauges) as Arc<dyn Recorder>,
        options.ping.unwrap_or_default(),
    );
    let connecting = hub.clone();
    let router = axum::Router::new().fallback(move |mut request: Request<Body>| {
        let hub = connecting.clone();
        async move { hub.connect(&mut request).await }
    });
    let (addr, server) = serve(router).await;
    Fixture {
        addr,
        _server: server,
        hub,
        agent_id: AGENT_ID,
        db,
        bus,
        gauges,
    }
}

/// Polls `condition` until it holds, failing after `timeout` (`testsync.WaitFor`).
pub(crate) async fn wait_for(timeout: Duration, what: &str, mut condition: impl FnMut() -> bool) {
    let deadline = Instant::now() + timeout;
    while !condition() {
        assert!(
            Instant::now() < deadline,
            "timed out after {timeout:?} waiting for {what}"
        );
        tokio::time::sleep(POLL).await;
    }
}

impl Fixture {
    /// Dials `/connect` with `authorization`, returning the socket or the HTTP status refused.
    pub(crate) async fn dial_with(&self, authorization: &str) -> Result<Client, u16> {
        let stream = TcpStream::connect(self.addr).await.expect("a connection");
        let mut request = format!("ws://{}/connect", self.addr)
            .into_client_request()
            .expect("a request");
        request
            .headers_mut()
            .insert("authorization", authorization.parse().expect("a header"));
        match tokio_tungstenite::client_async(request, stream).await {
            Ok((client, _)) => Ok(client),
            Err(tokio_tungstenite::tungstenite::Error::Http(response)) => {
                Err(response.status().as_u16())
            }
            Err(error) => panic!("dial: {error}"),
        }
    }

    /// Connects as `agent_id` and sends nothing: the hub has not registered it yet.
    pub(crate) async fn dial_silent(&self, agent_id: &str) -> Client {
        self.dial_with(&format!("Bearer {agent_id}:{RAW_TOKEN}"))
            .await
            .expect("the agent is accepted")
    }

    /// Connects as `agent_id` and sends the hello a session starts with, without waiting for
    /// registration (`dialAgentUnregistered`).
    pub(crate) async fn dial_unregistered(&self, agent_id: &str) -> Client {
        let mut client = self.dial_silent(agent_id).await;
        write(&mut client, &hello(PROTOCOL_VERSION)).await;
        client
    }

    /// Connects as `agent_id` and returns once the hub registered a session other than the one
    /// before the dial (`dialAgent`).
    pub(crate) async fn dial(&self, agent_id: &str) -> Client {
        let previous = self.hub.current_session_id(agent_id);
        let client = self.dial_unregistered(agent_id).await;
        wait_for(SESSION_WAIT, "the hub to register the new session", || {
            let current = self.hub.current_session_id(agent_id);
            current.is_some() && current != previous
        })
        .await;
        client
    }

    /// Waits until the agent has a session (`waitForSession`).
    pub(crate) async fn wait_for_session(&self, agent_id: &str) {
        wait_for(SESSION_WAIT, "the hub to register the session", || {
            self.hub.current_session_id(agent_id).is_some()
        })
        .await;
    }
}

/// Sends `envelope` as a Go agent's `wsjson.Write` would.
pub(crate) async fn write(client: &mut Client, envelope: &Envelope) {
    let text = runhold_protocol::go_json::to_string(envelope).expect("an envelope");
    client
        .send(Message::text(text))
        .await
        .expect("the envelope is written");
}

/// A hello at `protocol_version` from an agent whose engine answers, of this build, so it
/// executes a pinned refresh.
pub(crate) fn hello(protocol_version: i64) -> Envelope {
    envelope(
        MessageType::Hello,
        "hello-1",
        &HelloPayload {
            docker_available: true,
            protocol_version,
            capabilities: vec![CAPABILITY_PINNED_REFRESH.to_owned()],
            ..HelloPayload::default()
        },
    )
}

/// An envelope of `message_type` carrying `payload`.
pub(crate) fn envelope<T: serde::Serialize>(
    message_type: MessageType,
    id: &str,
    payload: &T,
) -> Envelope {
    Envelope::new(message_type, id.to_owned(), GoTime::default(), payload).expect("an envelope")
}

/// The next envelope the hub sent, failing after `timeout`.
pub(crate) async fn read(client: &mut Client, timeout: Duration) -> Envelope {
    loop {
        let message = tokio::time::timeout(timeout, client.next())
            .await
            .expect("an envelope in time")
            .expect("the socket is open")
            .expect("a message");
        if let Message::Text(text) = message {
            return serde_json::from_str(&text).expect("an envelope");
        }
    }
}

/// Whether the hub closed `client` within `timeout`: a close frame, or the connection's end.
pub(crate) async fn closed_within(client: &mut Client, timeout: Duration) -> bool {
    let deadline = Instant::now() + timeout;
    loop {
        match tokio::time::timeout_at(deadline, client.next()).await {
            Err(_) => return false,
            Ok(None | Some(Err(_) | Ok(Message::Close(_)))) => return true,
            Ok(Some(Ok(_))) => {}
        }
    }
}

static PROBES: AtomicU64 = AtomicU64::new(0);

/// A fresh probe ID (`nextSyncProbeID`).
pub(crate) fn probe_id(prefix: &str) -> String {
    format!("{prefix}{}", PROBES.fetch_add(1, Ordering::SeqCst) + 1)
}

/// Returns once the hub has handled every envelope written on `client` before the call
/// (`syncSession`): the read loop handles them in order, and the barrier's result reaches its
/// entry from inside that loop.
pub(crate) async fn sync_session(hub: &Hub, client: &mut Client) {
    let id = probe_id("sync-barrier-");
    let barrier = hub.register_barrier_for_test(&id);
    let raw = serde_json::value::RawValue::from_string("{}".to_owned()).expect("raw");
    write(
        client,
        &Envelope {
            message_type: MessageType::ActionResult,
            id,
            ts: GoTime::default(),
            payload: Some(raw),
        },
    )
    .await;
    let handled = tokio::time::timeout(SESSION_WAIT, barrier.done()).await;
    hub.release_pending(&barrier);
    assert!(
        handled.is_ok(),
        "the hub never handled the sync barrier; was the session closed or superseded?"
    );
}

/// Returns once the agent has no session (`waitSessionGone`).
pub(crate) async fn wait_session_gone(hub: &Hub, agent_id: &str) {
    wait_for(
        SESSION_WAIT,
        &format!("agent {agent_id} to have no current session"),
        || hub.current_session_id(agent_id).is_none(),
    )
    .await;
}

/// A token that fires once the teardown of the agent's current session has finished
/// (`teardownDone`): a terminal sink parked on it, whose disconnect the teardown fires in its
/// terminal sweep. Call it while the session to watch is the current one.
pub(crate) fn teardown_done(
    hub: &Hub,
    agent_id: &str,
) -> service_kit::tokio_util::sync::CancellationToken {
    hub.register_terminal_sink(&probe_id("teardown-probe-"), agent_id)
        .disconnect
}

/// Waits for `token`, failing after [`SESSION_WAIT`] (`waitClosed`).
pub(crate) async fn wait_closed(
    token: &service_kit::tokio_util::sync::CancellationToken,
    what: &str,
) {
    assert!(
        tokio::time::timeout(SESSION_WAIT, token.cancelled())
            .await
            .is_ok(),
        "timed out waiting for {what}"
    );
}

/// The agent's stored status.
pub(crate) async fn status(db: &SqlitePool, agent_id: &str) -> String {
    sqlx::query_scalar("SELECT status FROM agents WHERE agent_id = ?")
        .bind(agent_id)
        .fetch_one(db)
        .await
        .expect("the agent row")
}
