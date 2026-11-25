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

//! The manager's calls on its sessions (`manager.go`): each looks a session up under the lock
//! and submits a command, and the session's actor decides.

use std::collections::BTreeMap;
use std::sync::Arc;
use std::sync::atomic::Ordering;

use runhold_protocol::wire::TerminalStartParams;
use service_kit::tokio_util::sync::CancellationToken;
use tokio::sync::{mpsc, oneshot};
use tokio::time::{Instant, timeout_at};

use super::attachment::AttachmentState;
use super::envelopes;
use super::session::{self, Command, Reply, Request, Session};
use super::{
    AttachParams, Attachment, COMMAND_BUFFER, Dispatch, DispatchSender, Facts, Handle, Manager,
    Owner, Reservation, SessionInfo, SessionState, StartParams, TerminalError, at_limit, reason,
};
use crate::auth::identity::Identity;
use crate::eventbus::{Event, EventType};

impl Manager {
    /// Re-attaches its owner to a live session in two phases (`Attach`): the decision is
    /// reserved, the record written and failed closed, and only then is the replacement made
    /// final, so the actor never waits on the database.
    ///
    /// # Errors
    ///
    /// [`TerminalError`] naming why nothing was attached.
    pub async fn attach(
        &self,
        identity: &Identity,
        params: AttachParams,
    ) -> Result<Attachment, TerminalError> {
        let owner = Owner::of(identity);
        let handle = self.lookup(&params.session_id)?;
        let Reply::Decision(decision) = self
            .submit(
                &handle,
                Request::ReserveAttach {
                    owner: owner.clone(),
                    params: params.clone(),
                },
            )
            .await?
        else {
            return Err(TerminalError::SessionNotFound);
        };
        if let Err(error) = self.record_attach_audit(&handle, &owner, &decision).await {
            let _ = self.submit(&handle, Request::ReleaseAttach).await;
            return Err(error);
        }
        match self
            .submit(&handle, Request::CommitAttach { params, decision })
            .await?
        {
            Reply::Attachment(attachment) => Ok(*attachment),
            Reply::Done | Reply::Decision(_) | Reply::Info(_) => {
                Err(TerminalError::SessionNotFound)
            }
        }
    }

    /// Retires an attachment (`Detach`); nothing unless `attachment_id` is the current one, so a
    /// replaced connection's late cleanup cannot end a session someone else now uses.
    pub async fn detach(&self, session_id: &str, attachment_id: &str, why: &'static str) {
        let Ok(handle) = self.lookup(session_id) else {
            return;
        };
        let _ = self
            .submit(
                &handle,
                Request::Detach {
                    attachment_id: attachment_id.to_owned(),
                    reason: why,
                },
            )
            .await;
    }

    /// Forwards stdin for the named attachment (`Input`).
    ///
    /// # Errors
    ///
    /// [`TerminalError::StaleAttachment`], [`TerminalError::SessionEnding`],
    /// [`TerminalError::OutboundFull`] or a missing session.
    pub async fn input(
        &self,
        session_id: &str,
        attachment_id: &str,
        data: Option<Vec<u8>>,
    ) -> Result<(), TerminalError> {
        let handle = self.lookup(session_id)?;
        self.submit(
            &handle,
            Request::Input {
                attachment_id: attachment_id.to_owned(),
                data,
            },
        )
        .await
        .map(drop)
    }

    /// Asks for a TTY size for the named attachment (`Resize`).
    ///
    /// # Errors
    ///
    /// As [`Self::input`].
    pub async fn resize(
        &self,
        session_id: &str,
        attachment_id: &str,
        cols: u16,
        rows: u16,
    ) -> Result<(), TerminalError> {
        let handle = self.lookup(session_id)?;
        self.submit(
            &handle,
            Request::Resize {
                attachment_id: attachment_id.to_owned(),
                cols,
                rows,
            },
        )
        .await
        .map(drop)
    }

    /// Stops managing a session and asks its agent to end it (`End`). It does not wait for the
    /// shell to be gone; what became of it arrives in the agent's `terminal.end`.
    ///
    /// # Errors
    ///
    /// [`TerminalError::SessionEnding`] for a session already ending, or a missing session.
    pub async fn end(&self, identity: &Identity, session_id: &str) -> Result<(), TerminalError> {
        let handle = self.lookup(session_id)?;
        self.submit(
            &handle,
            Request::End {
                actor: identity.actor.clone(),
                reason: reason::ENDED_BY_OPERATOR,
            },
        )
        .await
        .map(drop)
    }

