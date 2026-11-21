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

//! A stand-in for the hub's live connection state (`consumerstest.FakeSessions`), shared by the
//! tests of every reader of [`SessionSource`].

use std::collections::HashMap;
use std::sync::{Mutex, PoisonError};

use super::SessionSource;

/// Each agent's live session, and the agent holding cluster-wide authority. An agent absent from
/// the map has no session; no holder is nobody holding it.
#[derive(Debug, Default)]
pub(crate) struct FakeSessions {
    current: Mutex<HashMap<String, String>>,
    authority: Mutex<Option<String>>,
}

impl FakeSessions {
    /// Puts `agent_id` on `session_id`.
    pub(crate) fn set(&self, agent_id: &str, session_id: &str) {
        self.current
            .lock()
            .unwrap_or_else(PoisonError::into_inner)
            .insert(agent_id.to_owned(), session_id.to_owned());
    }

    /// Ends `agent_id`'s session.
    pub(crate) fn remove(&self, agent_id: &str) {
        self.current
            .lock()
            .unwrap_or_else(PoisonError::into_inner)
            .remove(agent_id);
    }

    /// Makes `agent_id` the authority holder; an empty ID is nobody.
    pub(crate) fn set_authority(&self, agent_id: &str) {
        *self
            .authority
            .lock()
            .unwrap_or_else(PoisonError::into_inner) =
            (!agent_id.is_empty()).then(|| agent_id.to_owned());
    }
}

impl SessionSource for FakeSessions {
    fn current_session_id(&self, agent_id: &str) -> Option<String> {
        self.current
            .lock()
            .unwrap_or_else(PoisonError::into_inner)
            .get(agent_id)
            .cloned()
    }

    fn cluster_authority_agent_id(&self) -> Option<String> {
        self.authority
            .lock()
            .unwrap_or_else(PoisonError::into_inner)
            .clone()
    }
}
