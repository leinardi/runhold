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

//! A session's actor (`session.go`): the one task that changes the session's state, so every
//! rule about ordering (an attach replacing an attachment, input admitted before or after it, a
//! control frame's offset) is decided at one point rather than defended with locks.
//!
//! ```text
//! predispatch ─▶ starting ─▶ attached ⇄ detached ─▶ ending ─▶ ended
//! ```
//!
//! Predispatch is the window before the start reaches the hub: no frame can arrive, but a close
//! can, so the actor exists to be told. Ending means a stop was queued for the agent and its own
//! `terminal.end` is awaited, briefly, so the record can say what happened.

use std::sync::Arc;

use jiff::Timestamp;
use runhold_protocol::wire::{
    Envelope, MessageType, ProcessOutcome, TerminalOutputPayload, TerminalShellProbe,
    TerminalStartedPayload,
};
use service_kit::tokio_util::sync::CancellationToken;
use tokio::sync::{mpsc, oneshot};
use tokio::time::Instant;

use super::attachment::{Attachment, AttachmentState, Frame};
use super::envelopes;
use super::output_log::OutputLog;
use super::reason;
use super::timers::{Timers, at, bound};
use super::{
    AttachParams, Dispatch, Facts, Inner, Owner, SessionInfo, SessionState, TerminalError,
};
use crate::hub::terminal::Frames;

mod attach;
mod outbound;
mod records;

pub(super) use outbound::{Outbound, Sender};

/// The actor's states.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub(super) enum State {
    Predispatch,
    Starting,
    Attached,
    Detached,
    Ending,
    Ended,
}

/// What a re-attach was decided to be; also what its record says (`attachDecision`).
#[derive(Debug, Clone, Default)]
#[expect(
    clippy::struct_excessive_bools,
    reason = "four independent facts the attach record writes as four booleans"
)]
pub(super) struct AttachDecision {
    pub(super) attachment_id: String,
    pub(super) superseded: bool,
    pub(super) same_client: bool,
    pub(super) takeover: bool,
    pub(super) replay_truncated: bool,
    pub(super) agent_id: String,
    pub(super) container_id: String,
    pub(super) container_name: String,
    pub(super) node_id: String,
}

/// A request to the actor (`command`).
#[derive(Debug)]
pub(super) enum Request {
    ReserveAttach {
        owner: Owner,
        params: AttachParams,
    },
    ReleaseAttach,
    CommitAttach {
        params: AttachParams,
        decision: AttachDecision,
    },
    Detach {
        attachment_id: String,
        reason: &'static str,
    },
    Input {
        attachment_id: String,
        data: Option<Vec<u8>>,
    },
    Resize {
        attachment_id: String,
        cols: u16,
        rows: u16,
    },
    End {
        actor: String,
        reason: &'static str,
    },
    Info,
}

/// The actor's answer to a [`Request`].
#[derive(Debug)]
pub(super) enum Reply {
    Done,
    Decision(AttachDecision),
    Attachment(Box<Attachment>),
    Info(Box<SessionInfo>),
}

/// A request and where its answer goes.
#[derive(Debug)]
pub(super) struct Command {
    pub(super) request: Request,
    pub(super) reply: oneshot::Sender<Result<Reply, TerminalError>>,
}

/// What the actor waits on, apart from its state.
pub(super) struct Io {
    commands: mpsc::Receiver<Command>,
    dispatched: Option<oneshot::Receiver<Dispatch>>,
    frames: Option<Frames>,
    disconnect: Option<CancellationToken>,
    overflow: Option<CancellationToken>,
    writer_done: mpsc::Receiver<()>,
}

