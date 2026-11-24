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

//! The notification engine (`internal/notify`, notifications.md): the canonical events, routing,
//! the in-memory deduplication and flap suppression, the channels and the notifier that subscribes
//! to the event bus and delivers through them.
//!
//! The engine holds no database state: what a delivery means is decided here, where it is written
//! is the controller's ([`DispatchRecorder`], [`ReleaseWatermarkRecorder`]).

mod apprise;
mod channel;
mod classify;
mod dedup;
mod email;
mod events;
mod flap;
mod gotify;
mod history;
mod notifier;
mod route;
mod webhook;

pub use apprise::AppriseChannel;
pub use channel::{
    BuildError, Channel, ChannelError, ChannelErrorClass, SecretFileError, Sending, build_channels,
};
pub use email::{EmailBuildError, EmailChannel};
pub use events::{EVENT_NAMES, EventName, Severity};
pub use gotify::GotifyChannel;
pub use history::{DispatchOutcome, DispatchRecord, DispatchRecorder, RecordError, Recording};
pub use notifier::{Marking, Notifier, ReleaseWatermarkRecorder};
pub use webhook::WebhookChannel;

use runhold_protocol::go_json::GoTime;

/// The sanitized, channel-agnostic message a [`Channel`] delivers (`Notification`). It holds
/// identifiers, the event, a summary and a console link only: never a secret value, a registry
/// credential, terminal content or raw log data (notifications.md "Security").
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Notification {
    /// The canonical event.
    pub event: EventName,
    /// Its routing severity.
    pub severity: Severity,
    /// What it is about (`job`, `agent`, `node`, `service`, `image`).
    pub resource_type: String,
    /// Which one; also its deduplication identity.
    pub resource_id: String,
    /// The one-line summary.
    pub summary: String,
    /// The console deep link; empty when there is none.
    pub link: String,
    /// When it happened, in the zone Go's `time.Now()` reads.
    pub occurred_at: GoTime,
}

#[cfg(test)]
pub(crate) mod testing;
