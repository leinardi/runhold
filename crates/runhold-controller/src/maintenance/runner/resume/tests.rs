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

//! How a resumed run reads an agent service's gate from its root's workset.

use std::collections::HashSet;

use super::*;
use crate::maintenance::self_targets::SelfAgent;

fn target(state: &str, result: Option<&str>, gate_state: &str) -> Target {
    Target {
        ordinal: 0,
        target_type: "service".to_owned(),
        target_id: "svc-agent".to_owned(),
        target_name: "runhold_agent".to_owned(),
        planned_ref: "docker.io/runhold/agent:latest".to_owned(),
        planned_old_digest: "sha256:old".to_owned(),
        planned_new_digest: Some("sha256:new".to_owned()),
        state: state.to_owned(),
        result: result.map(str::to_owned),
        operation_id: None,
        gate_baseline: None,
        gate_state: gate_state.to_owned(),
        rollout_state: "none".to_owned(),
        rollout_floor: None,
        rollout_old_image: None,
        rollout_new_image: None,
        rollout_foreign: false,
        rollout_dispatch_result: None,
        rollout_dispatch_detail: None,
        rollout_result: None,
        rollout_detail: None,
        rollout_run_id: None,
    }
}

fn baseline() -> Baseline {
    Baseline {
        version: 10,
        agents: vec![SelfAgent {
            agent_id: "agent-1".to_owned(),
            container_id: "c-old".to_owned(),
        }],
        nodes: HashSet::from(["node-1".to_owned()]),
        tasks: HashSet::from(["t-old".to_owned()]),
        mark: 7,
    }
}

/// A gate the restart left waiting is finished from its recorded baseline, toward the digest
/// its refresh asked for, against a readiness count of this process, never the old one.
#[test]
fn a_waiting_gate_resumes_from_its_baseline() {
    let mut waiting = target(
        ops_workset::STATE_DONE,
        Some("success"),
        ops_workset::GATE_WAITING,
    );
    waiting.gate_baseline = Some(serde_json::to_string(&baseline()).expect("a baseline"));
    let Some(ResumedGate::Waiting {
        baseline: restored,
        requested,
    }) = resumed_gate(&waiting, 42)
    else {
        panic!("a waiting gate");
    };
    assert_eq!(requested, "sha256:new");
    assert_eq!(restored.mark, 42);
    assert_eq!(
        Baseline {
            mark: 7,
            ..restored
        },
        baseline()
    );
}

/// Only a refresh that landed, with its baseline recorded, can still pass; everything else that
/// was dispatched blocks the controller.
#[test]
fn a_gate_that_cannot_pass_blocks() {
    let blocks = |target: &Target| matches!(resumed_gate(target, 1), Some(ResumedGate::Failed(_)));
    assert!(blocks(&target(
        ops_workset::STATE_DONE,
        Some("failure"),
        ops_workset::GATE_WAITING
    )));
    assert!(blocks(&target(
        ops_workset::STATE_DONE,
        Some("indeterminate"),
        ops_workset::GATE_WAITING
    )));
    assert!(blocks(&target(
        ops_workset::STATE_DISPATCHED,
        None,
        ops_workset::GATE_WAITING
    )));
    assert!(blocks(&target(
        ops_workset::STATE_DONE,
        Some("success"),
        ops_workset::GATE_WAITING
    )));
    assert!(blocks(&target(
        ops_workset::STATE_SKIPPED,
        None,
        ops_workset::GATE_FAILED
    )));
    assert!(matches!(
        resumed_gate(
            &target(ops_workset::STATE_SKIPPED, None, ops_workset::GATE_PASSED),
            1
        ),
        Some(ResumedGate::Passed)
    ));
    assert!(
        resumed_gate(
            &target(ops_workset::STATE_PENDING, None, ops_workset::GATE_NONE),
            1
        )
        .is_none()
    );
}

/// A target still pending was never sent: a gate recorded for it, by a run the shutdown cut short
/// before the refresh, says nothing, and the resumed run sends the refresh instead.
#[test]
fn a_pending_target_has_no_resumed_gate() {
    for gate in [ops_workset::GATE_PASSED, ops_workset::GATE_FAILED] {
        assert!(
            resumed_gate(&target(ops_workset::STATE_PENDING, None, gate), 1).is_none(),
            "{gate}"
        );
    }
}

/// A target with no gate recorded, an application's, is no agent dependency: it neither passes nor
/// blocks anything once done.
#[test]
fn a_target_with_no_gate_has_no_resumed_gate() {
    assert!(
        resumed_gate(
            &target(
                ops_workset::STATE_DONE,
                Some("success"),
                ops_workset::GATE_NONE
            ),
            1
        )
        .is_none()
    );
}