/// One session, owned by its actor (`session`).
#[expect(
    clippy::struct_excessive_bools,
    reason = "independent facts the actor tracks and the end record reports; no two of them \
              form one state"
)]
pub(super) struct Session {
    mgr: Arc<Inner>,
    facts: Arc<Facts>,
    log: Arc<OutputLog>,
    outbound: Arc<Outbound>,
    writer_done: mpsc::Sender<()>,
    timers: Timers,
    state: State,
    shell: String,
    /// The agent's shell probe trace, from its `terminal.started` or a `shell_not_found` end.
    tried: Vec<TerminalShellProbe>,
    attachment: Option<Arc<AttachmentState>>,
    generation: u64,
    /// The current attachment's token: what it queued is cancelled with it when it is replaced.
    generation_token: Option<CancellationToken>,
    attach_pending: bool,
    attach_count: i64,
    last_input: Instant,
    last_input_at: Timestamp,
    attached_at: Option<Timestamp>,
    detached_at: Option<Timestamp>,
    last_attachment_id: String,
    last_abort_reason: String,
    /// Why a deliberate end was asked for, kept while ending so the record can name it even
    /// when the agent answers first.
    end_cause: String,
    agent_reported_stopped: bool,
    agent_disconnected: bool,
    ended_by: String,
    exit_code: Option<i64>,
    /// What the agent's end said of the process; empty when none arrived.
    process_outcome: ProcessOutcome,
    end_reason: String,
    end_code: String,
    end_message: String,
    end_offset: u64,
    forced_close: bool,
}

impl Session {
    /// The actor of a session in predispatch, attached by the starting browser through `first`.
    pub(super) fn new(
        mgr: Arc<Inner>,
        facts: Arc<Facts>,
        first: Arc<AttachmentState>,
        commands: mpsc::Receiver<Command>,
        dispatched: oneshot::Receiver<Dispatch>,
    ) -> (Self, Io) {
        let (writer_done, writer_done_received) = mpsc::channel(1);
        let timers = Timers::new(
            bound(mgr.config.max_idle),
            bound(mgr.config.max_session_lifetime),
            mgr.timing.startup,
            mgr.timing.ending,
        );
        let generation_token = mgr.ops.child_token();
        let session = Self {
            last_input_at: facts.started_at,
            attached_at: Some(facts.started_at),
            mgr,
            facts,
            log: Arc::new(OutputLog::new()),
            outbound: Arc::new(Outbound::default()),
            writer_done,
            timers,
            state: State::Predispatch,
            shell: String::new(),
            tried: Vec::new(),
            generation: first.generation,
            attachment: Some(first),
            generation_token: Some(generation_token),
            attach_pending: false,
            attach_count: 1,
            last_input: Instant::now(),
            detached_at: None,
            last_attachment_id: String::new(),
            last_abort_reason: String::new(),
            end_cause: String::new(),
            agent_reported_stopped: false,
            agent_disconnected: false,
            ended_by: String::new(),
            exit_code: None,
            process_outcome: ProcessOutcome::default(),
            end_reason: String::new(),
            end_code: String::new(),
            end_message: String::new(),
            end_offset: 0,
            forced_close: false,
        };
        let io = Io {
            commands,
            dispatched: Some(dispatched),
            frames: None,
            disconnect: None,
            overflow: None,
            writer_done: writer_done_received,
        };
        (session, io)
    }

    /// The queue the session's sender drains.
    pub(super) fn outbound(&self) -> Arc<Outbound> {
        Arc::clone(&self.outbound)
    }

    /// `terminal.max_idle` in milliseconds; 0 when none.
    fn idle_timeout_ms(&self) -> i64 {
        self.timers.max_idle.map_or(0, |idle| {
            i64::try_from(idle.as_millis()).unwrap_or(i64::MAX)
        })
    }

    /// The handle handed to the WebSocket handler for `state` (`external`).
    pub(super) fn external(
        &self,
        state: &Arc<AttachmentState>,
        replay_truncated: bool,
    ) -> Attachment {
        Attachment {
            id: state.id.clone(),
            session_id: self.facts.id.clone(),
            agent_id: self.facts.agent_id.clone(),
            shell: self.shell.clone(),
            replay_truncated,
            idle_timeout_ms: self.idle_timeout_ms(),
            state: Arc::clone(state),
            log: Arc::clone(&self.log),
            writer_done: self.writer_done.clone(),
        }
    }