    /// Every live session, whoever started it (`Sessions`). Each is asked by its own actor; one
    /// that cannot answer by `deadline` is left out, and said so.
    pub async fn sessions(&self, deadline: Instant) -> Vec<SessionInfo> {
        let snapshot: Vec<Arc<Handle>> = self.registry().sessions.values().cloned().collect();
        let mut infos = Vec::with_capacity(snapshot.len());
        for handle in snapshot {
            match timeout_at(deadline, self.submit(&handle, Request::Info)).await {
                Ok(Ok(Reply::Info(info))) => infos.push(*info),
                Ok(Ok(Reply::Done | Reply::Decision(_) | Reply::Attachment(_)) | Err(_)) => {}
                Err(_) => tracing::warn!(
                    session_id = handle.facts.id,
                    err = %TerminalError::Timeout,
                    "terminal session omitted from the list"
                ),
            }
        }
        infos
    }

    /// Takes a slot against all three limits at once (`reserve`), so a refused start is refused
    /// before anything is written or dispatched. Pending starts count: they become sessions.
    pub(super) fn reserve(
        &self,
        owner: &Owner,
        agent_id: &str,
    ) -> Result<Reservation, TerminalError> {
        let limits = &self.inner.config;
        let mut registry = self.registry();
        if registry.closing {
            return Err(TerminalError::Closing);
        }
        let pending = usize::try_from(registry.pending_starts).unwrap_or_default();
        if at_limit(registry.sessions.len() + pending, limits.max_sessions)
            || at_limit(
                usize::try_from(registry.owners.get(owner).copied().unwrap_or_default())
                    .unwrap_or_default(),
                limits.max_sessions_per_owner,
            )
            || at_limit(
                usize::try_from(registry.agents.get(agent_id).copied().unwrap_or_default())
                    .unwrap_or_default(),
                limits.max_sessions_per_agent,
            )
        {
            return Err(TerminalError::SessionLimit);
        }
        *registry.owners.entry(owner.clone()).or_default() += 1;
        *registry.agents.entry(agent_id.to_owned()).or_default() += 1;
        registry.pending_starts += 1;
        drop(registry);
        Ok(Reservation {
            manager: self.clone(),
            owner: owner.clone(),
            agent_id: agent_id.to_owned(),
            kept: false,
        })
    }

    /// Builds the session and starts its actor in predispatch, where it can already be told of a
    /// close and already buffer agent frames (`newSession`). The starting browser's attachment is
    /// installed before the actor exists, so nothing the actor owns is written by anyone else.
    pub(super) fn new_session(&self, facts: Facts) -> (Arc<Handle>, Attachment, DispatchSender) {
        let facts = Arc::new(facts);
        let (commands, received) = mpsc::channel(COMMAND_BUFFER);
        let (dispatched, on_dispatched) = oneshot::channel();
        let ended = CancellationToken::new();
        let first = Arc::new(AttachmentState::new(uuid::Uuid::new_v4().to_string(), 1, 0));
        let (session, io) = Session::new(
            Arc::clone(&self.inner),
            Arc::clone(&facts),
            Arc::clone(&first),
            received,
            on_dispatched,
        );
        let attachment = session.external(&first, false);
        self.inner.metrics.inc_terminal_sessions();
        let sender = session::Sender {
            outbound: session.outbound(),
            hub: Arc::clone(&self.inner.hub),
            agent_id: facts.agent_id.clone(),
            ended: ended.clone(),
            lifecycle: self.inner.lifecycle.clone(),
        };
        tokio::spawn(sender.run());
        let ended_on_exit = ended.clone();
        self.inner.actors.spawn(async move {
            session.run(io).await;
            ended_on_exit.cancel();
        });
        let handle = Arc::new(Handle {
            facts,
            commands,
            ended,
        });
        (handle, attachment, dispatched)
    }

