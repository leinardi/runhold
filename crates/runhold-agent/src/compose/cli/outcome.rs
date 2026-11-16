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

//! The outcome matrix (Go's `outcome.go`): what the agent concluded happened, why, and what every
//! surface downstream records for it.

use std::fmt;

use runhold_protocol::wire::{
    ActionStatus, COMPOSE_REFRESH_RESULT_VERSION, ComposeInstanceResult, ComposeRefreshResult,
};

use super::exec::{Execution, FailureKind};
use super::postcondition::{InstanceOutcome, Postcondition};
use super::refusal::{Reason, Refusal};

/// Declares a closed vocabulary with its wire text.
macro_rules! vocabulary {
    (
        $(#[$meta:meta])*
        $name:ident {
            $($(#[$variant_meta:meta])* $variant:ident => $text:literal,)+
        }
    ) => {
        $(#[$meta])*
        #[derive(Clone, Copy, Debug, PartialEq, Eq, Hash)]
        pub enum $name {
            $($(#[$variant_meta])* $variant,)+
        }

        impl $name {
            /// The text on the wire and in the records.
            #[must_use]
            pub const fn as_str(self) -> &'static str {
                match self {
                    $(Self::$variant => $text,)+
                }
            }
        }

        impl fmt::Display for $name {
            fn fmt(&self, formatter: &mut fmt::Formatter<'_>) -> fmt::Result {
                formatter.write_str(self.as_str())
            }
        }
    };
}

vocabulary! {
    /// What the agent concluded happened, from what it observed after `up` (Go's
    /// `Determination`).
    ///
    /// Not "did the command succeed": `--pull always` can land a digest newer than the one
    /// checked, `up` can exit zero having recreated nothing and non-zero having recreated
    /// everything. `Mixed` (Runhold looked and saw instances in different states) and
    /// `Unevaluated` (Runhold could not see) are kept apart so an audit record never claims
    /// knowledge it does not have.
    Determination {
        /// Every instance came back healthy on a new digest.
        Refreshed => "refreshed",
        /// Every instance is healthy on the digest it already had.
        Unchanged => "unchanged",
        /// The instances did not all reach the same state: an observation.
        Mixed => "mixed",
        /// The postcondition could not be established.
        Unevaluated => "unevaluated",
        /// Something changed that this operation never asked for: a project resource, the
        /// instance count, or the image reference.
        Unauthorized => "unauthorized-change",
        /// The command was force-killed or the caller went away; killing the client does not stop
        /// the daemon, so the effect is permanently unknown.
        Unknown => "unknown",
        /// The preflight refused and nothing ran.
        Refused => "refused",
    }
}

impl Determination {
    /// The determination `text` names, if this build names it.
    #[must_use]
    pub fn from_text(text: &str) -> Option<Self> {
        [
            Self::Refreshed,
            Self::Unchanged,
            Self::Mixed,
            Self::Unevaluated,
            Self::Unauthorized,
            Self::Unknown,
            Self::Refused,
        ]
        .into_iter()
        .find(|determination| determination.as_str() == text)
    }
}

vocabulary! {
    /// Why a determination came out the way it did (Go's `Cause`), so an operator reading a
    /// quarantine can tell very different situations apart.
    Cause {
        /// The engine could not be listed at all after the command.
        NodeUnobservable => "node-unobservable",
        /// Fewer instances than the frozen count were present when the wait ran out.
        InstancesMissing => "instances-missing",
        /// More instances than the frozen count were present.
        InstanceCountChanged => "instance-count-changed",
        /// An instance's digest could not be read on one side of the comparison.
        DigestUnobservable => "digest-unobservable",
        /// The instances ended in different states.
        InstancesDiffer => "instances-differ",
        /// An instance runs another repository or tag than the one authorized.
        ImageReferenceChanged => "image-reference-changed",
        /// A project network was created, deleted or replaced.
        NetworkChanged => "project-network-changed",
        /// A project volume was created, deleted or replaced.
        VolumeChanged => "project-volume-changed",
        /// The command exceeded its budget and its process group was killed.
        ForcedTermination => "forced-termination",
        /// The caller went away mid-operation; the child is killed the same way.
        Canceled => "canceled",
        /// The operation never ran; the refusal is the reason.
        PreflightRefused => "preflight-refused",
    }
}

vocabulary! {
    /// What the audit event records (Go's `AuditResult`): the controller's audit values, declared
    /// here because the agent must not link the controller's persistence.
    AuditResult {
        /// The refresh landed or was not needed.
        Success => "success",
        /// The refresh failed, or never ran.
        Failure => "failure",
        /// An observed mixed outcome; never for what Runhold could not see.
        Partial => "partial",
        /// Everything Runhold could not observe.
        Indeterminate => "indeterminate",
    }
}

vocabulary! {
    /// What the image update history row records (Go's `HistoryOutcome`).
    HistoryOutcome {
        /// A new digest landed.
        Applied => "applied",
        /// Nothing needed to change, or nothing ran.
        Skipped => "skipped",
        /// The command failed and changed nothing.
        Failed => "failed",
        /// Some instances refreshed, some not.
        Partial => "partial",
        /// The outcome could not be observed.
        Timeout => "timeout",
    }
}

vocabulary! {
    /// The scheduled-run summary bucket this target lands in (Go's `RunCount`): exclusive, and
    /// with no "scanned" value, since scanned is the total.
    RunCount {
        /// Counted as updated.
        Updated => "updated",
        /// Counted as failed.
        Failed => "failed",
        /// Counted as skipped.
        Skipped => "skipped",
    }
}

/// One row of the outcome matrix (Go's `TerminalState`): every surface downstream of a
/// determination, decided in one table so a state cannot be a success in one place and a failure
/// in another.
#[derive(Clone, Debug, PartialEq, Eq)]
pub struct TerminalState {
    /// The wire status the controller reads.
    pub status: ActionStatus,
    /// The audit result.
    pub audit: AuditResult,
    /// The history row's outcome.
    pub history: HistoryOutcome,
    /// The scheduled-run tally.
    pub count: RunCount,
    /// Whether this outcome raises a notification at all; a refusal raises none.
    pub notify: bool,
    /// Whether the target is blocked from further dispatch until an operator acknowledges it:
    /// exactly the outcomes Runhold could not observe.
    pub quarantine: bool,
}

/// The matrix itself (`terminal`).
///
/// The unobservable outcomes share a row because they are the same claim: something may have
/// happened and Runhold cannot say what. An unauthorized change was seen, yet lands there too:
/// what could not be observed is its scope.
fn terminal(determination: Determination) -> TerminalState {
    let row = |status, audit, history, count, quarantine| TerminalState {
        status,
        audit,
        history,
        count,
        notify: !matches!(determination, Determination::Refused),
        quarantine,
    };
    match determination {
        Determination::Refreshed => row(
            ActionStatus::Success,
            AuditResult::Success,
            HistoryOutcome::Applied,
            RunCount::Updated,
            false,
        ),
        Determination::Unchanged => row(
            ActionStatus::Success,
            AuditResult::Success,
            HistoryOutcome::Skipped,
            RunCount::Skipped,
            false,
        ),
        Determination::Mixed => row(
            ActionStatus::Partial,
            AuditResult::Partial,
            HistoryOutcome::Partial,
            RunCount::Failed,
            false,
        ),
        Determination::Unevaluated | Determination::Unauthorized | Determination::Unknown => row(
            ActionStatus::Partial,
            AuditResult::Indeterminate,
            HistoryOutcome::Timeout,
            RunCount::Failed,
            true,
        ),
        Determination::Refused => row(
            ActionStatus::Failure,
            AuditResult::Failure,
            HistoryOutcome::Skipped,
            RunCount::Skipped,
            false,
        ),
    }
}

/// The table and its one override (`resolveTerminal`): every instance healthy on the digest it
/// already had means "already current" after a clean `up`, and after a failed one it is the
/// proof that the command changed nothing.
fn resolve_terminal(determination: Determination, exit_code: i64) -> TerminalState {
    if determination == Determination::Unchanged && exit_code != 0 {
        return TerminalState {
            status: ActionStatus::Failure,
            audit: AuditResult::Failure,
            history: HistoryOutcome::Failed,
            count: RunCount::Failed,
            notify: true,
            quarantine: false,
        };
    }
    terminal(determination)
}

/// Resolves a result that crossed the wire to the terminal state the agent decided on
/// (`TerminalStateOfResult`); `None` for a determination this build does not name.
///
/// The determination alone is not enough: `unchanged` after a failed command is a failure, so the
/// exit code travels with it and the override is re-applied here.
#[must_use]
pub fn terminal_state_of_result(result: &ComposeRefreshResult) -> Option<TerminalState> {
    Determination::from_text(&result.determination)
        .map(|determination| resolve_terminal(determination, result.exit_code))
}

/// The terminal state of one refresh (Go's `Outcome`): what happened, why, and what every
/// surface downstream records.
#[derive(Clone, Debug, PartialEq, Eq)]
pub struct Outcome {
    /// The matrix row.
    pub state: TerminalState,
    /// What happened.
    pub determination: Determination,
    /// Why; `None` for a plain refreshed or unchanged outcome.
    pub cause: Option<Cause>,
    /// The preflight's reason, set only when the operation never ran.
    pub refusal: Option<Reason>,
    /// The refusal's sentence, built from validated derived values, never from CLI output.
    pub detail: String,
    /// The CLI's exit code, -1 when it never ran or was killed.
    pub exit_code: i64,
    /// The CLI's failure class; its own text is never kept.
    pub failure: FailureKind,
    /// Set when the command failed but the postcondition proved the refresh landed anyway.
    pub cli_warning: bool,
    /// The digest observed afterwards, never the one expected; empty when the instances do not
    /// share one.
    pub digest: String,
    /// The per-instance table.
    pub instances: Vec<InstanceOutcome>,
}

impl Outcome {
    /// The terminal state of an operation the preflight would not admit (`Refused`): a
    /// first-class outcome, since "this cannot be refreshed, and here is why" is what the rest of
    /// Runhold records and shows.
    #[must_use]
    pub fn refused(refusal: &Refusal) -> Self {
        Self {
            state: terminal(Determination::Refused),
            determination: Determination::Refused,
            cause: Some(Cause::PreflightRefused),
            refusal: Some(refusal.reason()),
            detail: refusal.detail().to_owned(),
            exit_code: -1,
            failure: FailureKind::None,
            cli_warning: false,
            digest: String::new(),
            instances: Vec::new(),
        }
    }

    fn new(
        determination: Determination,
        cause: Option<Cause>,
        execution: Execution,
        post: Option<Postcondition>,
    ) -> Self {
        let exit_code = i64::from(execution.exit_code);
        let (digest, instances) =
            post.map_or_else(Default::default, |post| (post.digest, post.instances));
        Self {
            state: resolve_terminal(determination, exit_code),
            determination,
            cause,
            refusal: None,
            detail: String::new(),
            exit_code,
            failure: execution.failure,
            cli_warning: false,
            digest,
            instances,
        }
    }

    /// What travels back to the controller (`WireResult`): closed vocabularies, values read from
    /// the daemon and an exit code; no CLI output of any kind.
    #[must_use]
    pub fn wire_result(&self) -> ComposeRefreshResult {
        ComposeRefreshResult {
            version: COMPOSE_REFRESH_RESULT_VERSION,
            determination: self.determination.as_str().to_owned(),
            cause: self.cause.map_or("", Cause::as_str).to_owned(),
            refusal: self.refusal.map_or("", Reason::as_str).to_owned(),
            detail: self.detail.clone(),
            quarantine: self.state.quarantine,
            cli_warning: self.cli_warning,
            exit_code: self.exit_code,
            failure: self.failure.as_str().to_owned(),
            digest: self.digest.clone(),
            instances: self
                .instances
                .iter()
                .map(|instance| ComposeInstanceResult {
                    container_id: instance.container_id.clone(),
                    number: instance.number,
                    image_ref: instance.image_ref.clone(),
                    digest: instance.digest.clone(),
                    refreshed: instance.refreshed,
                    settled: instance.settled,
                    health: instance.health.clone(),
                })
                .collect(),
        }
    }
}

/// Names the terminal state of one refresh from how the command ended and what the node looked
/// like afterwards (`Decide`).
///
/// The postcondition decides: a non-zero exit whose postcondition proves every instance moved is
/// a success with a warning. A forced kill overrides the observation entirely, since killing the
/// client does not stop the daemon.
#[must_use]
pub fn decide(execution: &Execution, post: Option<Postcondition>) -> Outcome {
    if execution.indeterminate() {
        let cause = if execution.failure == FailureKind::Canceled {
            Cause::Canceled
        } else {
            Cause::ForcedTermination
        };
        return Outcome::new(Determination::Unknown, Some(cause), *execution, None);
    }
    let Some(post) = post else {
        // No observation at all, for a command that ran: the unevaluated row, not a quiet
        // success.
        return Outcome::new(
            Determination::Unevaluated,
            Some(Cause::NodeUnobservable),
            *execution,
            None,
        );
    };
    let (determination, cause) = (post.determination, post.cause);
    let mut outcome = Outcome::new(determination, cause, *execution, Some(post));
    outcome.cli_warning = execution.exit_code != 0 && determination == Determination::Refreshed;
    outcome
}