    /// The actor's loop (`run`): until the session ended, the next event, whatever it is.
    pub(super) async fn run(mut self, mut io: Io) {
        let lifecycle = self.mgr.lifecycle.clone();
        while self.state != State::Ended {
            // Agent frames are not read before the start is dispatched: they could not be
            // answered, and the queue keeps them meanwhile.
            let reading = self.state != State::Predispatch;
            tokio::select! {
                outcome = next_dispatch(&mut io.dispatched) => self.on_dispatched(outcome, &mut io),
                Some(command) = io.commands.recv() => self.on_command(command),
                frame = next_frame(&mut io.frames), if reading => match frame {
                    Some(envelope) => self.on_agent_frame(&envelope),
                    None => io.frames = None,
                },
                () = fired(io.overflow.as_ref()) => {
                    io.overflow = None;
                    self.begin_end(reason::CONTROLLER_OVERRUN, String::new());
                }
                () = fired(io.disconnect.as_ref()) => {
                    io.disconnect = None;
                    self.on_agent_disconnect();
                }
                Some(()) = io.writer_done.recv() => {
                    if self.forced_close {
                        self.finish();
                    }
                }
                () = at(self.timers.forced) => self.finish(),
                () = at(self.timers.startup) => {
                    self.timers.stop_startup();
                    if self.state == State::Starting {
                        self.begin_end(reason::START_TIMEOUT, String::new());
                    }
                }
                () = at(self.timers.lifetime) => {
                    self.timers.lifetime = None;
                    self.begin_end(reason::LIFETIME_EXCEEDED, String::new());
                }
                () = at(self.timers.idle) => {
                    self.timers.idle = None;
                    self.on_idle_tick();
                }
                () = at(self.timers.ending) => {
                    self.timers.ending = None;
                    self.force_close(&mut io);
                }
                () = at(self.timers.grace) => {
                    if let Some(attachment) = self.timers.grace_attachment.take() {
                        attachment.abort_now();
                    }
                    self.timers.stop_grace();
                }
                () = lifecycle.cancelled() => {
                    // The forced cleanup: the close already tried the orderly path.
                    self.end_reason = self.cause_or(reason::CONTROLLER_SHUTDOWN);
                    self.finish();
                }
            }
        }
    }

    /// Moves a predispatch actor on once it is known whether the agent got the start
    /// (`onDispatched`).
    fn on_dispatched(&mut self, outcome: Dispatch, io: &mut Io) {
        let sink = match outcome {
            Dispatch::Sent(sink) => sink,
            Dispatch::Failed(why) => {
                // Nothing was dispatched, so nothing needs stopping and no process started.
                why.clone_into(&mut self.end_reason);
                self.process_outcome = ProcessOutcome::NotStarted;
                self.finish();
                return;
            }
        };
        io.frames = Some(sink.frames);
        io.disconnect = Some(sink.disconnect);
        io.overflow = Some(sink.overflow);
        self.state = State::Starting;
        self.timers.start_startup();
        self.timers.start_lifetime();
        self.timers.reset_idle();
        // An end or a close served in predispatch only recorded its cause; now the session
        // exists on the agent, it can be acted on, or it would run on with nobody to end it.
        if !self.end_cause.is_empty() {
            let cause = std::mem::take(&mut self.end_cause);
            let ended_by = self.ended_by.clone();
            self.begin_end(&cause, ended_by);
        }
    }

    /// One agent frame routed to the session (`onAgentFrame`).
    fn on_agent_frame(&mut self, envelope: &Envelope) {
        let kind = &envelope.message_type;
        if *kind == MessageType::TerminalStarted {
            self.on_started(envelope);
        } else if *kind == MessageType::TerminalOutput {
            self.on_output(envelope);
        } else if *kind == MessageType::TerminalEnd {
            self.on_agent_end(envelope);
        }
    }

    fn on_started(&mut self, envelope: &Envelope) {
        if let Ok(started) = envelope.payload::<TerminalStartedPayload>() {
            self.shell = started.shell;
            self.tried = started.tried;
        }
        self.timers.stop_startup();
        // A started that arrives while ending updates the record but is never forwarded: the
        // browser has been, or is about to be, told the session is over.
        if self.state == State::Ending {
            return;
        }
        if self.state == State::Starting {
            self.state = if self.attachment.is_some() {
                State::Attached
            } else {
                State::Detached
            };
        }
        if let Some(attachment) = &self.attachment {
            attachment.push_first(Frame::Started {
                session_id: self.facts.id.clone(),
                shell: self.shell.clone(),
                tried: self.tried.clone(),
                custom: self.facts.custom,
                idle_timeout_ms: self.idle_timeout_ms(),
            });
        }
    }

