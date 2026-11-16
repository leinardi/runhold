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

//! Container terminal sessions (`internal/agent/termsession`): a TTY exec per session, its shell
//! chosen by probing candidates, its output as `terminal.output` frames, and exactly one
//! `terminal.end` saying what became of the process. Nothing a session's container declares is
//! changed; the session is a process in it, and its end makes sure that process is gone.

mod negotiate;
mod runner;
mod teardown;

use std::collections::HashMap;
use std::sync::{Arc, Mutex, MutexGuard};
use std::time::Duration;

use runhold_docker::CallContext;
use runhold_protocol::wire::{
    Message, TERMINAL_FINAL_INSPECT_BUDGET, TERMINAL_TEARDOWN_BUDGET, TerminalEndPayload,
    TerminalStartParams, TerminalStartedPayload,
};
use tokio::io::{AsyncWriteExt as _, WriteHalf};
use tokio::sync::watch;

use self::negotiate::{not_started_end, shell_probes};
use self::runner::ExecIo as Io;
pub use self::runner::{ExecIo, ExecRunner, Started};
use self::teardown::Running;
use crate::outbound::Outbound;

/// The variable every session exec carries, set to the session ID (`sessionMarkerEnv`): how a
/// teardown finds the session's processes from inside the container.
const SESSION_MARKER_ENV: &str = "RUNHOLD_TERM_SESSION";

/// The waits a session's end is made of (`timing`). One set ships; tests shorten them.
#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub struct Timing {
    /// Bounds a session's end, from end-of-transmission to the last wait's inspect; with
    /// `final_inspect` it is the wire's `TERMINAL_END_BUDGET`, which the controller's own wait
    /// is derived from.
    pub teardown: Duration,
    /// Bounds the one inspect made after the teardown ran out without an answer.
    pub final_inspect: Duration,
    /// How long a shell is given to exit on end-of-transmission before it is signalled.
    pub eot_grace: Duration,
    /// How long it is given to exit on the hangup.
    pub hangup_grace: Duration,
    /// How long an exec whose output ended is given for the engine to record its exit.
    pub exit_settle: Duration,
    /// How often a wait re-inspects the exec.
    pub poll: Duration,
    /// Bounds shell negotiation, which does not run on the connection's context.
    pub negotiate: Duration,
}

impl Default for Timing {
    fn default() -> Self {
        Self {
            teardown: TERMINAL_TEARDOWN_BUDGET,
            final_inspect: TERMINAL_FINAL_INSPECT_BUDGET,
            eot_grace: Duration::from_secs(1),
            hangup_grace: Duration::from_secs(1),
            exit_settle: Duration::from_secs(1),
            poll: Duration::from_millis(50),
            negotiate: Duration::from_secs(30),
        }
    }
}

/// The write side of a session's exec connection, shared by stdin and the teardown.
type Writer = Arc<tokio::sync::Mutex<WriteHalf<Box<dyn Io>>>>;

/// One session (`session`).
struct Session {
    /// Cancelled when the session is asked to end; a child of the connection's context, so a
    /// disconnect is a request to end like any other.
    stop: CallContext,
    /// The exec, once negotiated.
    live: Mutex<Option<Live>>,
    /// The size last requested, the start's or a resize's since; held while it is applied, so
    /// two requests reach the engine in the order they were made. A resize arriving during
    /// negotiation is remembered here and applied once the exec exists.
    size: tokio::sync::Mutex<(u16, u16)>,
}

#[derive(Clone)]
struct Live {
    writer: Writer,
    exec_id: String,
}

impl Session {
    fn stop_requested(&self) -> bool {
        self.stop.err().is_some()
    }

    #[expect(clippy::expect_used, reason = "lock poisoning is fatal")]
    fn live(&self) -> Option<Live> {
        self.live.lock().expect("session lock poisoned").clone()
    }

    #[expect(clippy::expect_used, reason = "lock poisoning is fatal")]
    fn set_live(&self, live: Live) {
        *self.live.lock().expect("session lock poisoned") = Some(live);
    }
}

/// The terminal sessions this agent runs, by session ID (`termsession.Manager`). A cheap handle.
#[derive(Clone)]
pub struct Terminals {
    shared: Arc<Shared>,
}

