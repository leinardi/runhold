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

//! An agent's life through the whole router: enrollment, the agents list, the agent's socket on
//! `/api/agents/connect`, and what its hello, heartbeat and snapshot change
//! (`internal/server/agent_flow_test.go`).

use std::time::Duration;

use runhold_protocol::wire::{
    Envelope, HelloPayload, InventorySnapshotPayload, MessageType, NodeRecord,
};
use sqlx::SqlitePool;
use tokio::net::TcpStream;
use tokio_tungstenite::client_async;
use tokio_tungstenite::tungstenite::client::IntoClientRequest as _;

use super::*;
use crate::api::Services;
use crate::db::repo::agents;
use crate::db::testing::memory;
use crate::http::server::HttpServer;
use crate::http::server::tests::serve;
use crate::hub::testing::{Client, envelope, write};

const TEST_ENGINE_VERSION: &str = "26.0.0";
const WAIT: Duration = Duration::from_secs(5);
const POLL: Duration = Duration::from_millis(20);

/// A controller of `auth.mode: none` with the bootstrap token, served on a socket
/// (`newLiveServer`).
pub(super) struct Live {
    pub(super) router: axum::Router,
    pub(super) addr: SocketAddr,
    pub(super) db: SqlitePool,
    /// The handlers' services, the hub and the dispatcher among them.
    pub(super) services: Services,
    _server: HttpServer,
}

pub(super) async fn live() -> Live {
    live_on(memory().await).await
}

/// A live controller on `db`, as a restarted controller opens the same database.
pub(super) async fn live_on(db: SqlitePool) -> Live {
    let services = Services::for_tests(db.clone(), crate::http::body::DEADLINE);
    live_with(db, services, |router| router).await
}

/// A live controller on `db` with `services`, its router extended by `extend` (a test's own
/// routes in front of the table).
pub(super) async fn live_with(
    db: SqlitePool,
    services: Services,
    extend: impl FnOnce(axum::Router) -> axum::Router,
) -> Live {
    let router = extend(super::checked(App::new(
        route_table(&TableOptions::default()),
        Authenticator::None,
        services.clone(),
    )));
    let (addr, server) = serve(router.clone()).await;
    Live {
        router,
        addr,
        db,
        services,
        _server: server,
    }
}

impl Live {
    /// Enrolls `test-host` as a manager (`enrollTestAgent`): its ID and token.
    pub(super) async fn enroll(&self) -> (String, String) {
        self.enroll_as("test-host").await
    }

    /// Enrolls `hostname` as a manager: a host enrolls once, so each agent of a test that
    /// connects several needs a hostname of its own.
    pub(super) async fn enroll_as(&self, hostname: &str) -> (String, String) {
        let body = format!(
            r#"{{"hostname":"{hostname}","os":"linux","arch":"amd64","engineVersion":"{TEST_ENGINE_VERSION}","swarmRole":"manager"}}"#
        );
        let answer = send(
            &self.router,
            request("POST", "/api/agents/enroll")
                .header("content-type", "application/json")
                .header(
                    "authorization",
                    format!("Bearer {}", Services::TEST_BOOTSTRAP),
                )
                .body(Body::from(body))
                .expect("a request"),
        )
        .await;
        assert_eq!(answer.status, StatusCode::CREATED, "{}", answer.body);
        let enrolled: Value = serde_json::from_str(&answer.body).expect("JSON");
        let text = |key: &str| enrolled[key].as_str().expect("a field").to_owned();
        (text("agentId"), text("agentToken"))
    }

    /// `GET /api/agents`, decoded.
    pub(super) async fn agents(&self) -> Vec<Value> {
        let answer = call(&self.router, "GET", "/api/agents").await;
        assert_eq!(answer.status, StatusCode::OK);
        serde_json::from_str(&answer.body).expect("an array")
    }

    /// `GET /api/nodes`, decoded.
    pub(super) async fn nodes(&self) -> Vec<Value> {
        let answer = call(&self.router, "GET", "/api/nodes").await;
        assert_eq!(answer.status, StatusCode::OK);
        serde_json::from_str(&answer.body).expect("an array")
    }

    /// Opens the agent's socket on `/api/agents/connect` (`dialTestAgent`).
    pub(super) async fn dial(&self, agent_id: &str, token: &str) -> Client {
        self.dial_status(agent_id, token)
            .await
            .unwrap_or_else(|status| panic!("the upgrade was refused with {status}"))
    }

    /// Opens the agent's socket, or returns the status the upgrade was refused with.
    pub(super) async fn dial_status(&self, agent_id: &str, token: &str) -> Result<Client, u16> {
        let stream = TcpStream::connect(self.addr).await.expect("a connection");
        let mut request = format!("ws://{}/api/agents/connect", self.addr)
            .into_client_request()
            .expect("a request");
        request.headers_mut().insert(
            "authorization",
            format!("Bearer {agent_id}:{token}")
                .parse()
                .expect("a header"),
        );
        match client_async(request, stream).await {
            Ok((client, _)) => Ok(client),
            Err(tokio_tungstenite::tungstenite::Error::Http(response)) => {
                Err(response.status().as_u16())
            }
            Err(error) => panic!("dial: {error}"),
        }
    }
}

