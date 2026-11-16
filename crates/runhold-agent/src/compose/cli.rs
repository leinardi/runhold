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

//! Go's `internal/composecli`: the agent side of a Compose digest refresh, from the preflight
//! that must pass before `compose up` may run, through the one command itself, to the outcome
//! named from what the node looks like afterwards.
//!
//! The operation is narrow, re-resolving one service's tag to whatever the registry now serves,
//! and every check here keeps it narrow. A refresh against a project whose files the daemon reads
//! differently, whose declaration changed since Runhold looked, whose instances are
//! mid-transition, or whose project-level network does not exist yet would be a spec change, a
//! scale change or a resource-creating operation wearing a digest refresh's clothes. The core
//! invariant holds by construction: the CLI only ever pulls and recreates the same declared
//! project with the same references, never changing a declared value.
//!
//! - Nothing is assumed from the controller's view: the dispatch binding's image, platform and
//!   registry are compared against what the agent observes, and any mismatch refuses. Only
//!   `anonymously_resolved` is consumed as policy input, never re-derived.
//! - Every check is TOCTOU-sensitive, so the preflight runs at admission and the declared-resource
//!   gate again immediately before `up` ([`check_declared_resources`]).
//! - Refusals are a closed vocabulary ([`Reason`]) whose details are built from validated,
//!   derived values, never from CLI output, which can quote the environment values that must not
//!   escape.
//!
//! This is the one module that runs the Compose CLI for a mutation ([`execute`]);
//! `compose::probe`'s runner is the other process spawn, for read-only invocations.

mod exec;
mod gate;
mod instances;
mod invoke;
mod outcome;
mod postcondition;
mod preflight;
mod project;
mod quiescence;
mod refresh;
mod refusal;
mod resources;
#[cfg(test)]
mod tests;

pub use exec::{
    CLI_BUDGET, Escalation, Execution, FailureKind, Invocation, REAP_WAIT, TERMINATE_GRACE,
    Termination, execute, refresh_args,
};
pub use gate::{Claim, Gate};
pub use outcome::{
    AuditResult, Cause, Determination, HistoryOutcome, Outcome, RunCount, TerminalState, decide,
    terminal_state_of_result,
};
pub use postcondition::{
    Answer, InstanceOutcome, Node, POSTCONDITION_WAIT, Postcondition, SETTLE_INTERVAL,
};
pub use preflight::{
    Admission, Binding, Facts, Options, Target, bind, check_declared_resources, preflight,
};
pub use quiescence::Quiescence;
pub use refresh::{AGENT_BUDGET, PREFLIGHT_BUDGET, Request, Timings, refresh};
pub use refusal::{Error, REFUSED, Reason, Refusal};
pub use resources::ResourceSnapshot;
