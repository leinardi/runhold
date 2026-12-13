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

//! The preflight's closed vocabulary of refusals, and the error every check answers.
//!
//! Closed on purpose: a [`Reason`] reaches the controller as a disabled reason and the logs as a
//! classification, and both need a set that can be enumerated, translated and reasoned about. A
//! free string would put arbitrary CLI text on that path, which is exactly what this module
//! refuses to do. The detail beside a reason is built from validated, derived values only.

use std::fmt;

use runhold_protocol::go_text;

/// Go's `ErrRefused` text: the class of every preflight refusal.
///
/// Like the probe's, a refusal is a statement about the current state of the node and the
/// project, not a transient failure: a retry against the same facts gets the same answer.
pub const REFUSED: &str = "compose refresh preflight refused";

/// Every reason one preflight can refuse with (Go's `Reason` constants).
#[derive(Clone, Copy, Debug, PartialEq, Eq, Hash)]
pub enum Reason {
    /// The facts the controller decided against are not the facts the agent observes now.
    BindingMismatch,
    /// The pinned Compose plugin is missing or unusable.
    CliUnavailable,
    /// No usable credential exists for the registry the target image comes from, and the
    /// controller did not resolve it anonymously.
    NoCredential,
    /// The project's own files are a shape this refresh cannot account for (`compose::scan`).
    ProjectUnsupported,
    /// A configured project file cannot be read.
    FilesUnreadable,
    /// The agent cannot show that a path names the same file to it and to the daemon.
    PathIdentityUnproven,
    /// Nothing on this node is running the target service.
    NoInstances,
    /// This node has no `compose_projects` entry for the project the operation names: one
    /// Runhold was never told about, whose answer is to configure it, not to look at containers.
    ProjectNotConfigured,
    /// The operation names no Compose service to act on.
    NoTargetService,
    /// The target is a `compose run` invocation rather than a service instance.
    OneOff,
    /// The instances cannot be told apart by container number.
    AmbiguousInstances,
    /// At least one instance is stopped or mid-transition.
    NotAllRunning,
    /// An instance's current image digest cannot be read, so there is nothing to compare the
    /// digest after the refresh against. Refused before the command: found afterwards it would be
    /// an unknown outcome and a quarantine for a refresh that may have gone perfectly.
    DigestUnreadable,
    /// A project resource exists but nothing about it would distinguish it from a replacement
    /// wearing its name.
    ResourceIdentityUnprovable,
    /// The instances backing the service are no longer the ones the preflight froze, which
    /// invalidates every other check at once.
    InstancesChanged,
    /// The instances do not all run the same image.
    MixedImages,
    /// The running image is not the repository and tag Runhold checked.
    ImageMismatch,
    /// The project no longer declares the target service.
    ServiceNotDeclared,
    /// The declaration changed since the instances were created.
    ConfigHashDrift,
    /// A project-level network or volume the project declares does not exist, or exists but
    /// cannot be proven to be this project's.
    DeclaredResourceMissing,
    /// An allowlisted Compose invocation did not produce a usable answer.
    CliFailed,
    /// This node is already running a refresh for the same service. Refused rather than queued:
    /// waiting would start it right after the first was force-killed, while the daemon may still
    /// be finishing it.
    RefreshInFlight,
    /// The agent's Docker endpoint is not one a child process can be pinned to (a unix socket
    /// only); falling back to the default socket would mutate another engine than the one
    /// Runhold inspected.
    DaemonEndpointUnsupported,
    /// One of the target's instances is the agent's own container, or the agent runs in a
    /// container it could not identify: no refresh may replace the agent running it.
    SelfRefresh,
}