/// Opens the agent's socket and says the hello a session starts with.
impl Live {
    pub(super) async fn connect(&self, agent_id: &str, token: &str) -> Client {
        let mut client = self.dial(agent_id, token).await;
        crate::hub::testing::write(
            &mut client,
            &crate::hub::testing::hello(runhold_protocol::wire::PROTOCOL_VERSION),
        )
        .await;
        client
    }
}

/// Sends the empty, complete Compose declarations every agent publishes once connected: without
/// them no removal verdict of the agent's can be safe.
pub(super) async fn declare_no_compose(live: &Live, client: &mut Client) {
    let collected_at: runhold_protocol::go_json::GoTime = serde_json::from_value(Value::String(
        crate::db::stamp::rfc3339(live.services.clock.now()),
    ))
    .expect("a time");
    let snapshot = runhold_protocol::wire::ComposeProjectsSnapshot {
        version: runhold_protocol::wire::COMPOSE_PROJECTS_SNAPSHOT_VERSION,
        generation: 1,
        collected_at,
        complete: true,
        ..runhold_protocol::wire::ComposeProjectsSnapshot::default()
    };
    crate::hub::testing::write(
        client,
        &crate::hub::testing::envelope(
            MessageType::ComposeProjectsSnapshot,
            "compose-1",
            &snapshot,
        ),
    )
    .await;
}

/// Returns once the hub has registered a session for `agent_id`.
pub(super) async fn wait_registered(live: &Live, agent_id: &str) {
    crate::hub::testing::wait_for(WAIT, "the hub to register the session", || {
        live.services.hub.current_session_id(agent_id).is_some()
    })
    .await;
}

/// Polls `check` until it holds, failing after [`WAIT`] (`assert.Eventually`).
pub(super) async fn eventually<F, R>(what: &str, mut check: F)
where
    F: FnMut() -> R,
    R: std::future::Future<Output = bool>,
{
    let deadline = tokio::time::Instant::now() + WAIT;
    while !check().await {
        assert!(tokio::time::Instant::now() < deadline, "{what}");
        tokio::time::sleep(POLL).await;
    }
}

fn hello(hostname: &str, docker_available: bool, self_node_id: &str) -> HelloPayload {
    HelloPayload {
        hostname: hostname.to_owned(),
        os: "linux".to_owned(),
        arch: "amd64".to_owned(),
        engine_version: TEST_ENGINE_VERSION.to_owned(),
        swarm_role: "manager".to_owned(),
        docker_available,
        self_node_id: self_node_id.to_owned(),
        protocol_version: runhold_protocol::wire::PROTOCOL_VERSION,
        ..HelloPayload::default()
    }
}

/// Go: `TestAgentEnrollAndList`
#[tokio::test]
async fn agent_enroll_and_list() {
    let live = live().await;
    let (agent_id, _) = live.enroll().await;
    let agents = live.agents().await;
    assert_eq!(agents.len(), 1);
    assert_eq!(agents[0]["agentId"], agent_id.as_str());
    assert_eq!(agents[0]["hostname"], "test-host");
}

/// Go: `TestAgentDisplayNameFromHostname`
#[tokio::test]
async fn agent_display_name_from_hostname() {
    let live = live().await;
    let (agent_id, token) = live.enroll().await;
    let display_name = |agents: &[Value]| {
        assert_eq!(agents.len(), 1);
        assert_eq!(agents[0]["agentId"], agent_id.as_str());
        agents[0]["displayName"]
            .as_str()
            .expect("a name")
            .to_owned()
    };
    assert_eq!(
        display_name(&live.agents().await),
        "test-host",
        "an agent enrolls named by its host, not blank"
    );
    let mut client = live.dial(&agent_id, &token).await;
    let hello = hello("test-host-renamed", true, "");
    write(
        &mut client,
        &envelope(MessageType::Hello, "hello-1", &hello),
    )
    .await;
    eventually("hello never updated the hostname", || async {
        let agents = live.agents().await;
        agents.len() == 1 && agents[0]["hostname"] == "test-host-renamed"
    })
    .await;
    assert_eq!(
        display_name(&live.agents().await),
        "test-host",
        "a later hello must not overwrite the name the console already had"
    );
}