    fn on_output(&mut self, envelope: &Envelope) {
        let Ok(TerminalOutputPayload {
            data: Some(data), ..
        }) = envelope.payload::<TerminalOutputPayload>()
        else {
            return;
        };
        if data.is_empty() {
            return;
        }
        self.log.append(&data);
        let Some(attachment) = &self.attachment else {
            return;
        };
        let (start, _) = self.log.bounds();
        if attachment.acked() < start {
            // The reader fell out of the ring: what it has not written is already gone.
            self.detach_current(reason::SLOW_CLIENT);
            return;
        }
        attachment.signal();
    }

    /// The agent's own end, the authoritative account of the exec, except when the controller
    /// asked for the stop: then the reason it asked for is recorded (`onAgentEnd`).
    fn on_agent_end(&mut self, envelope: &Envelope) {
        let end = envelopes::parse_end(envelope);
        self.exit_code = end.exit_code;
        self.process_outcome = end.process_outcome;
        // A classified failure keeps its code: shell_not_found is not an exit.
        self.end_code = end.code.as_str().to_owned();
        self.end_message = end.message;
        if !end.tried.is_empty() {
            self.tried = end.tried;
        }
        if self.state == State::Ending && end.reason == reason::AGENT_STOPPED {
            self.agent_reported_stopped = true;
            self.end_reason = self.end_cause.clone();
        } else {
            // Not ending, or the exec ended on its own before the stop landed: the agent's
            // account wins, and the requested cause is recorded beside it.
            self.end_reason = end.reason;
        }
        self.finish();
    }

    fn on_agent_disconnect(&mut self) {
        self.agent_disconnected = true;
        self.end_reason = if self.state == State::Ending {
            self.cause_or(reason::AGENT_DISCONNECTED)
        } else {
            reason::AGENT_DISCONNECTED.to_owned()
        };
        self.finish();
    }

    /// Idle is measured from admitted stdin alone (`onIdleTick`).
    fn on_idle_tick(&mut self) {
        let Some(max_idle) = self.timers.max_idle else {
            return;
        };
        let idle_for = self.last_input.elapsed();
        if idle_for < max_idle {
            self.timers.reset_idle_to(max_idle.saturating_sub(idle_for));
            return;
        }
        self.begin_end(reason::IDLE_TIMEOUT, String::new());
    }

    /// Moves the session into ending (`beginEnd`): a stop at the head of the outbound queue, and
    /// a bounded wait for the agent's own end. Every deliberate end goes through here, the
    /// overrun and the shutdown included, so the agent is always asked to stop before the
    /// controller forgets the session.
    pub(super) fn begin_end(&mut self, cause: &str, ended_by: String) {
        if matches!(self.state, State::Ending | State::Ended) {
            return;
        }
        cause.clone_into(&mut self.end_cause);
        self.ended_by = ended_by;
        if self.state == State::Predispatch {
            // Nothing was dispatched yet; the dispatch is told to give up.
            return;
        }
        self.state = State::Ending;
        self.timers.stop_startup();
        self.timers.stop_idle();
        self.timers.start_ending();
        self.enqueue_stop();
        if let Some(attachment) = &self.attachment {
            let (_, end) = self.log.bounds();
            self.end_offset = end;
            attachment.push_control(
                end,
                Frame::Exit {
                    reason: cause.to_owned(),
                    session_id: self.facts.id.clone(),
                    exit_code: self.exit_code,
                },
            );
        }
    }

    /// The ending wait expired: the session is recorded on the controller's own account
    /// (`forceClose`). An attached writer is aborted and then waited for, as a select state, so
    /// the session is not forgotten while a writer is still flushing.
    fn force_close(&mut self, io: &mut Io) {
        self.forced_close = true;
        self.end_reason = self.cause_or(reason::CONTROLLER_SHUTDOWN);
        let Some(attachment) = &self.attachment else {
            self.finish();
            return;
        };
        attachment.abort_now();
        // A token an earlier attachment's writer left would answer for this one.
        while io.writer_done.try_recv().is_ok() {}
        self.timers.start_forced_wait();
    }

    fn cause_or(&self, fallback: &str) -> String {
        if self.end_cause.is_empty() {
            fallback.to_owned()
        } else {
            self.end_cause.clone()
        }
    }

