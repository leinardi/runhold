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

//! A failed Engine call as the executor, the log streams and the terminal sessions see it: the
//! text Go's error carries and the one fact they branch on, its kind (Go's `errors.Is` on a
//! `dockerclient` sentinel). `runhold_docker::Error` builds only inside its crate, so the fakes
//! these modules are tested with build this instead.

use std::fmt;

use runhold_docker::{ErrorKind, Landed};

/// A failed Engine call.
#[derive(Clone, Debug, PartialEq, Eq)]
pub struct Failure {
    kind: ErrorKind,
    message: String,
    landed: Landed,
}

impl Failure {
    /// A failure of `kind` whose whole text is `message`.
    pub fn new(kind: ErrorKind, message: impl Into<String>) -> Self {
        Self {
            kind,
            message: message.into(),
            landed: Landed::No,
        }
    }

    /// The same failure, marked as a service update that may have been applied.
    #[must_use]
    pub const fn maybe_landed(mut self) -> Self {
        self.landed = Landed::Unknown;
        self
    }

    /// A failure with no kind of its own (Go's plain `errors.New`).
    pub fn other(message: impl Into<String>) -> Self {
        Self::new(ErrorKind::Other, message)
    }

    /// What the failure is.
    #[must_use]
    pub const fn kind(&self) -> ErrorKind {
        self.kind
    }

    /// Whether a failed service update may have been applied anyway.
    #[must_use]
    pub const fn landed(&self) -> Landed {
        self.landed
    }
}

impl fmt::Display for Failure {
    fn fmt(&self, formatter: &mut fmt::Formatter<'_>) -> fmt::Result {
        formatter.write_str(&self.message)
    }
}

impl std::error::Error for Failure {}

impl From<runhold_docker::Error> for Failure {
    fn from(error: runhold_docker::Error) -> Self {
        Self {
            landed: error.landed(),
            ..Self::new(error.kind(), error.to_string())
        }
    }
}