/// Go: `TestAgentDisplayNameFilledByHello`
#[tokio::test]
async fn agent_display_name_filled_by_hello() {
    let live = live().await;
    let (raw, digest) = crate::auth::agent_token::generate().expect("a token");
    let agent_id = uuid::Uuid::new_v4().to_string();
    agents::insert_agent(
        &live.db,
        &agents::InsertAgent {
            agent_id: &agent_id,
            token_hash: &digest,
            hostname: "",
            display_name: "",
            os: "linux",
            arch: "amd64",
            engine_version: TEST_ENGINE_VERSION,
            swarm_role: "manager",
            enrolled_at: "2026-11-18T09:00:00Z".parse().expect("a time"),
        },
    )
    .await
    .expect("an agent");
    let seeded = agents::get_agent_by_id(&live.db, &agent_id)
        .await
        .expect("a query")
        .expect("the agent");
    assert!(
        seeded.display_name.is_empty(),
        "the seeded row must start unnamed for this to prove anything"
    );
    let mut client = live.dial(&agent_id, &raw).await;
    let hello = hello("pollux", true, "");
    write(
        &mut client,
        &envelope(MessageType::Hello, "hello-1", &hello),
    )
    .await;
    eventually(
        "an unnamed agent was never named by the hostname in its hello",
        || async {
            agents::get_agent_by_id(&live.db, &agent_id)
                .await
                .ok()
                .flatten()
                .is_some_and(|agent| agent.display_name == "pollux")
        },
    )
    .await;
    let agents = live.agents().await;
    assert_eq!(agents.len(), 1);
    assert_eq!(agents[0]["agentId"], agent_id.as_str());
    assert_eq!(agents[0]["displayName"], "pollux");
}

/// Go: `TestAgentHeartbeatUpdatesLastSeen`
#[tokio::test]
async fn agent_heartbeat_updates_last_seen() {
    let live = live().await;
    let (agent_id, token) = live.enroll().await;
    let mut client = live.dial(&agent_id, &token).await;
    let hello = hello("test-host", false, "");
    write(
        &mut client,
        &envelope(MessageType::Hello, "hello-1", &hello),
    )
    .await;
    // Go sends the heartbeat with no payload.
    let heartbeat = Envelope {
        message_type: MessageType::Heartbeat,
        id: "beat-1".to_owned(),
        ts: runhold_protocol::go_json::GoTime::default(),
        payload: None,
    };
    write(&mut client, &heartbeat).await;
    eventually("the heartbeat never set lastSeenAt", || async {
        live.agents()
            .await
            .iter()
            .any(|agent| agent["agentId"] == agent_id.as_str() && agent["lastSeenAt"].is_string())
    })
    .await;
}

/// Go: `TestInventorySnapshotPopulatesNodes`
#[tokio::test]
async fn inventory_snapshot_populates_nodes() {
    let live = live().await;
    let (agent_id, token) = live.enroll().await;
    let mut client = live.dial(&agent_id, &token).await;
    // Docker must be available: node binding reads an unavailable report as unknown, whatever
    // the node ID.
    let hello = hello("manager-1", true, "node-aaa");
    write(
        &mut client,
        &envelope(MessageType::Hello, "hello-1", &hello),
    )
    .await;
    let node =
        |node_id: &str, hostname: &str, role: &str, manager_status: &str, addr: &str| NodeRecord {
            node_id: node_id.to_owned(),
            hostname: hostname.to_owned(),
            role: role.to_owned(),
            availability: "active".to_owned(),
            status: "ready".to_owned(),
            manager_status: manager_status.to_owned(),
            engine_version: TEST_ENGINE_VERSION.to_owned(),
            os: "linux".to_owned(),
            arch: "amd64".to_owned(),
            addr: addr.to_owned(),
            ..NodeRecord::default()
        };
    let snapshot = InventorySnapshotPayload {
        collected_at: "2026-11-18T10:00:00Z".to_owned(),
        nodes: Some(vec![
            node("node-aaa", "manager-1", "manager", "leader", "10.0.0.1"),
            node("node-bbb", "worker-1", "worker", "", "10.0.0.2"),
        ]),
        ..InventorySnapshotPayload::default()
    };
    write(
        &mut client,
        &envelope(MessageType::InventorySnapshot, "snapshot-1", &snapshot),
    )
    .await;
    eventually("the snapshot never wrote both nodes", || async {
        live.nodes().await.len() == 2
    })
    .await;
    // By hostname: manager-1 before worker-1.
    let listed = live.nodes().await;
    let manager = &listed[0];
    assert_eq!(manager["nodeId"], "node-aaa");
    assert_eq!(manager["hostname"], "manager-1");
    assert_eq!(manager["role"], "manager");
    assert_eq!(manager["availability"], "active");
    assert_eq!(manager["status"], "ready");
    assert_eq!(manager["managerStatus"], "leader");
    assert_eq!(manager["agentId"], agent_id.as_str());
    assert!(manager["lastSeenAt"].is_string(), "{manager}");
    let worker = &listed[1];
    assert_eq!(worker["nodeId"], "node-bbb");
    assert_eq!(worker["hostname"], "worker-1");
    assert_eq!(worker["role"], "worker");
    assert_eq!(worker["managerStatus"], Value::Null);
}
