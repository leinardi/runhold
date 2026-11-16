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

//! The two Compose reports the link carries (`CapabilityFunc` and `DeclarationsFunc`): the
//! refresh capability on every heartbeat, and the declared project set on its own cadence.

use futures_util::future::BoxFuture;
use runhold_docker::CallContext;
use runhold_protocol::wire::{ComposeCapability, ComposeProjectsSnapshot};

/// The agent's Compose reports, from one builder so the two describe the same configuration.
pub trait ComposeReporter: Send + Sync {
    /// The current refresh capability; `None` is "no answer right now", which the controller
    /// reads as not yet reported, never as eligible.
    fn capability<'call>(
        &'call self,
        cx: &'call CallContext,
    ) -> BoxFuture<'call, Option<ComposeCapability>>;

    /// The whole declared project set for one generation of this session; `None` is no set.
    fn declarations<'call>(
        &'call self,
        cx: &'call CallContext,
        generation: i64,
    ) -> BoxFuture<'call, Option<ComposeProjectsSnapshot>>;
}
