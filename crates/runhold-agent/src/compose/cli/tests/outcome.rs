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

//! The outcome matrix (`outcome_test.go`).

use runhold_protocol::wire::{ActionStatus, COMPOSE_REFRESH_RESULT_VERSION};

use super::super::{
    AuditResult, Cause, Determination, Execution, FailureKind, HistoryOutcome, InstanceOutcome,
    Outcome, Postcondition, Reason, Refusal, RunCount, Termination, decide,
};

fn completed(exit_code: i32) -> Execution {
    Execution {
        exit_code,
        termination: Termination::Completed,
        failure: if exit_code == 0 {
            FailureKind::None
        } else {
            FailureKind::Unclassified
        },
    }
}

fn killed(failure: FailureKind) -> Execution {
    Execution {
        exit_code: -1,
        termination: Termination::Forced,
        failure,
    }
}

fn post(determination: Determination, cause: Option<Cause>) -> Postcondition {
    Postcondition {
        determination,
        cause,
        instances: Vec::new(),
        digest: String::new(),
    }
}

/// One row of `TestTerminalStateMatrix`.
struct Row {
    name: &'static str,
    execution: Execution,
    post: Postcondition,
    determined: Determination,
    status: ActionStatus,
    audit: AuditResult,
    history: HistoryOutcome,
    count: RunCount,
    quarantine: bool,
    warning: bool,
}

/// The rows of `TestTerminalStateMatrix`.
fn matrix() -> [Row; 8] {
    [
        Row {
            name: "exit 0, every instance refreshed",
            execution: completed(0),
            post: post(Determination::Refreshed, None),
            determined: Determination::Refreshed,
            status: ActionStatus::Success,
            audit: AuditResult::Success,
            history: HistoryOutcome::Applied,
            count: RunCount::Updated,
            quarantine: false,
            warning: false,
        },
        Row {
            name: "exit 0, nothing changed because it was already current",
            execution: completed(0),
            post: post(Determination::Unchanged, None),
            determined: Determination::Unchanged,
            status: ActionStatus::Success,
            audit: AuditResult::Success,
            history: HistoryOutcome::Skipped,
            count: RunCount::Skipped,
            quarantine: false,
            warning: false,
        },
        Row {
            // The postcondition decides: `up` reports its trouble, not whether the digest landed.
            name: "non-zero exit, but the postcondition proves every instance refreshed",
            execution: completed(1),
            post: post(Determination::Refreshed, None),
            determined: Determination::Refreshed,
            status: ActionStatus::Success,
            audit: AuditResult::Success,
            history: HistoryOutcome::Applied,
            count: RunCount::Updated,
            quarantine: false,
            warning: true,
        },
        Row {
            name: "non-zero exit, and the postcondition proves nothing changed",
            execution: completed(1),
            post: post(Determination::Unchanged, None),
            determined: Determination::Unchanged,
            status: ActionStatus::Failure,
            audit: AuditResult::Failure,
            history: HistoryOutcome::Failed,
            count: RunCount::Failed,
            quarantine: false,
            warning: false,
        },
        Row {
            // Knowledge rather than the lack of it: `partial`, not `indeterminate`.
            name: "observed mixed",
            execution: completed(0),
            post: post(Determination::Mixed, Some(Cause::InstancesDiffer)),
            determined: Determination::Mixed,
            status: ActionStatus::Partial,
            audit: AuditResult::Partial,
            history: HistoryOutcome::Partial,
            count: RunCount::Failed,
            quarantine: false,
            warning: false,
        },
        Row {
            name: "the postcondition could not be evaluated",
            execution: completed(0),
            post: post(Determination::Unevaluated, Some(Cause::NodeUnobservable)),
            determined: Determination::Unevaluated,
            status: ActionStatus::Partial,
            audit: AuditResult::Indeterminate,
            history: HistoryOutcome::Timeout,
            count: RunCount::Failed,
            quarantine: true,
            warning: false,
        },
        Row {
            name: "a project resource was created, deleted or replaced",
            execution: completed(0),
            post: post(Determination::Unauthorized, Some(Cause::VolumeChanged)),
            determined: Determination::Unauthorized,
            status: ActionStatus::Partial,
            audit: AuditResult::Indeterminate,
            history: HistoryOutcome::Timeout,
            count: RunCount::Failed,
            quarantine: true,
            warning: false,
        },
        Row {
            // Never conclusive, whatever the node looks like afterwards.
            name: "forced kill",
            execution: killed(FailureKind::Timeout),
            post: post(Determination::Refreshed, None),
            determined: Determination::Unknown,
            status: ActionStatus::Partial,
            audit: AuditResult::Indeterminate,
            history: HistoryOutcome::Timeout,
            count: RunCount::Failed,
            quarantine: true,
            warning: false,
        },
    ]
}