    /// The single exit (`finish`): the reservation given back, the sink unregistered, the gauge
    /// dropped and the end record queued; it never waits on the record.
    fn finish(&mut self) {
        if self.state == State::Ended {
            return;
        }
        if self.end_reason.is_empty() {
            self.end_reason = self.cause_or(reason::CLIENT_DISCONNECTED);
        }
        self.state = State::Ended;
        if let Some(attachment) = &self.attachment {
            let (_, end) = self.log.bounds();
            if self.end_offset == 0 {
                self.end_offset = end;
            }
            attachment.push_control(self.end_offset, self.final_frame());
            if self.forced_close {
                attachment.abort_now();
            }
        }
        self.cancel_generation();
        self.mgr.forget(&self.facts);
        self.record_end_audit();
        self.mgr.publish_session_changed(&self.facts, "ended");
    }

    /// The last frame an attachment receives (`finalFrame`): a classified failure is an error,
    /// since nothing ran.
    fn final_frame(&self) -> Frame {
        if self.end_code.is_empty() {
            Frame::Exit {
                reason: self.end_reason.clone(),
                session_id: self.facts.id.clone(),
                exit_code: self.exit_code,
            }
        } else {
            Frame::Error {
                code: self.end_code.clone(),
                message: self.end_message.clone(),
                tried: self.tried.clone(),
                session_id: self.facts.id.clone(),
            }
        }
    }

    /// One request from the manager (`onCommand`).
    fn on_command(&mut self, command: Command) {
        let Command { request, reply } = command;
        let answer = match request {
            Request::ReserveAttach { owner, params } => self.on_reserve_attach(&owner, &params),
            Request::ReleaseAttach => {
                self.attach_pending = false;
                Ok(Reply::Done)
            }
            Request::CommitAttach { params, decision } => self.on_commit_attach(&params, decision),
            Request::Detach {
                attachment_id,
                reason: why,
            } => {
                self.on_detach_command(&attachment_id, why);
                Ok(Reply::Done)
            }
            Request::Input {
                attachment_id,
                data,
            } => self.on_input(&attachment_id, data).map(|()| Reply::Done),
            Request::Resize {
                attachment_id,
                cols,
                rows,
            } => self
                .on_resize(&attachment_id, cols, rows)
                .map(|()| Reply::Done),
            Request::End { actor, reason: why } => {
                if matches!(self.state, State::Ending | State::Ended) {
                    Err(TerminalError::SessionEnding)
                } else {
                    self.begin_end(why, actor);
                    Ok(Reply::Done)
                }
            }
            Request::Info => Ok(Reply::Info(Box::new(self.info()))),
        };
        let _ = reply.send(answer);
    }

    fn info(&self) -> SessionInfo {
        let state = match self.state {
            State::Predispatch | State::Starting => SessionState::Starting,
            State::Attached => SessionState::Attached,
            State::Detached => SessionState::Detached,
            State::Ending | State::Ended => SessionState::Ending,
        };
        let facts = &self.facts;
        SessionInfo {
            id: facts.id.clone(),
            container_id: facts.container_id.clone(),
            container_name: facts.container_name.clone(),
            node_id: facts.node_id.clone(),
            agent_id: facts.agent_id.clone(),
            owner: facts.owner.clone(),
            shell: self.shell.clone(),
            state,
            started_at: facts.started_at,
            last_input_at: self.last_input_at,
            attached_at: self.attached_at,
            detached_at: self.detached_at,
            attach_count: self.attach_count,
        }
    }

    /// The wall time, from the injected clock.
    fn now(&self) -> Timestamp {
        self.mgr.clock.now()
    }
}

/// The dispatch outcome once it arrives; never once it did.
async fn next_dispatch(slot: &mut Option<oneshot::Receiver<Dispatch>>) -> Dispatch {
    let Some(receiver) = slot.as_mut() else {
        return std::future::pending().await;
    };
    let outcome = receiver
        .await
        .unwrap_or(Dispatch::Failed(reason::START_FAILED));
    *slot = None;
    outcome
}

/// The next routed frame; never without a sink.
async fn next_frame(frames: &mut Option<Frames>) -> Option<Envelope> {
    match frames {
        Some(frames) => frames.recv().await,
        None => std::future::pending().await,
    }
}

/// Resolves once `token` fires; never without one.
async fn fired(token: Option<&CancellationToken>) {
    match token {
        Some(token) => token.cancelled().await,
        None => std::future::pending().await,
    }
}
