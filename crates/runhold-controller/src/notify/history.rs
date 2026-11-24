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

//! The delivery history's record (`history.go`): every external delivery attempt, so a dispatched
//! notification stays observable afterwards (roadmap §16.5).

use std::future::Future;
use std::pin::Pin;

use jiff::Timestamp;

use super::channel::ChannelError;
use super::{EventName, Severity};

/// A delivery attempt's outcome (`dispatchOutcomeSuccess`, `dispatchOutcomeFailure`).
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum DispatchOutcome {
    /// `success`.
    Success,
    /// `failure`.
    Failure,
}

impl DispatchOutcome {
    /// The stored text.
    #[must_use]
    pub const fn as_str(self) -> &'static str {
        match self {
            Self::Success => "success",
            Self::Failure => "failure",
        }
    }
}

/// One delivery attempt (`DispatchRecord`). It carries the already-sanitized notification fields
/// only.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct DispatchRecord {
    /// The event.
    pub event: EventName,
    /// Its severity.
    pub severity: Severity,
    /// The notification's resource type.
    pub target_type: String,
    /// Its resource.
    pub target_id: String,
    /// The channel it went to.
    pub channel: String,
    /// What came of it.
    pub outcome: DispatchOutcome,
    /// The bounded failure class (`timeout`, `rejected`, `error`); empty on success.
    pub error_class: &'static str,
    /// The summary.
    pub summary: String,
    /// When.
    pub at: Timestamp,
}

/// Why a record could not be written: the persistence's own text.
#[derive(Debug, Clone, PartialEq, Eq, thiserror::Error)]
#[error("{0}")]
pub struct RecordError(pub String);

/// What [`DispatchRecorder::record`] returns.
pub type Recording<'a> = Pin<Box<dyn Future<Output = Result<(), RecordError>> + Send + 'a>>;

/// Persists a [`DispatchRecord`] (`DispatchRecorder`), so the notifier stays database-free.
/// Recording is best-effort: a failure never blocks a notification or the operation behind it.
pub trait DispatchRecorder: Send + Sync + std::fmt::Debug {
    /// Writes `record`.
    fn record<'a>(&'a self, record: &'a DispatchRecord) -> Recording<'a>;
}

/// The bounded class of a send's failure (`classifyDeliveryError`); empty for a success.
pub(super) fn classify_delivery_error(error: Option<&ChannelError>) -> &'static str {
    error.map_or("", |error| error.class().as_str())
}
