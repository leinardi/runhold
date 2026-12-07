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

//! The agent's session with the controller (`internal/transport/agent`): one WebSocket, dialled
//! again with a 1–60 s backoff whenever it ends, carrying the hello, the heartbeat, the
//! inventory, the declared Compose projects and the answers to the controller's requests.

use std::sync::Arc;
use std::time::Duration;

use clock::Clock;
use futures_util::StreamExt as _;
use runhold_docker::CallContext;
use runhold_protocol::wire::{
    ActionRequestPayload, Envelope, HelloPayload, Message, MessageType, PingPayload,
};
use rustls::ClientConfig;
use tokio::task::JoinSet;

pub use self::beat::DiskSampler;
use self::beat::{Beat, Telemetry};
pub use self::compose::ComposeReporter;
pub use self::executor::Executor;
#[cfg(test)]
pub use self::executor::NoActions;
pub use self::routes::Sessions;
use self::socket::{Bearer, Dial, Read, Writer};
use crate::collector::Collector;
use crate::health::Probe;
use crate::outbound::Outbound;

mod beat;
mod compose;
mod executor;
mod routes;
mod socket;

const BACKOFF_MIN: Duration = Duration::from_secs(1);
const BACKOFF_MAX: Duration = Duration::from_secs(60);

/// The path the agent connects to.
const CONNECT_PATH: &str = "/api/agents/connect";

/// Who the agent is to the controller, and where the controller is.
#[derive(Clone)]
pub struct Endpoint {
    /// `controller.url`.
    pub controller_url: String,
    /// The agent's ID, from its state file.
    pub agent_id: String,
    /// Its token, from the same file.
    pub token: String,
    /// The TLS settings enrollment uses too.
    pub tls: Arc<ClientConfig>,
}

impl std::fmt::Debug for Endpoint {
    fn fmt(&self, formatter: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        formatter
            .debug_struct("Endpoint")
            .field("controller_url", &self.controller_url)
            .field("agent_id", &self.agent_id)
            .finish_non_exhaustive()
    }
}

/// The controller link; cheap to clone.
#[derive(Clone)]
pub struct Link {
    shared: Arc<Shared>,
}

impl std::fmt::Debug for Link {
    fn fmt(&self, formatter: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        formatter
            .debug_struct("Link")
            .field("url", &self.shared.dial.url)
            .finish_non_exhaustive()
    }
}

struct Shared {
    dial: Dial,
    beat: Beat,
    collector: Collector,
    executor: Arc<dyn Executor>,
    sessions: Sessions,
    clock: Arc<dyn Clock>,
}

/// What a [`Link`] is built from; the optional parts go through its `with_*` methods.
pub struct LinkBuilder {
    endpoint: Endpoint,
    beat: Beat,
    collector: Collector,
    executor: Arc<dyn Executor>,
    sessions: Sessions,
    clock: Arc<dyn Clock>,
}

impl std::fmt::Debug for LinkBuilder {
    fn fmt(&self, formatter: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        formatter
            .debug_struct("LinkBuilder")
            .field("endpoint", &self.endpoint)
            .finish_non_exhaustive()
    }
}

impl LinkBuilder {
    /// Installs the Compose reporter. An agent without one never reports a capability or a
    /// declared set, and the controller keeps what it last said.
    #[must_use]
    pub fn with_compose(mut self, reporter: Arc<dyn ComposeReporter>) -> Self {
        self.beat.compose = Some(reporter);
        self
    }

    /// Sets the heartbeat cadence; zero keeps the 30 s default.
    #[must_use]
    pub const fn with_heartbeat_interval(mut self, interval: Duration) -> Self {
        self.beat.heartbeat_interval = interval;
        self
    }

    /// Installs the disk sampler and its cadence; a zero interval disables sampling, and the
    /// agent then never reports a reading.
    #[must_use]
    pub fn with_disk_telemetry(
        mut self,
        sampler: Arc<dyn DiskSampler>,
        interval: Duration,
    ) -> Self {
        if !interval.is_zero() {
            self.beat.telemetry = Some(Telemetry { sampler, interval });
        }
        self
    }

