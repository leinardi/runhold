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

//! A digest refresh that includes Runhold's own Swarm services (maintenance.md §10.14): they
//! go last, an agent service gates the controller's, and an incomplete resolution is noted on
//! the report.

use std::sync::Arc;

use runhold_protocol::selfid::SelfIdentity;
use service_kit::tokio_util::sync::CancellationToken;

use super::*;
use crate::dispatcher::DispatchError;
use crate::hub::authority::{InventoryMark, InventoryReadiness};
use crate::maintenance::report::{RESULT_SKIPPED, RESULT_UPDATED, StoredSummary};
use crate::maintenance::testing::{seed_task, success};

const AGENT_CONTAINER: &str = "a000000000000000000000000000000000000000000000000000000000000001";
const CONTROLLER_CONTAINER: &str =
    "c000000000000000000000000000000000000000000000000000000000000002";

/// The tasks the authority's inventory lists: the agent's own.
fn listed() -> std::collections::BTreeMap<String, String> {
    std::collections::BTreeMap::from([("t-agent".to_owned(), "node-1".to_owned())])
}

/// A readiness signal that has always just published a complete inventory.
struct AlwaysFresh;

impl InventoryReadiness for AlwaysFresh {
    fn current_mark(&self) -> Option<InventoryMark> {
        Some(InventoryMark {
            session_id: "session-1".to_owned(),
            tasks: Arc::new(listed()),
            services: Arc::default(),
            seq: 2,
        })
    }

    fn mark_baseline(&self) -> u64 {
        1
    }

    fn settled_writes(&self) -> Option<u64> {
        Some(0)
    }
}

/// A scheduled run that applies.
fn applying() -> RunOptions {
    RunOptions {
        trigger: Trigger::Schedule,
        actor: "scheduler".to_owned(),
        dry_run: false,
        persist: true,
        override_protect: false,
        caller: Caller::from_identity(None, ""),
        cancel: CancellationToken::new(),
    }
}

/// An app service named to sort after Runhold's, Runhold's agent service with `agent-1` in its
/// one task, and the controller's service, the controller in its task.
async fn seed_runhold(db: &SqlitePool) {
    seed_service(db, "zeta-app", Some("agent-1"), None).await;
    seed_service(db, "runhold_agent", Some("agent-1"), None).await;
    seed_service(db, "runhold_controller", Some("agent-1"), None).await;
    sqlx::query("UPDATE services SET replicas_desired = 1, version = 10")
        .execute(db)
        .await
        .expect("set the replicas");
    sqlx::query("UPDATE agents SET self_identity = ? WHERE agent_id = 'agent-1'")
        .bind(format!("container:{AGENT_CONTAINER}"))
        .execute(db)
        .await
        .expect("set the agent's identity");
    seed_node(db, "node-1", Some(("agent-1", "online")), None).await;
    for (container, service) in [
        (AGENT_CONTAINER, "runhold_agent"),
        (CONTROLLER_CONTAINER, "runhold_controller"),
    ] {
        seed_container(
            db,
            container,
            Seeded {
                image: "nginx:latest",
                swarm_service: service,
                node: "node-1",
                ..Seeded::default()
            },
        )
        .await;
    }
    seed_task(db, "t-agent", "runhold_agent", "node-1", "running").await;
    sqlx::query(
        "UPDATE tasks SET image_digest = 'sha256:old', container_id = ?, version = 3, \
         agent_id = 'agent-1'",
    )
    .bind(AGENT_CONTAINER)
    .execute(db)
    .await
    .expect("place the agent in its task");
}

/// A runner over `db` that knows the controller runs in its container.
fn self_aware(db: &SqlitePool, checker: FakeChecker, dispatch: Arc<dyn Dispatch>) -> Runner {
    let mut parts = runner_parts(db, Arc::new(checker), dispatch, test_jobs(|_| {}));
    parts.self_identity = SelfIdentity::Container {
        id: CONTROLLER_CONTAINER.to_owned(),
    };
    parts.readiness = Some(Arc::new(AlwaysFresh));
    Runner::new(parts)
}