/// Go: `TestTerminalStateMatrix` (its subtests are the rows of [`matrix`])
#[test]
fn terminal_state_matrix() {
    for row in matrix() {
        let name = row.name;

        let outcome = decide(&row.execution, Some(row.post));

        assert_eq!(outcome.determination, row.determined, "{name}");
        assert_eq!(outcome.state.status, row.status, "{name}");
        assert_eq!(outcome.state.audit, row.audit, "{name}");
        assert_eq!(outcome.state.history, row.history, "{name}");
        assert_eq!(outcome.state.count, row.count, "{name}");
        assert_eq!(outcome.state.quarantine, row.quarantine, "{name}");
        assert_eq!(outcome.cli_warning, row.warning, "{name}");
    }
}

/// Go: `TestForcedKillIsNeverUpgradedByWhatIsSeenAfterwards`
#[test]
fn forced_kill_is_never_upgraded_by_what_is_seen_afterwards() {
    // The most favorable observation: every instance back, healthy, on a new digest.
    let perfect = Postcondition {
        digest: "sha256:new".to_owned(),
        ..post(Determination::Refreshed, None)
    };

    let outcome = decide(&killed(FailureKind::Timeout), Some(perfect));

    assert_eq!(outcome.determination, Determination::Unknown);
    assert!(outcome.state.quarantine, "a forced kill did not quarantine");
    assert_eq!(outcome.cause, Some(Cause::ForcedTermination));
}

/// Go: `TestCanceledIsItsOwnCause`
#[test]
fn canceled_is_its_own_cause() {
    let outcome = decide(&killed(FailureKind::Canceled), None);

    assert_eq!(outcome.determination, Determination::Unknown);
    assert!(
        outcome.state.quarantine,
        "a cancelled kill did not quarantine"
    );
    assert_eq!(outcome.cause, Some(Cause::Canceled));
}

/// Go: `TestRefusedOutcome`
#[test]
fn refused_outcome() {
    let outcome = Outcome::refused(&Refusal::new(
        Reason::NoCredential,
        "no credential for docker.io",
    ));

    assert_eq!(outcome.state.status, ActionStatus::Failure);
    assert_eq!(outcome.state.audit, AuditResult::Failure);
    // Nothing ran: nothing is uncertain, and nothing is worth telling an operator about twice.
    assert!(
        !outcome.state.quarantine,
        "a refusal quarantined the target"
    );
    assert!(!outcome.state.notify, "a refusal raised a notification");
    assert_eq!(outcome.state.history, HistoryOutcome::Skipped);
    assert_eq!(outcome.state.count, RunCount::Skipped);
    assert_eq!(outcome.refusal, Some(Reason::NoCredential));
}

/// Go: `TestWireResultCarriesOnlyDerivedValues`
#[test]
fn wire_result_carries_only_derived_values() {
    let outcome = decide(
        &completed(0),
        Some(Postcondition {
            instances: vec![
                InstanceOutcome {
                    container_id: "container-1".to_owned(),
                    number: 1,
                    image_ref: "nginx:1".to_owned(),
                    digest: "sha256:new".to_owned(),
                    refreshed: true,
                    settled: true,
                    health: "healthy".to_owned(),
                },
                InstanceOutcome {
                    container_id: "container-2".to_owned(),
                    number: 2,
                    image_ref: "nginx:1".to_owned(),
                    digest: "sha256:old".to_owned(),
                    settled: true,
                    ..InstanceOutcome::default()
                },
            ],
            ..post(Determination::Mixed, Some(Cause::InstancesDiffer))
        }),
    );

    let result = outcome.wire_result();

    assert_eq!(result.version, COMPOSE_REFRESH_RESULT_VERSION);
    assert_eq!(result.determination, "mixed");
    let refreshed: Vec<bool> = result
        .instances
        .iter()
        .map(|instance| instance.refreshed)
        .collect();
    assert_eq!(refreshed, [true, false], "the per-instance table");
    // Empty rather than one instance's value: history is written from this.
    assert_eq!(result.digest, "");
}