    /// The link.
    #[must_use]
    pub fn build(self) -> Link {
        let Endpoint {
            controller_url,
            agent_id,
            token,
            tls,
        } = self.endpoint;
        Link {
            shared: Arc::new(Shared {
                dial: Dial {
                    url: format!("{controller_url}{CONNECT_PATH}"),
                    bearer: Bearer::new(&agent_id, &token),
                    tls,
                },
                beat: self.beat,
                collector: self.collector,
                executor: self.executor,
                sessions: self.sessions,
                clock: self.clock,
            }),
        }
    }
}

impl Link {
    /// A link for `endpoint` starting from `hello`, its probe-derived fields kept current by
    /// `probe`, with the inventory from `collector` and the requests answered by `executor`.
    #[must_use]
    pub fn builder(
        endpoint: Endpoint,
        hello: HelloPayload,
        probe: Probe,
        collector: Collector,
        executor: Arc<dyn Executor>,
        sessions: Sessions,
        clock: Arc<dyn Clock>,
    ) -> LinkBuilder {
        LinkBuilder {
            endpoint,
            beat: Beat::new(probe, hello, Arc::clone(&clock)),
            collector,
            executor,
            sessions,
            clock,
        }
    }

    /// Connects and reconnects until `cx` ends. The backoff doubles from 1 s to 60 s and is never
    /// reset, as Go's.
    pub async fn run(&self, cx: &CallContext) {
        let mut backoff = BACKOFF_MIN;
        loop {
            let ended = self.connect(cx).await;
            if cx.err().is_some() {
                return;
            }
            if let Err(error) = ended {
                tracing::warn!(err = error, retry_in = ?backoff, "agent transport disconnected");
            }
            tokio::select! {
                _ = cx.done() => return,
                () = tokio::time::sleep(backoff) => {}
            }
            backoff = (backoff * 2).min(BACKOFF_MAX);
        }
    }

    /// One session: the hello, then the collector, the heartbeat, the declarations and the
    /// sampler beside the read loop. The collector or the heartbeat ending ends the session, and
    /// the session ending stops and waits for everything it started.
    async fn connect(&self, cx: &CallContext) -> Result<(), String> {
        let shared = &self.shared;
        let socket = socket::dial(cx, &shared.dial)
            .await
            .map_err(|error| format!("dial controller: {error}"))?;
        tracing::info!(url = shared.dial.url, "connected to controller");
        let session = cx.with_cancel();
        let (sink, mut stream) = socket.split();
        let writer = Writer::new(sink, session.clone(), Arc::clone(&shared.clock));
        let outbound = writer.outbound();
        let mut tasks = JoinSet::new();
        let mut actions = InFlight::default();
        let hello = outbound
            .send(Message::Hello(shared.beat.current_hello()))
            .await;
        let ended = if let Err(error) = hello {
            Err(format!("send hello: {error}"))
        } else {
            self.start(&mut tasks, &session, &outbound);
            self.read_loop(&session, &mut stream, &writer, &mut actions)
                .await
        };
        session.cancel();
        // The connection going away ends every terminal session: no process may outlive the
        // controller's ability to reach it. Their teardowns run on; the shutdown drain waits.
        shared.sessions.terminals.stop_all();
        while tasks.join_next().await.is_some() {}
        actions.wait().await;
        ended
    }

    fn start(&self, tasks: &mut JoinSet<()>, session: &CallContext, outbound: &Outbound) {
        let spawn = |tasks: &mut JoinSet<()>, ends_session: bool, work: Work| {
            let (link, session, outbound) = (self.clone(), session.clone(), outbound.clone());
            tasks.spawn(async move {
                let beat = &link.shared.beat;
                match work {
                    Work::Collector => link.shared.collector.run(&session, &outbound).await,
                    Work::Heartbeat => beat.heartbeat_loop(&session, &outbound).await,
                    // Per session, from generation 1: the controller compares generations within
                    // one session only.
                    Work::Declarations => beat.declarations_loop(&session, &outbound).await,
                    Work::Telemetry => beat.telemetry_loop(&session).await,
                }
                if ends_session {
                    session.cancel();
                }
            });
        };
        spawn(tasks, true, Work::Collector);
        spawn(tasks, true, Work::Heartbeat);
        spawn(tasks, false, Work::Declarations);
        spawn(tasks, false, Work::Telemetry);
    }