fn stale(ids: &[&'static str]) -> FakeChecker {
    FakeChecker::answering(
        ids.iter()
            .map(|id| (*id, check(STATE_UPDATE_AVAILABLE, "sha256:new"))),
    )
}

/// Runhold goes last, whatever its names sort as and however many targets run at once: the app
/// first, then the controller once the already-current agent has proved itself.
#[tokio::test]
async fn runhold_s_own_services_are_refreshed_last() {
    let db = memory().await;
    seed_runhold(&db).await;
    let dispatch = Arc::new(FakeDispatch::succeeding());
    let report = self_aware(
        &db,
        stale(&["zeta-app", "runhold_controller"]),
        Arc::clone(&dispatch) as Arc<dyn Dispatch>,
    )
    .run(JOB_NAME_DIGEST_REFRESH, applying())
    .await
    .expect("the run");
    let sent: Vec<(String, bool)> = dispatch
        .sent()
        .into_iter()
        .map(|sent| (sent.target_id, sent.tracked))
        .collect();
    // Only the application's rollout is tracked: Runhold's own services keep their gate, and a
    // lease never arms them, so a resumed run never waits on them either.
    assert_eq!(
        sent,
        [
            ("zeta-app".to_owned(), true),
            ("runhold_controller".to_owned(), false)
        ]
    );
    let lines: Vec<(&str, &str)> = report
        .targets
        .iter()
        .map(|line| (line.target_id.as_str(), line.result.as_str()))
        .collect();
    assert_eq!(
        lines.last(),
        Some(&("runhold_controller", RESULT_UPDATED)),
        "{lines:?}"
    );
    assert!(report.notes.is_empty(), "{:?}", report.notes);
}

/// An agent refresh that cannot be accounted for blocks the controller's: its line is skipped,
/// naming the agent refresh, and nothing is sent to it.
#[tokio::test]
async fn a_failed_agent_gate_skips_the_controller() {
    let db = memory().await;
    seed_runhold(&db).await;
    let dispatch = Arc::new(FakeDispatch::answering(|options| {
        if options.target_id == "runhold_agent" {
            Err(DispatchError::AgentTimeout)
        } else {
            Ok(success(None))
        }
    }));
    let report = self_aware(
        &db,
        stale(&["zeta-app", "runhold_agent", "runhold_controller"]),
        Arc::clone(&dispatch) as Arc<dyn Dispatch>,
    )
    .run(JOB_NAME_DIGEST_REFRESH, applying())
    .await
    .expect("the run");
    let sent: Vec<String> = dispatch
        .sent()
        .into_iter()
        .map(|sent| sent.target_id)
        .collect();
    assert_eq!(sent, ["zeta-app", "runhold_agent"]);
    let controller = report
        .targets
        .iter()
        .find(|line| line.target_id == "runhold_controller")
        .expect("the controller's line");
    assert_eq!(controller.result, RESULT_SKIPPED);
    assert!(
        controller.detail.contains("runhold_agent"),
        "{}",
        controller.detail
    );
    let agent = report
        .targets
        .iter()
        .find(|line| line.target_id == "runhold_agent")
        .expect("the agent's line");
    assert!(
        agent.detail.contains("controller was not refreshed"),
        "{}",
        agent.detail
    );
}

/// An agent service the job's selector leaves out is not refreshed, but its rollout still gates
/// the controller's: one under way keeps the controller from being sent until the wait runs out.
#[tokio::test]
async fn an_agent_service_the_selector_excludes_still_gates_the_controller() {
    let db = memory().await;
    seed_runhold(&db).await;
    sqlx::query(
        "UPDATE services SET labels = '{\"runhold.scope\":\"skip\"}', update_state = 'updating' \
         WHERE service_id = 'runhold_agent'",
    )
    .execute(&db)
    .await
    .expect("exclude the agent service");
    let dispatch = Arc::new(FakeDispatch::succeeding());
    let mut parts = runner_parts(
        &db,
        Arc::new(stale(&["zeta-app", "runhold_agent", "runhold_controller"])),
        Arc::clone(&dispatch) as Arc<dyn Dispatch>,
        test_jobs(|config| {
            config.digest_refresh.targets.swarm_services.exclude_labels =
                std::collections::BTreeMap::from([("runhold.scope".to_owned(), "skip".to_owned())]);
        }),
    );
    parts.self_identity = SelfIdentity::Container {
        id: CONTROLLER_CONTAINER.to_owned(),
    };
    parts.readiness = Some(Arc::new(AlwaysFresh));
    // The agent service never settles here, so the gate's wait is cut to nothing.
    let report = Runner::new(parts)
        .with_self_wait(std::time::Duration::ZERO)
        .run(JOB_NAME_DIGEST_REFRESH, applying())
        .await
        .expect("the run");
    let sent: Vec<String> = dispatch
        .sent()
        .into_iter()
        .map(|sent| sent.target_id)
        .collect();
    assert_eq!(sent, ["zeta-app"]);
    assert!(
        report
            .targets
            .iter()
            .all(|line| line.target_id != "runhold_agent"),
        "an excluded service has no line of its own"
    );
    let controller = report
        .targets
        .iter()
        .find(|line| line.target_id == "runhold_controller")
        .expect("the controller's line");
    assert_eq!(controller.result, RESULT_SKIPPED);
    assert!(
        controller.detail.contains("not proven within"),
        "{}",
        controller.detail
    );
    let skips: i64 = sqlx::query_scalar(
        "SELECT COUNT(*) FROM audit_events WHERE action = 'refresh.skipped' \
         AND target_id = 'runhold_controller' AND outcome LIKE '%self-gate-unproven%'",
    )
    .fetch_one(&db)
    .await
    .expect("count the skip rows");
    assert_eq!(skips, 1, "the blocked line records its skip");
}

/// An agent that never said what it runs as leaves the ordering incomplete, and the report, the
/// stored run and its API answer all say so.
#[tokio::test]
async fn an_incomplete_resolution_is_noted_on_the_run() {
    let db = memory().await;
    seed_runhold(&db).await;
    crate::maintenance::testing::seed_agent(&db, "agent-old", "online").await;
    sqlx::query("UPDATE agents SET self_identity = NULL WHERE agent_id = 'agent-old'")
        .execute(&db)
        .await
        .expect("forget the identity");
    let report = self_aware(
        &db,
        FakeChecker::default(),
        Arc::new(FakeDispatch::succeeding()),
    )
    .run(JOB_NAME_DIGEST_REFRESH, applying())
    .await
    .expect("the run");
    assert!(
        report.notes.iter().any(|note| note.contains("agent-old")),
        "{:?}",
        report.notes
    );
    let row = ops_history::get_ops_run_by_run_id(&db, &report.run_id)
        .await
        .expect("a query")
        .expect("the row");
    let stored: StoredSummary =
        serde_json::from_str(row.summary_json.as_deref().expect("a summary")).expect("its JSON");
    assert_eq!(stored.notes, report.notes);
}

/// Only the authority's listing counts: a task row it did not list, left behind on an old digest
/// and one replica too many, does not keep the controller from its refresh.
#[tokio::test]
async fn a_task_row_the_authority_did_not_list_does_not_decide_the_gate() {
    let db = memory().await;
    seed_runhold(&db).await;
    crate::maintenance::testing::seed_agent(&db, "agent-2", "online").await;
    sqlx::query("UPDATE agents SET self_identity = 'native' WHERE agent_id = 'agent-2'")
        .execute(&db)
        .await
        .expect("name the second agent");
    seed_task(&db, "t-ghost", "runhold_agent", "node-1", "running").await;
    sqlx::query(
        "UPDATE tasks SET image_digest = 'sha256:stale', agent_id = 'agent-2' \
         WHERE task_id = 't-ghost'",
    )
    .execute(&db)
    .await
    .expect("report the ghost from the second agent");
    let dispatch = Arc::new(FakeDispatch::succeeding());
    let report = self_aware(
        &db,
        stale(&["runhold_controller"]),
        Arc::clone(&dispatch) as Arc<dyn Dispatch>,
    )
    .with_self_wait(std::time::Duration::ZERO)
    .run(JOB_NAME_DIGEST_REFRESH, applying())
    .await
    .expect("the run");
    let controller = report
        .targets
        .iter()
        .find(|line| line.target_id == "runhold_controller")
        .expect("the controller's line");
    assert_eq!(controller.result, RESULT_UPDATED, "{}", controller.detail);
}

/// A quarantined agent service is in a state nobody confirmed: the controller is not refreshed.
#[tokio::test]
async fn a_quarantined_agent_service_blocks_the_controller() {
    let db = memory().await;
    seed_runhold(&db).await;
    sqlx::query(
        "INSERT INTO action_quarantines (target_type, target_id, operation_id, reason, \
         created_at) VALUES ('service', 'runhold_agent', 'op-1', 'indeterminate_outcome', \
         '2026-11-18T09:00:00Z')",
    )
    .execute(&db)
    .await
    .expect("quarantine the agent service");
    let dispatch = Arc::new(FakeDispatch::succeeding());
    let report = self_aware(
        &db,
        stale(&["runhold_controller"]),
        Arc::clone(&dispatch) as Arc<dyn Dispatch>,
    )
    .run(JOB_NAME_DIGEST_REFRESH, applying())
    .await
    .expect("the run");
    assert!(dispatch.sent().is_empty(), "nothing is sent");
    let controller = report
        .targets
        .iter()
        .find(|line| line.target_id == "runhold_controller")
        .expect("the controller's line");
    assert_eq!(controller.result, RESULT_SKIPPED);
    assert!(
        controller.detail.contains("quarantined"),
        "{}",
        controller.detail
    );
}

/// A readiness signal that holds still for the baseline's two readings, then changes hands on
/// every read.
struct Moving(std::sync::atomic::AtomicU64);

impl InventoryReadiness for Moving {
    fn current_mark(&self) -> Option<InventoryMark> {
        let n = self.0.fetch_add(1, std::sync::atomic::Ordering::SeqCst);
        Some(InventoryMark {
            session_id: format!("session-{}", n.saturating_sub(1)),
            tasks: Arc::new(listed()),
            services: Arc::default(),
            seq: 2,
        })
    }

    fn mark_baseline(&self) -> u64 {
        1
    }

    fn settled_writes(&self) -> Option<u64> {
        Some(0)
    }
}

/// Rows read while authority moved belong to no one inventory: the look proves nothing, and the
/// controller is not refreshed.
#[tokio::test]
async fn authority_that_moves_during_the_look_proves_nothing() {
    let db = memory().await;
    seed_runhold(&db).await;
    let dispatch = Arc::new(FakeDispatch::succeeding());
    let mut parts = runner_parts(
        &db,
        Arc::new(stale(&["runhold_controller"])),
        Arc::clone(&dispatch) as Arc<dyn Dispatch>,
        test_jobs(|_| {}),
    );
    parts.self_identity = SelfIdentity::Container {
        id: CONTROLLER_CONTAINER.to_owned(),
    };
    parts.readiness = Some(Arc::new(Moving(std::sync::atomic::AtomicU64::new(0))));
    let report = Runner::new(parts)
        .with_self_wait(std::time::Duration::ZERO)
        .run(JOB_NAME_DIGEST_REFRESH, applying())
        .await
        .expect("the run");
    assert!(dispatch.sent().is_empty(), "nothing is sent");
    let controller = report
        .targets
        .iter()
        .find(|line| line.target_id == "runhold_controller")
        .expect("the controller's line");
    assert_eq!(controller.result, RESULT_SKIPPED, "{}", controller.detail);
}

/// A readiness signal that holds still for the baseline's two readings, then, under the same
/// authority, stores a newer inventory on every read.
struct Advancing(std::sync::atomic::AtomicU64);

impl InventoryReadiness for Advancing {
    fn current_mark(&self) -> Option<InventoryMark> {
        let n = self.0.fetch_add(1, std::sync::atomic::Ordering::SeqCst);
        Some(InventoryMark {
            session_id: "session-1".to_owned(),
            tasks: Arc::new(listed()),
            services: Arc::default(),
            seq: n.max(1) + 1,
        })
    }

    fn mark_baseline(&self) -> u64 {
        1
    }

    fn settled_writes(&self) -> Option<u64> {
        Some(0)
    }
}

/// A newer inventory stored while the rows are read was not the listing the task filter used:
/// the look proves nothing even though authority never moved, and the controller is not
/// refreshed.
#[tokio::test]
async fn an_inventory_stored_during_the_look_proves_nothing() {
    let db = memory().await;
    seed_runhold(&db).await;
    let dispatch = Arc::new(FakeDispatch::succeeding());
    let mut parts = runner_parts(
        &db,
        Arc::new(stale(&["runhold_controller"])),
        Arc::clone(&dispatch) as Arc<dyn Dispatch>,
        test_jobs(|_| {}),
    );
    parts.self_identity = SelfIdentity::Container {
        id: CONTROLLER_CONTAINER.to_owned(),
    };
    parts.readiness = Some(Arc::new(Advancing(std::sync::atomic::AtomicU64::new(0))));
    let report = Runner::new(parts)
        .with_self_wait(std::time::Duration::ZERO)
        .run(JOB_NAME_DIGEST_REFRESH, applying())
        .await
        .expect("the run");
    assert!(dispatch.sent().is_empty(), "nothing is sent");
    let controller = report
        .targets
        .iter()
        .find(|line| line.target_id == "runhold_controller")
        .expect("the controller's line");
    assert_eq!(controller.result, RESULT_SKIPPED, "{}", controller.detail);
}

/// A readiness signal whose mark is fresh and settled for the baseline's two readings, and then
/// always has a snapshot being stored.
struct Writing(std::sync::atomic::AtomicU64);

impl InventoryReadiness for Writing {
    fn current_mark(&self) -> Option<InventoryMark> {
        AlwaysFresh.current_mark()
    }

    fn mark_baseline(&self) -> u64 {
        1
    }

    fn settled_writes(&self) -> Option<u64> {
        let n = self.0.fetch_add(1, std::sync::atomic::Ordering::SeqCst);
        (n < 2).then_some(0)
    }
}

/// A readiness signal that never settles: a snapshot is always being stored.
struct NeverSettled;

impl InventoryReadiness for NeverSettled {
    fn current_mark(&self) -> Option<InventoryMark> {
        AlwaysFresh.current_mark()
    }

    fn mark_baseline(&self) -> u64 {
        1
    }

    fn settled_writes(&self) -> Option<u64> {
        None
    }
}

/// An agent service whose baseline cannot be read under one steady inventory is not refreshed:
/// a baseline from rows in mid-write could freeze a node set no rollout satisfies. Nothing is
/// sent, and the controller is skipped.
#[tokio::test]
async fn an_unsettled_baseline_refuses_the_refresh() {
    let db = memory().await;
    seed_runhold(&db).await;
    let dispatch = Arc::new(FakeDispatch::succeeding());
    let mut parts = runner_parts(
        &db,
        Arc::new(stale(&["runhold_agent", "runhold_controller"])),
        Arc::clone(&dispatch) as Arc<dyn Dispatch>,
        test_jobs(|_| {}),
    );
    parts.self_identity = SelfIdentity::Container {
        id: CONTROLLER_CONTAINER.to_owned(),
    };
    parts.readiness = Some(Arc::new(NeverSettled));
    let report = Runner::new(parts)
        .with_self_wait(std::time::Duration::ZERO)
        .run(JOB_NAME_DIGEST_REFRESH, applying())
        .await
        .expect("the run");
    assert!(dispatch.sent().is_empty(), "nothing is sent");
    for id in ["runhold_agent", "runhold_controller"] {
        let line = report
            .targets
            .iter()
            .find(|line| line.target_id == id)
            .expect("the line");
        assert_eq!(line.result, RESULT_SKIPPED, "{id}: {}", line.detail);
        assert!(line.detail.contains("baseline"), "{id}: {}", line.detail);
    }
}

/// Rows read while a snapshot is being stored can mix two inventories: the look proves nothing
/// even under an unchanged mark, and the controller is not refreshed.
#[tokio::test]
async fn a_look_during_an_inventory_write_proves_nothing() {
    let db = memory().await;
    seed_runhold(&db).await;
    let dispatch = Arc::new(FakeDispatch::succeeding());
    let mut parts = runner_parts(
        &db,
        Arc::new(stale(&["runhold_controller"])),
        Arc::clone(&dispatch) as Arc<dyn Dispatch>,
        test_jobs(|_| {}),
    );
    parts.self_identity = SelfIdentity::Container {
        id: CONTROLLER_CONTAINER.to_owned(),
    };
    parts.readiness = Some(Arc::new(Writing(std::sync::atomic::AtomicU64::new(0))));
    let report = Runner::new(parts)
        .with_self_wait(std::time::Duration::ZERO)
        .run(JOB_NAME_DIGEST_REFRESH, applying())
        .await
        .expect("the run");
    assert!(dispatch.sent().is_empty(), "nothing is sent");
    let controller = report
        .targets
        .iter()
        .find(|line| line.target_id == "runhold_controller")
        .expect("the controller's line");
    assert_eq!(controller.result, RESULT_SKIPPED, "{}", controller.detail);
}

/// A global agent service's baseline counts only the nodes of tasks the authority listed: a stray
/// running row on another ready node, which no listing names, must not add a node the rollout
/// will never cover and skip the controller for good.
#[tokio::test]
async fn an_unlisted_task_row_adds_no_node_to_a_global_baseline() {
    let db = memory().await;
    seed_runhold(&db).await;
    sqlx::query("UPDATE services SET mode = 'global' WHERE service_id = 'runhold_agent'")
        .execute(&db)
        .await
        .expect("make the agent service global");
    crate::maintenance::testing::seed_node(&db, "node-2", None, None).await;
    seed_task(&db, "t-stray", "runhold_agent", "node-2", "running").await;
    sqlx::query("UPDATE tasks SET image_digest = 'sha256:old' WHERE task_id = 't-stray'")
        .execute(&db)
        .await
        .expect("run the stray task on the same digest");
    let dispatch = Arc::new(FakeDispatch::succeeding());
    let report = self_aware(
        &db,
        stale(&["runhold_controller"]),
        Arc::clone(&dispatch) as Arc<dyn Dispatch>,
    )
    .with_self_wait(std::time::Duration::ZERO)
    .run(JOB_NAME_DIGEST_REFRESH, applying())
    .await
    .expect("the run");
    let controller = report
        .targets
        .iter()
        .find(|line| line.target_id == "runhold_controller")
        .expect("the controller's line");
    assert_eq!(controller.result, RESULT_UPDATED, "{}", controller.detail);
}

/// A readiness signal whose first reading is an older inventory that listed another task, and
/// every later reading the current one.
struct ReplacedOnce(std::sync::atomic::AtomicU64);

impl InventoryReadiness for ReplacedOnce {
    fn current_mark(&self) -> Option<InventoryMark> {
        let n = self.0.fetch_add(1, std::sync::atomic::Ordering::SeqCst);
        Some(if n == 0 {
            InventoryMark {
                session_id: "session-1".to_owned(),
                tasks: Arc::new(std::collections::BTreeMap::from([(
                    "t-gone".to_owned(),
                    "node-1".to_owned(),
                )])),
                services: Arc::default(),
                seq: 2,
            }
        } else {
            InventoryMark {
                session_id: "session-1".to_owned(),
                tasks: Arc::new(listed()),
                services: Arc::default(),
                seq: 3,
            }
        })
    }

    fn mark_baseline(&self) -> u64 {
        1
    }

    fn settled_writes(&self) -> Option<u64> {
        Some(0)
    }
}

/// A newer inventory stored while the baseline reads its rows is not the listing they were read
/// under: the baseline reads again rather than filter by the older one, which would leave a
/// global agent service no node and its gate unpassable.
#[tokio::test]
async fn a_baseline_read_across_two_inventories_is_read_again() {
    let db = memory().await;
    seed_runhold(&db).await;
    sqlx::query("UPDATE services SET mode = 'global' WHERE service_id = 'runhold_agent'")
        .execute(&db)
        .await
        .expect("make the agent service global");
    let dispatch = Arc::new(FakeDispatch::succeeding());
    let mut parts = runner_parts(
        &db,
        Arc::new(stale(&["runhold_controller"])),
        Arc::clone(&dispatch) as Arc<dyn Dispatch>,
        test_jobs(|_| {}),
    );
    parts.self_identity = SelfIdentity::Container {
        id: CONTROLLER_CONTAINER.to_owned(),
    };
    parts.readiness = Some(Arc::new(ReplacedOnce(std::sync::atomic::AtomicU64::new(0))));
    let report = Runner::new(parts)
        .with_self_wait(std::time::Duration::ZERO)
        .run(JOB_NAME_DIGEST_REFRESH, applying())
        .await
        .expect("the run");
    let controller = report
        .targets
        .iter()
        .find(|line| line.target_id == "runhold_controller")
        .expect("the controller's line");
    assert_eq!(controller.result, RESULT_UPDATED, "{}", controller.detail);
}

/// Where a listed task runs is what the authority's listing says, not what its row says: another
/// reporter that wrote the row with another ready node must not move that node into a global
/// agent service's baseline, nor out of its coverage.
#[tokio::test]
async fn a_listed_task_runs_where_the_listing_says() {
    let db = memory().await;
    seed_runhold(&db).await;
    sqlx::query("UPDATE services SET mode = 'global' WHERE service_id = 'runhold_agent'")
        .execute(&db)
        .await
        .expect("make the agent service global");
    crate::maintenance::testing::seed_node(&db, "node-2", None, None).await;
    // Not ready: with the row's node read in both places, the expected set would be empty.
    sqlx::query("UPDATE nodes SET status = 'down' WHERE node_id = 'node-2'")
        .execute(&db)
        .await
        .expect("take the row's node down");
    sqlx::query("UPDATE tasks SET node_id = 'node-2' WHERE task_id = 't-agent'")
        .execute(&db)
        .await
        .expect("let another reporter move the row");
    let report = self_aware(
        &db,
        stale(&["runhold_controller"]),
        Arc::new(FakeDispatch::succeeding()),
    )
    .with_self_wait(std::time::Duration::ZERO)
    .run(JOB_NAME_DIGEST_REFRESH, applying())
    .await
    .expect("the run");
    let controller = report
        .targets
        .iter()
        .find(|line| line.target_id == "runhold_controller")
        .expect("the controller's line");
    assert_eq!(controller.result, RESULT_UPDATED, "{}", controller.detail);
}

/// A dry run keeps the order but does not wait: not even for a baseline, which an applying run
/// would refuse without.
#[tokio::test]
async fn a_dry_run_does_not_wait_for_a_baseline() {
    let db = memory().await;
    seed_runhold(&db).await;
    let dispatch = Arc::new(FakeDispatch::succeeding());
    let mut parts = runner_parts(
        &db,
        Arc::new(stale(&["runhold_agent", "runhold_controller"])),
        Arc::clone(&dispatch) as Arc<dyn Dispatch>,
        test_jobs(|_| {}),
    );
    parts.self_identity = SelfIdentity::Container {
        id: CONTROLLER_CONTAINER.to_owned(),
    };
    parts.readiness = Some(Arc::new(NeverSettled));
    let mut options = applying();
    options.dry_run = true;
    let report = Runner::new(parts)
        .run(JOB_NAME_DIGEST_REFRESH, options)
        .await
        .expect("the run");
    assert!(dispatch.sent().is_empty(), "a dry run sends nothing");
    let lines: Vec<&str> = report
        .targets
        .iter()
        .map(|line| line.target_id.as_str())
        .collect();
    assert!(
        lines.ends_with(&["runhold_agent", "runhold_controller"]),
        "{lines:?}"
    );
    for line in report
        .targets
        .iter()
        .filter(|line| line.target_id.starts_with("runhold_"))
    {
        assert!(!line.detail.contains("baseline"), "{}", line.detail);
        assert_ne!(line.result, RESULT_SKIPPED, "{}", line.detail);
    }
}

/// A task the authority listed counts whoever wrote its row last: another manager's older listing
/// can win the row, and the task is still the one the authority named.
#[tokio::test]
async fn a_listed_task_counts_whoever_wrote_its_row_last() {
    let db = memory().await;
    seed_runhold(&db).await;
    crate::maintenance::testing::seed_agent(&db, "agent-2", "online").await;
    sqlx::query("UPDATE agents SET self_identity = 'native' WHERE agent_id = 'agent-2'")
        .execute(&db)
        .await
        .expect("name the second agent");
    sqlx::query("UPDATE tasks SET agent_id = 'agent-2' WHERE task_id = 't-agent'")
        .execute(&db)
        .await
        .expect("let the second agent write the row last");
    let report = self_aware(
        &db,
        stale(&["runhold_controller"]),
        Arc::new(FakeDispatch::succeeding()),
    )
    .with_self_wait(std::time::Duration::ZERO)
    .run(JOB_NAME_DIGEST_REFRESH, applying())
    .await
    .expect("the run");
    let controller = report
        .targets
        .iter()
        .find(|line| line.target_id == "runhold_controller")
        .expect("the controller's line");
    assert_eq!(controller.result, RESULT_UPDATED, "{}", controller.detail);
}

/// A readiness signal that says when it is first read. Settled, it holds one steady mark that is
/// never fresh, so the baseline is read and the gate waits for proof; unsettled, a write is always
/// under way, so the baseline itself waits.
struct Looked {
    read: tokio::sync::Notify,
    settled: bool,
}

impl InventoryReadiness for Looked {
    fn current_mark(&self) -> Option<InventoryMark> {
        self.read.notify_one();
        Some(InventoryMark {
            session_id: "session-1".to_owned(),
            tasks: Arc::new(listed()),
            services: Arc::default(),
            seq: 0,
        })
    }

    fn mark_baseline(&self) -> u64 {
        0
    }

    fn settled_writes(&self) -> Option<u64> {
        self.settled.then_some(0)
    }
}

/// The shutdown finds a run waiting in an agent gate that has no proof yet: the drain ends the
/// wait, the controller is not started, and the run stores an `interrupted` report within the
/// reserve rather than waiting out the gate.
#[tokio::test]
async fn the_drain_ends_a_gate_still_waiting() {
    // The second read is the gate's own: the first is the baseline's, before the refresh.
    drain_ends_the_wait(true, 2).await;
}

/// The same for a run still waiting for a settled inventory to read its baseline from.
#[tokio::test]
async fn the_drain_ends_a_baseline_still_waiting() {
    drain_ends_the_wait(false, 1).await;
}

/// Drains a run that waits in its agent gate (`settled`) or for its baseline, and checks that the
/// wait ends within the budget and the controller reads not started.
async fn drain_ends_the_wait(settled: bool, reads: usize) {
    let db = memory().await;
    seed_runhold(&db).await;
    let looked = Arc::new(Looked {
        read: tokio::sync::Notify::new(),
        settled,
    });
    let mut parts = runner_parts(
        &db,
        Arc::new(stale(&["runhold_controller"])),
        Arc::new(FakeDispatch::succeeding()),
        test_jobs(|_| {}),
    );
    parts.self_identity = SelfIdentity::Container {
        id: CONTROLLER_CONTAINER.to_owned(),
    };
    parts.readiness = Some(Arc::clone(&looked) as Arc<dyn InventoryReadiness>);
    let runner = Runner::new(parts);
    let started = runner
        .run_async(JOB_NAME_DIGEST_REFRESH, applying())
        .await
        .expect("the run starts");
    for _ in 0..reads {
        looked.read.notified().await;
    }
    let cutoff = super::drain::Cutoff {
        parked: None,
        runs: std::sync::Mutex::default(),
    };
    let budget = super::drain::QUICK;
    let began = tokio::time::Instant::now();
    crate::maintenance::runner::drain_maintenance(
        &super::drain::idle_scheduler(&runner),
        &runner,
        &cutoff,
        began + std::time::Duration::from_secs(10),
        budget,
    )
    .await;
    assert!(began.elapsed() < budget.in_flight + budget.report);
    let row = ops_history::get_ops_run_by_run_id(&db, &started.run_id)
        .await
        .expect("a query")
        .expect("the row");
    assert_eq!(row.status, "interrupted");
    let lines: serde_json::Value =
        serde_json::from_str(row.detail_json.as_deref().expect("the lines")).expect("their JSON");
    let controller = lines
        .as_array()
        .expect("an array")
        .iter()
        .find(|line| line["targetId"] == "runhold_controller")
        .expect("the controller's line");
    assert_eq!(controller["result"], "not_started", "{controller}");
    // A wait the stop cut off is no verdict: the gate is left for a resumed run to finish.
    let workset = crate::db::repo::ops_workset::list_workset(&db, &started.run_id)
        .await
        .expect("the workset");
    let agent = workset
        .iter()
        .find(|target| target.target_name == "runhold_agent")
        .expect("the agent service");
    assert_ne!(
        agent.gate_state,
        crate::db::repo::ops_workset::GATE_FAILED,
        "{agent:?}"
    );
}

/// The workset puts Runhold last in the same order the run refreshes it, and keeps an agent
/// service's gate: its baseline before the refresh, and the verdict after it.
#[tokio::test]
async fn the_workset_keeps_runhold_last_and_its_gate() {
    use crate::db::repo::ops_workset;
    let db = memory().await;
    seed_runhold(&db).await;
    let dispatch = Arc::new(FakeDispatch::succeeding());
    let report = self_aware(
        &db,
        stale(&["zeta-app", "runhold_controller"]),
        Arc::clone(&dispatch) as Arc<dyn Dispatch>,
    )
    .run(JOB_NAME_DIGEST_REFRESH, applying())
    .await
    .expect("the run");
    let workset = ops_workset::list_workset(&db, &report.run_id)
        .await
        .expect("the workset");
    let order: Vec<&str> = workset
        .iter()
        .map(|target| target.target_name.as_str())
        .collect();
    assert_eq!(order.last(), Some(&"runhold_controller"), "{order:?}");
    assert_eq!(order.first(), Some(&"zeta-app"), "{order:?}");
    let agent = workset
        .iter()
        .find(|target| target.target_name == "runhold_agent")
        .expect("the agent service");
    assert!(agent.gate_baseline.is_some(), "{agent:?}");
    assert_eq!(agent.gate_state, ops_workset::GATE_PASSED);
}

/// A resumed run whose root's agent refresh failed before the restart does not refresh the
/// controller: the gate it left is failed, so the controller's line names it, and nothing is sent.
#[tokio::test]
async fn a_resumed_run_keeps_the_controller_behind_a_failed_agent_refresh() {
    use crate::db::repo::{ops_recovery, ops_workset};
    let db = memory().await;
    seed_runhold(&db).await;
    ops_history::insert_ops_run(
        &db,
        &ops_history::NewOpsRun {
            run_id: "root",
            job_name: JOB_NAME_DIGEST_REFRESH,
            job_type: "digest_refresh",
            trigger: "schedule",
            actor: "scheduler",
            status: "interrupted",
            dry_run: false,
            started_at: "2026-11-18T09:30:00Z".parse().expect("a stamp"),
        },
    )
    .await
    .expect("the root");
    let targets: Vec<ops_workset::NewTarget<'_>> =
        ["zeta-app", "runhold_agent", "runhold_controller"]
            .into_iter()
            .zip(0_i64..)
            .map(|(service, ordinal)| ops_workset::NewTarget {
                ordinal,
                target_type: "service",
                target_id: service,
                target_name: service,
                planned_ref: "docker.io/library/nginx:latest",
                planned_old_digest: "sha256:old",
            })
            .collect();
    ops_workset::insert_workset(&db, "root", &targets)
        .await
        .expect("the workset");
    sqlx::query(
        "UPDATE ops_run_targets SET state = 'done', result = 'success' WHERE target_id = 'zeta-app'",
    )
    .execute(&db)
    .await
    .expect("the app");
    sqlx::query(
        "UPDATE ops_run_targets SET state = 'done', result = 'failure', gate_baseline = '{}', \
         planned_new_digest = 'sha256:new' WHERE target_id = 'runhold_agent'",
    )
    .execute(&db)
    .await
    .expect("the agent");
    assert!(
        ops_recovery::mark_eligible(&db, "root")
            .await
            .expect("eligible")
    );
    let dispatch = Arc::new(FakeDispatch::succeeding());
    self_aware(
        &db,
        stale(&["runhold_controller"]),
        Arc::clone(&dispatch) as Arc<dyn Dispatch>,
    )
    .resume_interrupted(&CancellationToken::new())
    .await;
    assert!(dispatch.sent().is_empty(), "{:?}", dispatch.sent());
    let detail: Option<String> =
        sqlx::query_scalar("SELECT detail_json FROM ops_history WHERE resumed_from = 'root'")
            .fetch_one(&db)
            .await
            .expect("the resumed run");
    let detail = detail.expect("its lines");
    assert!(detail.contains("runhold_controller"), "{detail}");
    assert!(detail.contains("did not succeed"), "{detail}");
}

/// A resumed run whose root recorded a gate for an agent service it can no longer resolve (its
/// agents gone since) does not refresh the controller: that gate cannot be finished.
#[tokio::test]
async fn a_resumed_run_keeps_the_controller_behind_an_unresolved_agent_gate() {
    use crate::db::repo::{ops_recovery, ops_workset};
    let db = memory().await;
    seed_runhold(&db).await;
    ops_history::insert_ops_run(
        &db,
        &ops_history::NewOpsRun {
            run_id: "root",
            job_name: JOB_NAME_DIGEST_REFRESH,
            job_type: "digest_refresh",
            trigger: "schedule",
            actor: "scheduler",
            status: "interrupted",
            dry_run: false,
            started_at: "2026-11-18T09:30:00Z".parse().expect("a stamp"),
        },
    )
    .await
    .expect("the root");
    let targets: Vec<ops_workset::NewTarget<'_>> = ["runhold_agent_gone", "runhold_controller"]
        .into_iter()
        .zip(0_i64..)
        .map(|(service, ordinal)| ops_workset::NewTarget {
            ordinal,
            target_type: "service",
            target_id: service,
            target_name: service,
            planned_ref: "docker.io/library/nginx:latest",
            planned_old_digest: "sha256:old",
        })
        .collect();
    ops_workset::insert_workset(&db, "root", &targets)
        .await
        .expect("the workset");
    sqlx::query(
        "UPDATE ops_run_targets SET state = 'done', result = 'success', gate_baseline = '{}', \
         gate_state = 'waiting', planned_new_digest = 'sha256:new' \
         WHERE target_id = 'runhold_agent_gone'",
    )
    .execute(&db)
    .await
    .expect("the agent");
    assert!(
        ops_recovery::mark_eligible(&db, "root")
            .await
            .expect("eligible")
    );
    let dispatch = Arc::new(FakeDispatch::succeeding());
    self_aware(
        &db,
        stale(&["runhold_controller"]),
        Arc::clone(&dispatch) as Arc<dyn Dispatch>,
    )
    .resume_interrupted(&CancellationToken::new())
    .await;
    assert!(dispatch.sent().is_empty(), "{:?}", dispatch.sent());
    let detail: Option<String> =
        sqlx::query_scalar("SELECT detail_json FROM ops_history WHERE resumed_from = 'root'")
            .fetch_one(&db)
            .await
            .expect("the resumed run");
    let detail = detail.expect("its lines");
    assert!(detail.contains("runhold_agent_gone"), "{detail}");
}

/// A gate wait the shutdown cut off records no verdict, so a resumed run finishes the gate from its
/// baseline; any other failure is recorded failed.
#[test]
fn a_cut_gate_records_no_verdict() {
    use super::super::workset::gate_state_for;
    use crate::db::repo::ops_workset::{GATE_FAILED, GATE_PASSED};
    assert_eq!(gate_state_for(&Ok(())), Some(GATE_PASSED));
    assert_eq!(
        gate_state_for(&Err(super::super::self_refresh::GATE_CUT.to_owned())),
        None
    );
    assert_eq!(
        gate_state_for(&Err("the rollout rolled back".to_owned())),
        Some(GATE_FAILED)
    );
}
