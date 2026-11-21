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

//! The outcome of one refresh (Go's `outcome.go`): the agent's `Outcome` and `Decide`, over the
//! shared matrix in [`runhold_protocol::compose_outcome`].

pub use runhold_protocol::compose_outcome::{
    AuditResult, Cause, Determination, HistoryOutcome, RunCount, TerminalState,
    terminal_state_of_result,
};
use runhold_protocol::compose_outcome::{resolve_terminal, terminal};
use runhold_protocol::wire::{
    COMPOSE_REFRESH_RESULT_VERSION, ComposeInstanceResult, ComposeRefreshResult,
};

use super::exec::{Execution, FailureKind};
use super::postcondition::{InstanceOutcome, Postcondition};
use super::refusal::{Reason, Refusal};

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
