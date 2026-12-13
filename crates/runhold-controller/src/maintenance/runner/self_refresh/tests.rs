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

//! The self gate's judgement (maintenance.md §10.14), one look at a time.

use std::collections::{BTreeMap, HashSet};

use super::*;

const OLD: &str = "sha256:old";
const NEW: &str = "sha256:new";

/// An agent service at version 10, its agent in `old-container` on `node-1`.
fn baseline() -> Baseline {
    Baseline {
        version: 10,
        agents: vec![SelfAgent {
            agent_id: "agent-1".to_owned(),
            container_id: "old-container".to_owned(),
        }],
        nodes: HashSet::from(["node-1".to_owned()]),
        tasks: HashSet::from(["t-old".to_owned()]),
        mark: 5,
    }
}

/// The service at `version` in `state`, its spec on `digest`, one replica wanted.
fn service(version: i64, state: Option<&str>, digest: &str) -> Service {
    Service {
        service_id: "svc-agent".to_owned(),
        name: "runhold_agent".to_owned(),
        mode: "replicated".to_owned(),
        replicas_desired: Some(1),
        image_ref: "runhold/agent:latest".to_owned(),
        image_digest: Some(digest.to_owned()),
        version,
        update_state: state.map(str::to_owned),
        ..Service::default()
    }
}

/// A running task on `node` at `version`, running `digest` in `container`.
fn task(task_id: &str, node: &str, version: i64, digest: &str, container: &str) -> Task {
    Task {
        task_id: task_id.to_owned(),
        service_id: Some("svc-agent".to_owned()),
        node_id: Some(node.to_owned()),
        image_ref: format!("runhold/agent:latest@{digest}"),
        image_digest: Some(digest.to_owned()),
        current_state: "running".to_owned(),
        desired_state: "running".to_owned(),
        container_id: Some(container.to_owned()),
        version,
        ..Task::default()
    }
}

/// A look at `service` with `running`, the agent in `agent_container`, a fresh mark and
/// `node-1` ready.
fn look(service: Service, running: Vec<Task>, agent_container: &str) -> Observation {
    Observation {
        service: Some(service),
        running,
        agent_containers: BTreeMap::from([("agent-1".to_owned(), agent_container.to_owned())]),
        ready_nodes: HashSet::from(["node-1".to_owned()]),
        fresh: true,
        busy: false,
        quarantined: None,
    }
}

/// A look after a refresh to `sha256:new` that did everything it should.
fn refreshed() -> Observation {
    look(
        service(12, Some("completed"), &format!("runhold/agent@{NEW}")),
        vec![task("t-new", "node-1", 11, NEW, "new-container")],
        "new-container",
    )
}

fn waits(verdict: &Verdict) -> bool {
    matches!(verdict, Verdict::Wait(_))
}

#[test]
fn a_finished_refresh_whose_agent_came_back_in_a_new_task_passes() {
    assert_eq!(judge(&baseline(), Some(NEW), &refreshed()), Verdict::Pass);
}

#[test]
fn an_already_current_agent_meets_the_dependency() {
    let seen = look(
        service(10, None, OLD),
        vec![task("t-old", "node-1", 3, OLD, "old-container")],
        "old-container",
    );
    assert_eq!(judge(&baseline(), None, &seen), Verdict::Pass);
}

#[test]
fn an_old_completed_rollout_does_not_decide() {
    let mut seen = refreshed();
    if let Some(service) = &mut seen.service {
        service.version = 10;
    }
    let verdict = judge(&baseline(), Some(NEW), &seen);
    assert!(waits(&verdict), "{verdict:?}");
}

#[test]
fn an_old_rollback_does_not_decide() {
    let seen = look(
        service(10, Some("rollback_completed"), OLD),
        vec![task("t-old", "node-1", 3, OLD, "old-container")],
        "old-container",
    );
    let verdict = judge(&baseline(), Some(NEW), &seen);
    assert!(
        waits(&verdict),
        "an older update's rollback is not this one's: {verdict:?}"
    );
}

#[test]
fn a_rollback_of_the_new_rollout_stops_the_phase() {
    for state in [
        "rollback_started",
        "rollback_paused",
        "rollback_completed",
        "paused",
    ] {
        let mut seen = refreshed();
        if let Some(service) = &mut seen.service {
            service.update_state = Some(state.to_owned());
        }
        let verdict = judge(&baseline(), Some(NEW), &seen);
        assert!(matches!(verdict, Verdict::Fail(_)), "{state}: {verdict:?}");
    }
}

#[test]
fn a_rollout_still_under_way_waits() {
    let mut seen = refreshed();
    if let Some(service) = &mut seen.service {
        service.update_state = Some("updating".to_owned());
    }
    let verdict = judge(&baseline(), Some(NEW), &seen);
    assert!(waits(&verdict), "{verdict:?}");
}

#[test]
fn a_service_on_another_digest_than_requested_fails() {
    let mut seen = refreshed();
    if let Some(service) = &mut seen.service {
        service.image_digest = Some("sha256:other".to_owned());
    }
    assert!(matches!(
        judge(&baseline(), Some(NEW), &seen),
        Verdict::Fail(_)
    ));
}

