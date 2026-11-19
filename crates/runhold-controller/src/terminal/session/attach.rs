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

//! The actor's half of attaching and detaching (`attachment.go`): the two-phase re-attach and
//! the retirement of an attachment.

use std::sync::Arc;

use super::super::attachment::{AttachmentState, Frame};
use super::super::{AttachParams, Owner, TerminalError, reason};
use super::{AttachDecision, Reply, Session, State};

impl Session {
    /// Phase one of the two-phase attach (`onReserveAttach`): it decides, and marks the decision
    /// pending so no second attach slips in while the caller writes the record. The checks run in
    /// the order a caller should hear the answers: what the session is before who asks, then
    /// what it is doing, then what this request conflicts with.
    pub(super) fn on_reserve_attach(
        &mut self,
        owner: &Owner,
        params: &AttachParams,
    ) -> Result<Reply, TerminalError> {
        if self.facts.owner != *owner {
            return Err(TerminalError::NotOwner);
        }
        if self.mgr.is_closing() {
            return Err(TerminalError::Closing);
        }
        match self.state {
            State::Predispatch | State::Starting => return Err(TerminalError::SessionStarting),
            State::Ending | State::Ended => return Err(TerminalError::SessionEnding),
            State::Attached | State::Detached => {}
        }
        if self.attach_pending {
            return Err(TerminalError::AlreadyAttached);
        }
        // A client retrying with the ID that was aborted is told why, rather than a conflict it
        // cannot act on.
        if !params.previous_attachment_id.is_empty()
            && params.previous_attachment_id == self.last_attachment_id
            && !self.last_abort_reason.is_empty()
        {
            return Err(TerminalError::PreviousAborted(
                self.last_abort_reason.clone(),
            ));
        }
        let mut decision = AttachDecision {
            attachment_id: uuid::Uuid::new_v4().to_string(),
            replay_truncated: self.log.truncated(),
            agent_id: self.facts.agent_id.clone(),
            container_id: self.facts.container_id.clone(),
            container_name: self.facts.container_name.clone(),
            node_id: self.facts.node_id.clone(),
            ..AttachDecision::default()
        };
        if let Some(current) = &self.attachment {
            if params.previous_attachment_id == current.id {
                // The same client reconnecting: it knows it lost the socket, so replacing its
                // own attachment surprises nobody.
                decision.same_client = true;
            } else if params.takeover {
                decision.superseded = true;
                decision.takeover = true;
            } else {
                return Err(TerminalError::AlreadyAttached);
            }
        }
        self.attach_pending = true;
        Ok(Reply::Decision(decision))
    }

    /// Phase two (`onCommitAttach`): the record is written, so the replacement becomes real. A
    /// session that ended in between says so, and the trail reads attach then end, which is
    /// what happened.
    pub(super) fn on_commit_attach(
        &mut self,
        params: &AttachParams,
        decision: AttachDecision,
    ) -> Result<Reply, TerminalError> {
        self.attach_pending = false;
        if matches!(self.state, State::Ending | State::Ended) {
            return Err(TerminalError::SessionEnding);
        }
        // A replacement writes no terminal.detach: it is one attach, not an attach and a detach.
        if let Some(previous) = self.attachment.clone() {
            self.retire_attachment(&previous, reason::SUPERSEDED);
        }
        let (start, _) = self.log.bounds();
        self.generation += 1;
        self.generation_token = Some(self.mgr.ops.child_token());
        let state = Arc::new(AttachmentState::new(
            decision.attachment_id,
            self.generation,
            start,
        ));
        self.attachment = Some(Arc::clone(&state));
        self.state = State::Attached;
        self.attach_count += 1;
        let now = self.now();
        self.attached_at = Some(now);
        self.detached_at = None;
        self.last_input = tokio::time::Instant::now();
        self.last_input_at = now;
        self.timers.reset_idle();
        state.push_first(Frame::Attached {
            session_id: self.facts.id.clone(),
            shell: self.shell.clone(),
            tried: self.tried.clone(),
            custom: self.facts.custom,
            idle_timeout_ms: self.idle_timeout_ms(),
            replay_truncated: decision.replay_truncated,
        });
        self.nudge_resize(params.cols, params.rows);
        let attachment = self.external(&state, decision.replay_truncated);
        self.mgr.publish_session_changed(&self.facts, "attached");
        Ok(Reply::Attachment(Box::new(attachment)))
    }

    /// Takes an attachment out of service (`retireAttachment`). Every path aborts it, so a writer
    /// is never left on a socket the session stopped serving; only when differs. A reader that
    /// is gone is aborted at once: nobody is there to be told. One displaced or behind is told
    /// why first, best effort (the fencing is what protects it), and gets a grace only when
    /// caught up: a reader already behind proved it will not drain in time.
    pub(super) fn retire_attachment(&mut self, attachment: &Arc<AttachmentState>, why: &str) {
        self.purge_generation(attachment.generation);
        self.cancel_generation();
        if why == reason::CLIENT_DISCONNECTED || why == reason::READ_DEADLINE {
            // Nothing is remembered for an ordinary drop: a client that lost its socket did not
            // lose it to anyone, and remembering would answer every reconnect with "aborted"
            // instead of attaching it, which is the whole resume path.
            attachment.abort_now();
            return;
        }
        self.last_attachment_id.clone_from(&attachment.id);
        why.clone_into(&mut self.last_abort_reason);
        let (_, end) = self.log.bounds();
        attachment.push_control(
            end,
            Frame::Exit {
                reason: why.to_owned(),
                session_id: self.facts.id.clone(),
                exit_code: None,
            },
        );
        if attachment.acked() < end {
            attachment.abort_now();
            return;
        }
        self.timers.start_grace(Arc::clone(attachment));
    }

    /// A browser going away (`onDetachCommand`); a detach naming an attachment no longer current
    /// is the late cleanup of a connection already replaced, and does nothing.
    pub(super) fn on_detach_command(&mut self, attachment_id: &str, why: &'static str) {
        if self
            .attachment
            .as_ref()
            .is_none_or(|current| current.id != attachment_id)
        {
            return;
        }
        if matches!(self.state, State::Predispatch | State::Starting) {
            // The browser left before the session started: nobody can resume it, so it ends,
            // through ending like everything else, so the agent is asked to stop. Finishing here
            // would forget the session while the exec ran on, streaming into nothing.
            self.begin_end(reason::CLIENT_DISCONNECTED, String::new());
            return;
        }
        self.detach_current(why);
    }

    /// Retires the current attachment and leaves the session alive and detached
    /// (`detachCurrent`).
    pub(super) fn detach_current(&mut self, why: &str) {
        let Some(attachment) = self.attachment.take() else {
            return;
        };
        if self.state == State::Attached {
            self.state = State::Detached;
        }
        self.detached_at = Some(self.now());
        self.retire_attachment(&attachment, why);
        self.queue_detach_audit(why);
        self.mgr.publish_session_changed(&self.facts, "detached");
    }
}
