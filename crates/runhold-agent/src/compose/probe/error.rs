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

//! What a probe answers when it cannot say yes.

use runhold_docker::ContextError;

/// A probe that did not succeed.
///
/// Only [`ProbeError::Refused`] is a verdict (Go's `errors.Is(err, composeprobe.ErrRefused)`): like
/// a scan refusal it is a decision about the environment and will say the same on the next try.
/// The other two say nothing about Compose, and a caller that recorded them as a refusal would
/// show a slow probe or an agent shutting down as a settled fact.
#[derive(Debug, Clone, PartialEq, Eq, thiserror::Error)]
pub enum ProbeError {
    /// The class of every refusal: `compose probe refused: <reason>`.
    #[error("compose probe refused: {0}")]
    Refused(String),
    /// The caller's context ended while the CLI probe ran: `compose CLI probe interrupted: <why>`.
    #[error("compose CLI probe interrupted: {0}")]
    Interrupted(ContextError),
    /// Any other failure of a [`Runner`](super::Runner), its text as it is: a child that failed
    /// (`run <name>: exit status 1: <stderr>`), or what a fake returns.
    #[error("{0}")]
    Failed(String),
}

impl ProbeError {
    /// A refusal with `reason`.
    pub(super) fn refused(reason: impl Into<String>) -> Self {
        Self::Refused(reason.into())
    }

    /// Whether this is a refusal, a decision that will not change on a retry.
    #[must_use]
    pub const fn is_refused(&self) -> bool {
        matches!(self, Self::Refused(_))
    }

    /// The context error behind an interrupted probe (Go's `errors.Is(err, context.Canceled)`).
    #[must_use]
    pub const fn context_error(&self) -> Option<ContextError> {
        match self {
            Self::Interrupted(why) => Some(*why),
            Self::Refused(_) | Self::Failed(_) => None,
        }
    }
}
