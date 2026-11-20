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

//! The consumer model (`internal/consumers`): whether what an agent said about its own state may
//! still be relied on. M4 ports only the declared Compose project model behind the orphaned
//! Compose container flag ([`compose_authority`]); the consumer projection itself comes with M5.

pub mod compose_authority;

use std::sync::Arc;
use std::time::Duration;

use clock::Clock;
use jiff::{SignedDuration, Timestamp};
use sqlx::SqlitePool;

use crate::db::stamp;

/// The only agent status whose statements are current (`agentStatusOnline`).
const AGENT_STATUS_ONLINE: &str = "online";

/// Where the projector learns which connection an agent is on now (`SessionSource`): the hub.
pub trait SessionSource: Send + Sync {
    /// The agent's live session ID, `None` when it has no live session (`CurrentSessionID`).
    fn current_session_id(&self, agent_id: &str) -> Option<String>;
}

impl SessionSource for crate::hub::Hub {
    fn current_session_id(&self, agent_id: &str) -> Option<String> {
        Self::current_session_id(self, agent_id)
    }
}

/// Decides what the agents' reports may be relied on for (`Projector`). It holds no mutable
/// state, so one is shared by every handler that asks.
#[derive(Clone)]
pub struct Projector {
    db: SqlitePool,
    sessions: Arc<dyn SessionSource>,
    /// `inventory.completeness_stale_after`: a report older than this is a statement about the
    /// past.
    stale_after: Duration,
    clock: Arc<dyn Clock>,
}

impl std::fmt::Debug for Projector {
    fn fmt(&self, formatter: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        formatter
            .debug_struct("Projector")
            .field("stale_after", &self.stale_after)
            .finish_non_exhaustive()
    }
}

/// The part of any agent-reported set the usability clauses read (`reportedSet`): who said it,
/// on which connection, whether they got to the end of it, and when.
struct ReportedSet<'row> {
    agent_id: &'row str,
    session_id: &'row str,
    complete: bool,
    collected_at: &'row str,
}

impl Projector {
    /// A projector over `db`, fenced by `sessions`, with `stale_after` as its freshness window
    /// (`New`; the reclaim window comes with M5's projection).
    #[must_use]
    pub fn new(
        db: SqlitePool,
        sessions: Arc<dyn SessionSource>,
        stale_after: Duration,
        clock: Arc<dyn Clock>,
    ) -> Self {
        Self {
            db,
            sessions,
            stale_after,
            clock,
        }
    }

    /// Whether one reported set is current evidence (`reportUsable`): a set the agent could not
    /// finish, a set from a replaced connection or none at all, a set from an agent that is not
    /// online, and a set older than the window (or dated in the future) are all statements about
    /// the past.
    fn report_usable(&self, report: &ReportedSet<'_>, agent_status: &str, now: Timestamp) -> bool {
        if !report.complete {
            return false;
        }
        if self.sessions.current_session_id(report.agent_id).as_deref() != Some(report.session_id) {
            return false;
        }
        if agent_status != AGENT_STATUS_ONLINE {
            return false;
        }
        let Ok(collected_at) = stamp::parse(report.collected_at) else {
            return false;
        };
        // A negative age is an agent clock running fast; it never satisfies the window.
        let age = now.duration_since(collected_at);
        if age.is_negative() {
            return false;
        }
        age < SignedDuration::try_from(self.stale_after).unwrap_or(SignedDuration::MAX)
    }
}