#[test]
fn a_service_gone_fails() {
    let seen = Observation {
        service: None,
        ..refreshed()
    };
    assert!(matches!(judge(&baseline(), None, &seen), Verdict::Fail(_)));
}

#[test]
fn a_reconnect_of_the_same_container_is_not_a_replacement() {
    // The old container, named short: still one container.
    let mut seen = refreshed();
    seen.agent_containers
        .insert("agent-1".to_owned(), "old-cont".to_owned());
    let verdict = judge(&baseline(), Some(NEW), &seen);
    assert!(
        matches!(&verdict, Verdict::Wait(why) if why.contains("old container")),
        "{verdict:?}"
    );
}

#[test]
fn an_agent_outside_the_service_s_tasks_waits() {
    let mut seen = refreshed();
    seen.agent_containers
        .insert("agent-1".to_owned(), "elsewhere".to_owned());
    assert!(waits(&judge(&baseline(), Some(NEW), &seen)));
    seen.agent_containers.clear();
    assert!(
        waits(&judge(&baseline(), Some(NEW), &seen)),
        "a missing agent waits too"
    );
}

#[test]
fn nothing_sent_is_blocked_while_an_update_is_under_way() {
    for state in ["updating", "rollback_started", "paused", "rollback_paused"] {
        let seen = look(
            service(10, Some(state), OLD),
            vec![task("t-old", "node-1", 3, OLD, "old-container")],
            "old-container",
        );
        let verdict = judge(&baseline(), None, &seen);
        assert!(waits(&verdict), "{state}: {verdict:?}");
    }
}

#[test]
fn stale_or_partial_tasks_fail_the_coverage_check() {
    let cases: [(&str, Vec<Task>); 4] = [
        ("no task", Vec::new()),
        (
            "a task that was running at the baseline, its version past the service's",
            vec![task("t-old", "node-1", 99, NEW, "new-container")],
        ),
        (
            "a task on the old digest",
            vec![task("t-new", "node-1", 11, OLD, "new-container")],
        ),
        (
            "one replica too many",
            vec![
                task("t-new", "node-1", 11, NEW, "new-container"),
                task("t-more", "node-1", 11, NEW, "more-container"),
            ],
        ),
    ];
    for (case, running) in cases {
        let seen = Observation {
            running,
            ..refreshed()
        };
        let verdict = judge(&baseline(), Some(NEW), &seen);
        assert!(waits(&verdict), "{case}: {verdict:?}");
    }
    let mut short = refreshed();
    if let Some(service) = &mut short.service {
        service.replicas_desired = Some(2);
    }
    let verdict = judge(&baseline(), Some(NEW), &short);
    assert!(waits(&verdict), "one of two replicas: {verdict:?}");
}

#[test]
fn a_global_service_must_come_back_on_every_ready_node_it_ran_on() {
    let mut base = baseline();
    base.nodes = HashSet::from(["node-1".to_owned(), "node-2".to_owned()]);
    let mut seen = refreshed();
    if let Some(service) = &mut seen.service {
        service.mode = "global".to_owned();
        service.replicas_desired = None;
    }
    seen.ready_nodes = HashSet::from(["node-1".to_owned(), "node-2".to_owned()]);
    let verdict = judge(&base, Some(NEW), &seen);
    assert!(waits(&verdict), "node-2 has no current task: {verdict:?}");
    seen.ready_nodes.remove("node-2");
    assert_eq!(
        judge(&base, Some(NEW), &seen),
        Verdict::Pass,
        "a node no longer ready is not waited on"
    );
}

#[test]
fn no_fresh_inventory_waits() {
    let seen = Observation {
        fresh: false,
        ..refreshed()
    };
    let verdict = judge(&baseline(), Some(NEW), &seen);
    assert!(waits(&verdict), "{verdict:?}");
}
/// A tag-only spec records no digest: an empty service digest beside empty task digests is not
/// proof the tasks run what the spec asks for.
#[test]
fn an_unknown_digest_never_matches() {
    let mut service = service(10, None, OLD);
    service.image_digest = None;
    let mut old = task("t-old", "node-1", 3, OLD, "old-container");
    old.image_digest = None;
    let seen = look(service, vec![old], "old-container");
    let verdict = judge(&baseline(), None, &seen);
    assert!(waits(&verdict), "{verdict:?}");
}

#[test]
fn a_quarantined_service_fails() {
    let seen = Observation {
        quarantined: Some("indeterminate_outcome".to_owned()),
        ..refreshed()
    };
    assert!(matches!(
        judge(&baseline(), Some(NEW), &seen),
        Verdict::Fail(_)
    ));
}

#[test]
fn another_action_in_flight_waits() {
    let seen = Observation {
        busy: true,
        ..refreshed()
    };
    let verdict = judge(&baseline(), Some(NEW), &seen);
    assert!(waits(&verdict), "{verdict:?}");
}