    /// Publishes the session and hands its start to the hub (`dispatchStart`). The registry lock
    /// is held across the hub call, which is safe because the hub never calls back into the
    /// manager.
    pub(super) fn dispatch_start(
        &self,
        handle: &Arc<Handle>,
        dispatched: DispatchSender,
        params: &StartParams,
    ) -> Result<(), TerminalError> {
        let mut start = TerminalStartParams {
            cols: params.cols,
            rows: params.rows,
            ..TerminalStartParams::default()
        };
        if params.cmd.is_empty() {
            start
                .candidates
                .clone_from(&self.inner.config.default_shells);
        } else {
            start.cmd.clone_from(&params.cmd);
        }
        let facts = &handle.facts;
        let envelope = match envelopes::start(
            &facts.id,
            &facts.container_id,
            &start,
            self.inner.clock.now(),
        ) {
            Ok(envelope) => envelope,
            Err(error) => {
                let _ = dispatched.send(Dispatch::Failed(reason::START_FAILED));
                return Err(TerminalError::Build(error.to_string()));
            }
        };
        let mut registry = self.registry();
        if registry.closing {
            drop(registry);
            let _ = dispatched.send(Dispatch::Failed(reason::CONTROLLER_SHUTDOWN));
            return Err(TerminalError::Closing);
        }
        registry
            .sessions
            .insert(facts.id.clone(), Arc::clone(handle));
        let sent =
            self.inner
                .hub
                .send_and_register_terminal_sink(&facts.id, &facts.agent_id, envelope);
        drop(registry);
        match sent {
            Ok(sink) => {
                let _ = dispatched.send(Dispatch::Sent(sink));
                self.inner
                    .publish_session_changed(facts, SessionState::Starting.as_str());
                Ok(())
            }
            Err(source) => {
                let _ = dispatched.send(Dispatch::Failed(reason::START_FAILED));
                Err(TerminalError::Send {
                    agent_id: facts.agent_id.clone(),
                    source,
                })
            }
        }
    }

    /// The live session `session_id` names (`lookup`).
    pub(super) fn lookup(&self, session_id: &str) -> Result<Arc<Handle>, TerminalError> {
        self.registry()
            .sessions
            .get(session_id)
            .cloned()
            .ok_or(TerminalError::SessionNotFound)
    }

    /// Hands `request` to the session's actor and awaits its reply (`submit`); an actor that has
    /// ended answers as a missing session rather than leaving the caller waiting.
    pub(super) async fn submit(
        &self,
        handle: &Handle,
        request: Request,
    ) -> Result<Reply, TerminalError> {
        let (reply, answer) = oneshot::channel();
        let lifecycle = &self.inner.lifecycle;
        tokio::select! {
            sent = handle.commands.send(Command { request, reply }) => {
                if sent.is_err() {
                    return Err(TerminalError::SessionNotFound);
                }
            }
            () = handle.ended.cancelled() => return Err(TerminalError::SessionNotFound),
            () = lifecycle.cancelled() => return Err(TerminalError::Closing),
        }
        tokio::select! {
            // A reply already given wins over the actor's exit or the close.
            biased;
            answer = answer => answer.unwrap_or(Err(TerminalError::SessionNotFound)),
            () = handle.ended.cancelled() => Err(TerminalError::SessionNotFound),
            () = lifecycle.cancelled() => Err(TerminalError::Closing),
        }
    }
}

impl super::Inner {
    /// Removes a session and gives its reservation back, once (`forget`): a start that failed
    /// after its actor ran releases here, and the actor's finish comes after.
    pub(super) fn forget(&self, facts: &Facts) {
        let mut registry = self
            .registry
            .lock()
            .unwrap_or_else(std::sync::PoisonError::into_inner);
        if facts.released.swap(true, Ordering::SeqCst) {
            return;
        }
        registry.sessions.remove(&facts.id);
        registry.release(&facts.owner, &facts.agent_id);
        drop(registry);
        self.hub.unregister_terminal_sink(&facts.id);
        self.metrics.dec_terminal_sessions();
    }

    /// Whether the close began (`isClosing`): an attach landing in the orderly-end window is
    /// refused rather than admitted, audited and shut at once.
    pub(super) fn is_closing(&self) -> bool {
        self.registry
            .lock()
            .unwrap_or_else(std::sync::PoisonError::into_inner)
            .closing
    }

    /// Tells the console a session's state moved (`publishSessionChanged`); never any output.
    pub(super) fn publish_session_changed(&self, facts: &Facts, state: &str) {
        let Some(bus) = &self.bus else {
            return;
        };
        let payload: BTreeMap<&str, String> = BTreeMap::from([
            ("sessionId", facts.id.clone()),
            ("containerId", facts.container_id.clone()),
            ("owner", facts.owner.actor.clone()),
            ("state", state.to_owned()),
        ]);
        bus.publish(&Event::new(EventType::TerminalSessionChanged, payload));
    }
}