impl Reason {
    /// The text on the wire and in the logs.
    #[must_use]
    pub const fn as_str(self) -> &'static str {
        match self {
            Self::BindingMismatch => "binding-mismatch",
            Self::CliUnavailable => "compose-cli-unavailable",
            Self::NoCredential => "no-registry-credential",
            Self::ProjectUnsupported => "project-shape-unsupported",
            Self::FilesUnreadable => "project-files-unreadable",
            Self::PathIdentityUnproven => "path-identity-unproven",
            Self::NoInstances => "no-instances",
            Self::ProjectNotConfigured => "project-not-configured",
            Self::NoTargetService => "no-target-service",
            Self::OneOff => "one-off-container",
            Self::AmbiguousInstances => "ambiguous-container-numbering",
            Self::NotAllRunning => "instances-not-all-running",
            Self::DigestUnreadable => "image-digest-unreadable",
            Self::ResourceIdentityUnprovable => "resource-identity-unprovable",
            Self::InstancesChanged => "instances-changed",
            Self::MixedImages => "instances-run-different-images",
            Self::ImageMismatch => "image-reference-mismatch",
            Self::ServiceNotDeclared => "service-not-declared",
            Self::ConfigHashDrift => "config-hash-drift",
            Self::DeclaredResourceMissing => "declared-resource-missing",
            Self::CliFailed => "compose-cli-failed",
            Self::RefreshInFlight => "refresh-in-flight",
            Self::DaemonEndpointUnsupported => "daemon-endpoint-unsupported",
            Self::SelfRefresh => "self-refresh",
        }
    }
}

impl fmt::Display for Reason {
    fn fmt(&self, formatter: &mut fmt::Formatter<'_>) -> fmt::Result {
        formatter.write_str(self.as_str())
    }
}

/// One refusal (Go's `RefusalError`): why, and a detail built only from validated derived values.
#[derive(Clone, Debug, PartialEq, Eq, thiserror::Error)]
#[error("{REFUSED}: {reason}: {detail}")]
pub struct Refusal {
    reason: Reason,
    detail: String,
}

impl Refusal {
    /// A refusal for `reason`, with its sentence.
    #[must_use]
    pub fn new(reason: Reason, detail: impl Into<String>) -> Self {
        Self {
            reason,
            detail: detail.into(),
        }
    }

    /// Why.
    #[must_use]
    pub const fn reason(&self) -> Reason {
        self.reason
    }

    /// The refusal's sentence, which an operator can act on.
    #[must_use]
    pub fn detail(&self) -> &str {
        &self.detail
    }
}

/// What a check answers when it cannot pass.
///
/// Two kinds, and callers must tell them apart. A [`Refusal`] is a verdict: it becomes the
/// workload's disabled reason, and a retry against the same facts gets the same answer. A
/// [`Error::Failed`] (an agent shutting down, a deadline that expired, an engine that stopped
/// answering) says nothing about the project and must not be recorded as if it did.
#[derive(Clone, Debug, PartialEq, Eq, thiserror::Error)]
pub enum Error {
    /// A verdict about the project.
    #[error(transparent)]
    Refused(#[from] Refusal),
    /// Anything else, its text as Go wraps it (`compose config --services: context canceled`).
    #[error("{0}")]
    Failed(String),
}

impl Error {
    /// The refusal reason this error carries, if it is a refusal (Go's `ReasonOf`).
    #[must_use]
    pub const fn reason(&self) -> Option<Reason> {
        match self {
            Self::Refused(refusal) => Some(refusal.reason),
            Self::Failed(_) => None,
        }
    }
}

/// Go's `refuse`.
pub(super) fn refuse(reason: Reason, detail: impl Into<String>) -> Refusal {
    Refusal::new(reason, detail)
}

/// The most of a name a refusal detail keeps, in bytes (`maxDetailName`).
const MAX_DETAIL_NAME: usize = 64;

/// Bounds and strips a name before it reaches a refusal detail (`safeName`).
///
/// These come from CLI stdout and from the project's own files, which are operator-controlled
/// text: a control character, or a great deal of one, in a reason that reaches logs and the API is
/// a small problem, but one this module promises not to have. The bound is a byte count checked
/// before each character, so the kept text can run a few bytes past it, as Go's does.
pub(super) fn safe_name(name: &str) -> String {
    let mut out = String::new();
    for character in name.chars() {
        if out.len() >= MAX_DETAIL_NAME {
            out.push('…');
            break;
        }
        out.push(if go_text::is_print(character) {
            character
        } else {
            '?'
        });
    }
    out
}

/// [`safe_name`] as Go's `%q` prints it.
pub(super) fn quoted(name: &str) -> String {
    go_text::quote(&safe_name(name))
}

/// The 12 characters of a container ID Docker itself displays (`short`): full IDs are not
/// secret, but a refusal an operator reads should match what `docker ps` shows them.
pub(super) fn short(container_id: &str) -> &str {
    container_id.get(..12).unwrap_or(container_id)
}