    async fn read_loop(
        &self,
        session: &CallContext,
        stream: &mut futures_util::stream::SplitStream<socket::Socket>,
        writer: &Arc<Writer>,
        actions: &mut InFlight,
    ) -> Result<(), String> {
        loop {
            match socket::read(session, stream).await? {
                Read::Closed => {
                    // The controller ended it (a restart closes with 1001): an orderly end, not a
                    // transport fault, but still worth a line before the backoff's silence. A
                    // session this agent ended itself has nothing to report.
                    if session.err().is_none() {
                        tracing::info!("controller closed the session");
                    }
                    return Ok(());
                }
                // Not a fault of the link's: the backoff spaces the retries, and an agent at the
                // wrong version keeps saying why until it is replaced.
                Read::Refused(reason) => {
                    tracing::error!(reason, "controller refused the session");
                    return Ok(());
                }
                Read::Envelope(envelope) => {
                    self.handle_incoming(session, &envelope, writer, actions)
                        .await;
                }
            }
        }
    }

    async fn handle_incoming(
        &self,
        session: &CallContext,
        envelope: &Envelope,
        writer: &Arc<Writer>,
        actions: &mut InFlight,
    ) {
        let sessions = &self.shared.sessions;
        match envelope.message_type {
            MessageType::ActionRequest => {
                let request: ActionRequestPayload = match envelope.payload() {
                    Ok(request) => request,
                    Err(error) => {
                        tracing::warn!(err = %error, "unmarshal action request");
                        return;
                    }
                };
                if sessions.serve(session, &request, &writer.outbound()).await {
                    return;
                }
                // Off the read loop, its result in an envelope carrying the request's ID.
                let (link, session, reply) =
                    (self.clone(), session.clone(), writer.reply_to(&envelope.id));
                actions.spawn(async move {
                    let operation_id = request.operation_id.clone();
                    let result = link.shared.executor.execute(&session, request).await;
                    if let Err(error) = reply.send(Message::ActionResult(result)).await {
                        tracing::warn!(operation_id, err = %error, "send action result");
                    }
                });
            }
            MessageType::TerminalInput => sessions.terminal_input(envelope).await,
            MessageType::TerminalResize => sessions.terminal_resize(session, envelope).await,
            MessageType::Ping => handle_ping(envelope, &writer.reply_to(&envelope.id)).await,
            // The controller never sends the agent-originated types.
            MessageType::Hello
            | MessageType::Heartbeat
            | MessageType::InventorySnapshot
            | MessageType::InventoryDelta
            | MessageType::DockerEvent
            | MessageType::ActionResult
            | MessageType::LogsChunk
            | MessageType::LogsEnd
            | MessageType::TerminalOutput
            | MessageType::TerminalStarted
            | MessageType::TerminalEnd
            | MessageType::Error
            | MessageType::ComposeProjectsSnapshot
            | MessageType::Pong
            | MessageType::Unknown(_) => {}
        }
    }
}

/// The action requests a session is running. Go runs each in a goroutine that leaves nothing
/// behind; a `JoinSet` keeps a finished task until it is joined, so each spawn first reaps the
/// finished ones, and a long session holds only what is still running and what ended since the
/// last request.
#[derive(Default)]
struct InFlight(JoinSet<()>);

impl InFlight {
    fn spawn(&mut self, task: impl Future<Output = ()> + Send + 'static) {
        while self.0.try_join_next().is_some() {}
        self.0.spawn(task);
    }

    /// Waits for every request still running, once the session is cancelled.
    async fn wait(&mut self) {
        while self.0.join_next().await.is_some() {}
    }

    #[cfg(test)]
    fn len(&self) -> usize {
        self.0.len()
    }
}

/// Which of a session's tasks to start.
enum Work {
    Collector,
    Heartbeat,
    Declarations,
    Telemetry,
}

/// Answers the controller's liveness probe from the read loop itself, without touching Docker:
/// routing it through anything that can block would turn a slow daemon into a closed session.
/// An unreadable payload is still a ping; the echoed envelope ID is what proves liveness.
async fn handle_ping(envelope: &Envelope, reply: &Outbound) {
    let ping: PingPayload = envelope.payload().unwrap_or_default();
    if let Err(error) = reply.send(Message::Pong(ping)).await {
        tracing::warn!(err = %error, "send pong");
    }
}

#[cfg(test)]
mod tests;