impl std::fmt::Debug for Terminals {
    fn fmt(&self, formatter: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        formatter.debug_struct("Terminals").finish_non_exhaustive()
    }
}

struct Shared {
    runner: Arc<dyn ExecRunner>,
    timing: Timing,
    sessions: Mutex<HashMap<String, Arc<Session>>>,
    /// The sessions' tasks still running, teardowns included, so an exiting agent can let them
    /// finish.
    running: watch::Sender<usize>,
}

/// Counts one session task for as long as it lives.
struct Tracked(watch::Sender<usize>);

impl Tracked {
    fn new(running: &watch::Sender<usize>) -> Self {
        running.send_modify(|count| *count += 1);
        Self(running.clone())
    }
}

impl Drop for Tracked {
    fn drop(&mut self) {
        self.0.send_modify(|count| *count -= 1);
    }
}

impl Terminals {
    /// Sessions run through `runner`.
    #[must_use]
    pub fn new(runner: Arc<dyn ExecRunner>) -> Self {
        Self::with_timing(runner, Timing::default())
    }

    /// The same, with `timing`'s waits.
    #[must_use]
    pub fn with_timing(runner: Arc<dyn ExecRunner>, timing: Timing) -> Self {
        Self {
            shared: Arc::new(Shared {
                runner,
                timing,
                sessions: Mutex::new(HashMap::new()),
                running: watch::Sender::new(0),
            }),
        }
    }

    #[expect(clippy::expect_used, reason = "lock poisoning is fatal")]
    fn sessions(&self) -> MutexGuard<'_, HashMap<String, Arc<Session>>> {
        self.shared
            .sessions
            .lock()
            .expect("terminal sessions lock poisoned")
    }

    fn session(&self, session_id: &str) -> Option<Arc<Session>> {
        self.sessions().get(session_id).cloned()
    }

    /// Starts a session in `container` under `session_id`, and returns at once. It runs
    /// `params.cmd` when set, otherwise probes the candidates in order; `terminal.started` once a
    /// shell runs, `terminal.output` as it writes, exactly one `terminal.end`. A stop, or `cx`
    /// ending, ends it and its process.
    pub fn start(
        &self,
        cx: &CallContext,
        session_id: &str,
        container: &str,
        params: TerminalStartParams,
        outbound: Outbound,
    ) {
        let session = Arc::new(Session {
            stop: cx.with_cancel(),
            live: Mutex::new(None),
            size: tokio::sync::Mutex::new((params.cols, params.rows)),
        });
        self.sessions()
            .insert(session_id.to_owned(), Arc::clone(&session));
        let tracked = Tracked::new(&self.shared.running);
        let (terminals, cx) = (self.clone(), cx.clone());
        let (session_id, container) = (session_id.to_owned(), container.to_owned());
        tokio::spawn(async move {
            let _tracked = tracked;
            terminals
                .run(&cx, &session, &session_id, &container, &params, &outbound)
                .await;
            terminals.sessions().remove(&session_id);
        });
    }

    /// Asks the session to end, and returns at once; nothing when there is none or it is already
    /// ending. Its own task tears it down: only that task knows how far the exec got, and this is
    /// called from the inbound dispatch, which a wait on the engine would hold up.
    pub fn stop(&self, session_id: &str) {
        if let Some(session) = self.session(session_id) {
            session.stop.cancel();
        }
    }

    /// Asks every session to end.
    pub fn stop_all(&self) {
        for session in self.sessions().values() {
            session.stop.cancel();
        }
    }

    /// Waits for every session's task to end, teardowns included, or for `cx` to end. An agent
    /// exiting calls it after [`Terminals::stop_all`]: a teardown cut off by the exit leaves its
    /// shell behind.
    ///
    /// # Errors
    ///
    /// `wait for terminal sessions to end: <why>` when `cx` ends first.
    pub async fn wait(&self, cx: &CallContext) -> Result<(), String> {
        let mut running = self.shared.running.subscribe();
        tokio::select! {
            why = cx.done() => Err(format!("wait for terminal sessions to end: {why}")),
            _ = running.wait_for(|count| *count == 0) => Ok(()),
        }
    }

    /// Writes `data` to the session's stdin; nothing when there is no session or it has not
    /// started yet.
    pub async fn input(&self, session_id: &str, data: &[u8]) {
        let Some(live) = self.session(session_id).and_then(|session| session.live()) else {
            return;
        };
        let mut writer = live.writer.lock().await;
        if let Err(error) = writer.write_all(data).await {
            tracing::warn!(session_id, err = %error, "termsession: write stdin");
        }
    }

    /// Resizes the session's TTY; nothing when there is no session. A resize during
    /// negotiation is remembered and applied once the exec exists: the browser may well have
    /// sized its terminal while the candidates were probed.
    pub async fn resize(&self, cx: &CallContext, session_id: &str, cols: u16, rows: u16) {
        let Some(session) = self.session(session_id) else {
            return;
        };
        let mut size = session.size.lock().await;
        *size = (cols, rows);
        let Some(live) = session.live() else {
            return;
        };
        if let Err(error) = self
            .shared
            .runner
            .exec_resize(cx, &live.exec_id, u32::from(cols), u32::from(rows))
            .await
        {
            tracing::warn!(session_id, err = %error, "termsession: resize");
        }
    }

    async fn run(
        &self,
        cx: &CallContext,
        session: &Session,
        session_id: &str,
        container: &str,
        params: &TerminalStartParams,
        outbound: &Outbound,
    ) {
        // Negotiation does not run on the connection's context: cancelling an exec create or
        // attach part-way can leave a process on the engine with no handle left to end it. A
        // stop is seen between candidates instead, and an exec that did start is ended properly.
        let negotiating = CallContext::new().with_timeout(self.shared.timing.negotiate);
        let negotiated = self
            .negotiate(&negotiating, session, session_id, container, params)
            .await;
        negotiating.cancel();
        let negotiated = match negotiated {
            Ok(negotiated) => negotiated,
            Err((why, tried)) => {
                send_end(not_started_end(session_id, params, &tried, why), outbound).await;
                return;
            }
        };
        let (reader, writer) = tokio::io::split(negotiated.stream);
        let writer: Writer = Arc::new(tokio::sync::Mutex::new(writer));
        session.set_live(Live {
            writer: Arc::clone(&writer),
            exec_id: negotiated.exec_id.clone(),
        });
        // A stop that arrived during negotiation still finds a started process, and it gets the
        // whole teardown: closing the stream alone would leave the shell running.
        if !session.stop_requested() {
            self.apply_size(cx, session, session_id, &negotiated.exec_id)
                .await;
            let started = TerminalStartedPayload {
                session_id: session_id.to_owned(),
                shell: negotiated.shell.clone(),
                tried: shell_probes(params, &negotiated.tried, true),
            };
            if let Err(error) = outbound.send(Message::TerminalStarted(started)).await {
                tracing::warn!(session_id, err = %error, "termsession: send started");
            }
        }
        let running = Running {
            session,
            session_id,
            container,
            exec_id: &negotiated.exec_id,
            writer,
        };
        let end = self.attend(&running, reader, outbound).await;
        send_end(end, outbound).await;
    }

    /// Sizes the TTY to the size last requested, once the exec exists (`applySize`): the size
    /// set at attach races the engine starting the process, and the browser may have resized
    /// during negotiation.
    async fn apply_size(
        &self,
        cx: &CallContext,
        session: &Session,
        session_id: &str,
        exec_id: &str,
    ) {
        let size = session.size.lock().await;
        let (cols, rows) = *size;
        if cols == 0 || rows == 0 {
            return;
        }
        if let Err(error) = self
            .shared
            .runner
            .exec_resize(cx, exec_id, u32::from(cols), u32::from(rows))
            .await
        {
            // Best-effort, as at attach: a shell that cannot be sized is still a usable shell.
            tracing::debug!(session_id, err = %error, "termsession: apply size");
        }
    }

    /// Whether the session is still tracked: its task has not finished.
    #[cfg(test)]
    fn has(&self, session_id: &str) -> bool {
        self.session(session_id).is_some()
    }
}

async fn send_end(end: TerminalEndPayload, outbound: &Outbound) {
    let session_id = end.session_id.clone();
    if let Err(error) = outbound.send(Message::TerminalEnd(end)).await {
        tracing::warn!(session_id, err = %error, "termsession: send end frame");
    }
}

#[cfg(test)]
mod tests;
