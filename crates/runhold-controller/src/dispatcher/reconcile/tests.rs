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

//! Startup reconciliation (maintenance.md §10.14): the startup sweep holds the Swarm digest
//! refreshes that kept their digest, and their owner confirms, rules out or, at its deadline,
//! quarantines each one.

use std::sync::{Arc, Mutex};
use std::time::Duration;

use sqlx::SqlitePool;
use tokio::sync::{Notify, watch};

use super::*;
use crate::api::testing::{dispatcher, idle_hub};
use crate::db::testing::memory;
use crate::maintenance::testing::seed_service;

const NEW: &str = "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa";

/// The reference the refresh was sent for, normalized as the dispatch normalizes it.
fn expected_ref() -> String {
    base_ref_of("nginx:latest")
}

fn params() -> IntentParams {
    IntentParams {
        digest: NEW.to_owned(),
        expected_ref: expected_ref(),
    }
}

/// An intent of `action` on `target_type`/`target_id`, with `params`.
fn intent(
    operation_id: &str,
    action: &ActionType,
    target_type: TargetType,
    target_id: &str,
    params: Option<IntentParams>,
) -> ActionIntent {
    ActionIntent {
        operation_id: operation_id.to_owned(),
        trigger: "schedule".to_owned(),
        actor: "scheduler".to_owned(),
        target_type: target_type.as_str().to_owned(),
        target_id: target_id.to_owned(),
        target_name: Some(target_id.to_owned()),
        node_id: None,
        action: action.as_str().to_owned(),
        prev_state: Some(
            r#"{"name":"web","imageRef":"nginx:latest","imageDigest":"sha256:old"}"#.to_owned(),
        ),
        run_id: None,
        started_at: jiff::Timestamp::from_second(1_800_000_000).expect("a time"),
        params,
    }
}

/// A Swarm digest refresh of `web` that kept its digest.
fn held_refresh() -> ActionIntent {
    intent(
        "op-web",
        &ActionType::ServiceDigestRefresh,
        TargetType::Service,
        "web",
        Some(params()),
    )
}

/// Leases the target and, for a refresh with params, records its request as sent, as the
/// dispatcher does once the frame has left.
async fn acquire(db: &SqlitePool, intent: &ActionIntent) {
    action_lifecycle::acquire_action_intent(db, intent)
        .await
        .expect("lease the target");
    if let Some(params) = &intent.params {
        action_lifecycle::record_intent_sent(db, &intent.operation_id, params)
            .await
            .expect("record the send");
    }
}

async fn count(db: &SqlitePool, query: &'static str) -> i64 {
    sqlx::query_scalar(query)
        .fetch_one(db)
        .await
        .expect("count rows")
}

async fn set_digest(db: &SqlitePool, digest: &str) {
    sqlx::query("UPDATE services SET image_digest = ? WHERE service_id = 'web'")
        .bind(digest)
        .execute(db)
        .await
        .expect("set the digest");
}

/// A readiness signal whose authority is `session` and whose current mark is the last one
/// published through it, saying each time the owner re-checks it.
struct Authority {
    session: Mutex<String>,
    seq: std::sync::atomic::AtomicU64,
    /// An inventory is being stored: no look counts.
    writing: std::sync::atomic::AtomicBool,
    checked: Notify,
    /// How many more authority checks pass, `None` for every one: the authority moving away
    /// mid-look.
    checks_left: Mutex<Option<usize>>,
}

impl Authority {
    fn new(session: &str) -> Arc<Self> {
        Arc::new(Self {
            session: Mutex::new(session.to_owned()),
            seq: std::sync::atomic::AtomicU64::new(1),
            writing: std::sync::atomic::AtomicBool::new(false),
            checked: Notify::new(),
            checks_left: Mutex::new(None),
        })
    }

    /// Makes `seq` the current mark, listing the services `db` holds now, then announces it to
    /// the owner.
    async fn publish(
        &self,
        marks: &watch::Sender<Option<InventoryMark>>,
        session: &str,
        seq: u64,
        db: &sqlx::SqlitePool,
    ) {
        self.publish_listing(marks, session, seq, listed(db).await);
    }

    /// Makes `seq` the current mark, listing `services`, then announces it to the owner.
    fn publish_listing(
        &self,
        marks: &watch::Sender<Option<InventoryMark>>,
        session: &str,
        seq: u64,
        services: std::collections::BTreeMap<String, ListedService>,
    ) {
        self.seq.store(seq, std::sync::atomic::Ordering::SeqCst);
        marks.send_replace(Some(InventoryMark {
            services: Arc::new(services),
            ..mark(session, seq)
        }));
    }
}

impl InventoryReadiness for Authority {
    fn current_mark(&self) -> Option<InventoryMark> {
        self.checked.notify_one();
        Some(mark(
            &self.session.lock().expect("lock"),
            self.seq.load(std::sync::atomic::Ordering::SeqCst),
        ))
    }

    fn holds_authority(&self, session_id: &str) -> bool {
        self.checked.notify_one();
        if let Some(left) = self.checks_left.lock().expect("lock").as_mut() {
            if *left == 0 {
                return false;
            }
            *left -= 1;
        }
        *self.session.lock().expect("lock") == session_id
    }

    fn mark_baseline(&self) -> u64 {
        0
    }

    fn settled_writes(&self) -> Option<u64> {
        (!self.writing.load(std::sync::atomic::Ordering::SeqCst)).then_some(0)
    }
}

fn mark(session: &str, seq: u64) -> InventoryMark {
    InventoryMark {
        session_id: session.to_owned(),
        tasks: Arc::default(),
        services: Arc::default(),
        seq,
    }
}

/// The services stored in `db`, as a complete inventory would list them.
async fn listed(db: &sqlx::SqlitePool) -> std::collections::BTreeMap<String, ListedService> {
    crate::db::repo::services::list_services(db)
        .await
        .expect("the services")
        .into_iter()
        .map(|service| {
            let listed = ListedService {
                spec_ref: service.spec_ref().to_owned(),
                digest: service.image_digest.clone().unwrap_or_default(),
            };
            (service.service_id, listed)
        })
        .collect()
}

/// Runs the owner over `held` on its own task.
fn spawn_owner(
    dispatcher: &Dispatcher,
    held: Vec<ActionIntent>,
    authority: &Arc<Authority>,
    marks: watch::Receiver<Option<InventoryMark>>,
    deadline: Instant,
    stop: &CancellationToken,
) -> tokio::task::JoinHandle<()> {
    let dispatcher = dispatcher.clone();
    let authority = Arc::clone(authority);
    let stop = stop.clone();
    tokio::spawn(async move {
        dispatcher
            .reconcile(held, authority.as_ref(), marks, deadline, &stop)
            .await;
    })
}

fn service(reference: &str, digest: &str) -> ListedService {
    ListedService {
        spec_ref: reference.to_owned(),
        digest: digest.to_owned(),
    }
}

#[test]
fn the_requested_digest_under_the_refreshed_reference_confirms() {
    let found = judge(
        &params(),
        Some(&service(&format!("nginx:latest@{NEW}"), NEW)),
    );
    assert_eq!(found, Finding::Confirmed);
}

#[test]
fn an_older_digest_is_not_an_answer_yet() {
    let found = judge(&params(), Some(&service("nginx:latest", "sha256:old")));
    assert_eq!(found, Finding::Pending);
}

#[test]
fn the_same_digest_under_another_reference_is_ruled_out() {
    let found = judge(
        &params(),
        Some(&service(&format!("nginx:canary@{NEW}"), NEW)),
    );
    assert!(matches!(found, Finding::RuledOut(_)), "{found:?}");
}

#[test]
fn a_service_gone_is_ruled_out() {
    assert!(matches!(judge(&params(), None), Finding::RuledOut(_)));
}

#[tokio::test]
async fn the_startup_sweep_holds_only_swarm_refreshes_that_kept_their_digest() {
    let db = memory().await;
    let held = held_refresh();
    acquire(&db, &held).await;
    acquire(
        &db,
        &intent(
            "op-old",
            &ActionType::ServiceDigestRefresh,
            TargetType::Service,
            "api",
            None,
        ),
    )
    .await;
    acquire(
        &db,
        &intent(
            "op-restart",
            &ActionType::ContainerRestart,
            TargetType::Container,
            "c-1",
            None,
        ),
    )
    .await;
    let dispatcher = dispatcher(&db, idle_hub(&db));
    let now = jiff::Timestamp::from_second(1_800_000_100).expect("a time");
    let returned = dispatcher.sweep_startup(now).await.expect("the listing");
    assert_eq!(returned, [held]);
    assert_eq!(count(&db, "SELECT COUNT(*) FROM action_intents").await, 1);
    assert_eq!(
        count(&db, "SELECT COUNT(*) FROM action_quarantines").await,
        2
    );
}

/// Another manager can report a spec Docker has not updated yet: the owner keeps looking, and a
/// later inventory that shows the digest confirms the refresh, with no quarantine and the
/// history row the live refresh would have written.
#[tokio::test]
async fn a_stale_spec_keeps_the_owner_looking_and_a_later_match_confirms() {
    let db = memory().await;
    seed_service(&db, "web", Some("agent-1"), None).await;
    acquire(&db, &held_refresh()).await;
    let dispatcher = dispatcher(&db, idle_hub(&db));
    let authority = Authority::new("s-1");
    let (marks, receiver) = watch::channel(None);
    let stop = CancellationToken::new();
    let owner = spawn_owner(
        &dispatcher,
        vec![held_refresh()],
        &authority,
        receiver,
        Instant::now() + Duration::from_secs(60),
        &stop,
    );
    authority.publish(&marks, "s-1", 1, &db).await;
    authority.checked.notified().await;
    assert_eq!(count(&db, "SELECT COUNT(*) FROM action_intents").await, 1);
    set_digest(&db, NEW).await;
    authority.publish(&marks, "s-1", 2, &db).await;
    owner.await.expect("the owner ran");
    assert_eq!(count(&db, "SELECT COUNT(*) FROM action_intents").await, 0);
    assert_eq!(
        count(&db, "SELECT COUNT(*) FROM action_quarantines").await,
        0
    );
    let (result, details): (String, Option<String>) = sqlx::query_as(
        "SELECT result, error_details FROM audit_events WHERE operation_id = 'op-web'",
    )
    .fetch_one(&db)
    .await
    .expect("the audit row");
    assert_eq!(result, "success");
    assert_eq!(details.as_deref(), Some(CONFIRMED_DETAIL));
    let (outcome, new_digest): (String, Option<String>) =
        sqlx::query_as("SELECT outcome, new_digest FROM image_update_history")
            .fetch_one(&db)
            .await
            .expect("the history row");
    assert_eq!(
        (outcome.as_str(), new_digest.as_deref()),
        ("applied", Some(NEW))
    );
}

/// The requested digest under another tag is not this refresh landing: settled as orphaned and
/// quarantined at once.
#[tokio::test]
async fn a_changed_reference_is_quarantined_at_once() {
    let db = memory().await;
    seed_service(&db, "web", Some("agent-1"), None).await;
    sqlx::query("UPDATE services SET image_ref = 'nginx:canary', image_digest = ?")
        .bind(NEW)
        .execute(&db)
        .await
        .expect("move the tag");
    acquire(&db, &held_refresh()).await;
    let dispatcher = dispatcher(&db, idle_hub(&db));
    let (marks, receiver) = watch::channel(Some(mark("s-1", 1)));
    let owner = spawn_owner(
        &dispatcher,
        vec![held_refresh()],
        &Authority::new("s-1"),
        receiver,
        Instant::now() + Duration::from_secs(60),
        &CancellationToken::new(),
    );
    owner.await.expect("the owner ran");
    drop(marks);
    assert_eq!(count(&db, "SELECT COUNT(*) FROM action_intents").await, 0);
    assert_eq!(
        count(&db, "SELECT COUNT(*) FROM action_quarantines").await,
        1
    );
}

/// No inventory confirms the refresh within the window: orphaned and quarantined, the documented
/// exception.
#[tokio::test]
async fn the_deadline_quarantines_what_is_still_held() {
    let db = memory().await;
    seed_service(&db, "web", Some("agent-1"), None).await;
    acquire(&db, &held_refresh()).await;
    let dispatcher = dispatcher(&db, idle_hub(&db));
    let (_marks, receiver) = watch::channel(None);
    spawn_owner(
        &dispatcher,
        vec![held_refresh()],
        &Authority::new("s-1"),
        receiver,
        Instant::now() + Duration::from_millis(50),
        &CancellationToken::new(),
    )
    .await
    .expect("the owner ran");
    assert_eq!(count(&db, "SELECT COUNT(*) FROM action_intents").await, 0);
    assert_eq!(
        count(&db, "SELECT COUNT(*) FROM action_quarantines").await,
        1
    );
}

/// Rows read while authority moved belong to no one inventory: nothing is judged from them, and
/// a stop leaves the intent for the next start.
#[tokio::test]
async fn nothing_is_judged_when_authority_moved_and_a_stop_leaves_the_intent() {
    let db = memory().await;
    seed_service(&db, "web", Some("agent-1"), None).await;
    set_digest(&db, NEW).await;
    acquire(&db, &held_refresh()).await;
    let dispatcher = dispatcher(&db, idle_hub(&db));
    let authority = Authority::new("s-2");
    let (marks, receiver) = watch::channel(None);
    let stop = CancellationToken::new();
    let owner = spawn_owner(
        &dispatcher,
        vec![held_refresh()],
        &authority,
        receiver,
        Instant::now() + Duration::from_secs(60),
        &stop,
    );
    authority.publish(&marks, "s-1", 1, &db).await;
    authority.checked.notified().await;
    stop.cancel();
    owner.await.expect("the owner ran");
    assert_eq!(count(&db, "SELECT COUNT(*) FROM action_intents").await, 1);
    assert_eq!(count(&db, "SELECT COUNT(*) FROM audit_events").await, 0);
    assert_eq!(
        count(&db, "SELECT COUNT(*) FROM action_quarantines").await,
        0
    );
}

/// A confirmed refresh whose settlement cannot be stored stays held: the next inventory settles
/// it, rather than the periodic sweep quarantining a refresh that landed.
#[tokio::test]
async fn a_confirmation_that_could_not_be_stored_stays_held() {
    let db = memory().await;
    seed_service(&db, "web", Some("agent-1"), None).await;
    set_digest(&db, NEW).await;
    acquire(&db, &held_refresh()).await;
    sqlx::query(
        "CREATE TRIGGER refuse_audit BEFORE INSERT ON audit_events \
         BEGIN SELECT RAISE(ABORT, 'refused'); END",
    )
    .execute(&db)
    .await
    .expect("make the audit append fail");
    let dispatcher = dispatcher(&db, idle_hub(&db));
    let authority = Authority::new("s-1");
    let (marks, receiver) = watch::channel(None);
    let owner = spawn_owner(
        &dispatcher,
        vec![held_refresh()],
        &authority,
        receiver,
        Instant::now() + Duration::from_secs(60),
        &CancellationToken::new(),
    );
    authority.publish(&marks, "s-1", 1, &db).await;
    authority.checked.notified().await;
    // The owner judged and tried to settle; the refusal left the intent in place.
    assert_eq!(count(&db, "SELECT COUNT(*) FROM action_intents").await, 1);
    sqlx::query("DROP TRIGGER refuse_audit")
        .execute(&db)
        .await
        .expect("let the audit append succeed");
    authority.publish(&marks, "s-1", 2, &db).await;
    owner.await.expect("the owner ran");
    assert_eq!(count(&db, "SELECT COUNT(*) FROM action_intents").await, 0);
    assert_eq!(
        count(&db, "SELECT COUNT(*) FROM action_quarantines").await,
        0
    );
    assert_eq!(
        count(
            &db,
            "SELECT COUNT(*) FROM audit_events WHERE result = 'success'"
        )
        .await,
        1
    );
}

/// The periodic sweep never settles an intent the owner holds: it starts only once the owner's
/// window is over, which settles what is still held exactly once.
#[tokio::test]
async fn the_periodic_sweep_waits_for_the_owner() {
    let db = memory().await;
    seed_service(&db, "web", Some("agent-1"), None).await;
    let mut old = held_refresh();
    // Older than the sweep's expiry, so a sweep running now would settle it.
    old.started_at = "2026-11-18T08:00:00Z".parse().expect("a time");
    acquire(&db, &old).await;
    let dispatcher = dispatcher(&db, idle_hub(&db));
    let (_marks, receiver) = watch::channel(None);
    let stop = CancellationToken::new();
    let sweep_interval = Duration::from_millis(10);
    let owner = dispatcher.start_recovery_within(
        vec![old],
        Authority::new("s-1"),
        receiver,
        (Duration::from_millis(300), sweep_interval),
        stop.clone(),
    );
    // A real elapsed window: many sweep intervals inside the owner's window.
    tokio::time::sleep(sweep_interval * 10).await;
    assert_eq!(count(&db, "SELECT COUNT(*) FROM action_intents").await, 1);
    assert_eq!(
        count(&db, "SELECT COUNT(*) FROM action_quarantines").await,
        0
    );
    owner.await.expect("the owner ran");
    stop.cancel();
    assert_eq!(count(&db, "SELECT COUNT(*) FROM action_intents").await, 0);
    assert_eq!(count(&db, "SELECT COUNT(*) FROM audit_events").await, 1);
    assert_eq!(
        count(&db, "SELECT COUNT(*) FROM action_quarantines").await,
        1
    );
}

/// A confirmed refresh still unsettled at the deadline is not orphaned: the spec proved it, so it
/// is never quarantined as unknown; the sweep settles it once storage recovers.
#[tokio::test]
async fn a_confirmed_refresh_unsettled_at_the_deadline_is_not_orphaned() {
    let db = memory().await;
    seed_service(&db, "web", Some("agent-1"), None).await;
    set_digest(&db, NEW).await;
    acquire(&db, &held_refresh()).await;
    sqlx::query(
        "CREATE TRIGGER refuse_success BEFORE INSERT ON audit_events \
         WHEN NEW.result = 'success' BEGIN SELECT RAISE(ABORT, 'refused'); END",
    )
    .execute(&db)
    .await
    .expect("make the success append fail");
    let dispatcher = dispatcher(&db, idle_hub(&db));
    let authority = Authority::new("s-1");
    let (marks, receiver) = watch::channel(None);
    let owner = spawn_owner(
        &dispatcher,
        vec![held_refresh()],
        &authority,
        receiver,
        Instant::now() + Duration::from_millis(300),
        &CancellationToken::new(),
    );
    authority.publish(&marks, "s-1", 1, &db).await;
    owner.await.expect("the owner ran");
    assert_eq!(count(&db, "SELECT COUNT(*) FROM action_intents").await, 1);
    assert_eq!(
        count(&db, "SELECT COUNT(*) FROM action_quarantines").await,
        0
    );

    // The periodic sweep, long past the intent's expiry, still does not orphan it while its
    // success cannot be stored.
    let later = Timestamp::MAX;
    dispatcher.sweep_expired_intents(later).await;
    assert_eq!(count(&db, "SELECT COUNT(*) FROM action_intents").await, 1);
    assert_eq!(
        count(&db, "SELECT COUNT(*) FROM action_quarantines").await,
        0
    );

    // Once storage recovers, the next tick settles it as the success it is.
    sqlx::query("DROP TRIGGER refuse_success")
        .execute(&db)
        .await
        .expect("let the success append");
    dispatcher.sweep_expired_intents(later).await;
    assert_eq!(count(&db, "SELECT COUNT(*) FROM action_intents").await, 0);
    assert_eq!(
        count(&db, "SELECT COUNT(*) FROM action_quarantines").await,
        0
    );
    assert_eq!(
        count(
            &db,
            "SELECT COUNT(*) FROM audit_events WHERE result = 'success'"
        )
        .await,
        1
    );
}

/// The authority can move while a look awaits one intent's settlement: the intents after it are
/// not judged from the old publisher's report, and stay held for a mark from the new one.
#[tokio::test]
async fn a_look_judges_nothing_once_the_authority_has_moved() {
    let db = memory().await;
    let first = intent(
        "op-a",
        &ActionType::ServiceDigestRefresh,
        TargetType::Service,
        "svc-a",
        Some(params()),
    );
    let second = intent(
        "op-b",
        &ActionType::ServiceDigestRefresh,
        TargetType::Service,
        "svc-b",
        Some(params()),
    );
    acquire(&db, &first).await;
    acquire(&db, &second).await;
    let dispatcher = dispatcher(&db, idle_hub(&db));
    let authority = Authority::new("s-1");
    // The first judgment runs under the authority; it has moved by the second.
    *authority.checks_left.lock().expect("lock") = Some(1);
    let (marks, receiver) = watch::channel(None);
    let stop = CancellationToken::new();
    let owner = spawn_owner(
        &dispatcher,
        vec![first, second],
        &authority,
        receiver,
        Instant::now() + Duration::from_secs(60),
        &stop,
    );
    // Neither service is listed: each would be ruled out.
    authority.publish_listing(&marks, "s-1", 1, std::collections::BTreeMap::new());
    let deadline = Instant::now() + Duration::from_secs(5);
    while count(&db, "SELECT COUNT(*) FROM action_quarantines").await == 0 {
        assert!(
            Instant::now() < deadline,
            "the first intent was never judged"
        );
        tokio::task::yield_now().await;
    }
    stop.cancel();
    owner.await.expect("the owner ran");
    assert_eq!(
        count(&db, "SELECT COUNT(*) FROM action_quarantines").await,
        1
    );
    assert_eq!(
        count(
            &db,
            "SELECT COUNT(*) FROM action_intents WHERE operation_id = 'op-b'"
        )
        .await,
        1,
        "the second intent stays held"
    );
}

/// A mark published as the deadline passes is still judged: the owner takes one last look before
/// it settles what is left as orphaned.
#[tokio::test]
async fn the_deadline_judges_the_newest_mark_first() {
    let db = memory().await;
    seed_service(&db, "web", Some("agent-1"), None).await;
    set_digest(&db, NEW).await;
    acquire(&db, &held_refresh()).await;
    let dispatcher = dispatcher(&db, idle_hub(&db));
    let authority = Authority::new("s-1");
    let (marks, receiver) = watch::channel(None);
    authority.publish(&marks, "s-1", 1, &db).await;
    let owner = spawn_owner(
        &dispatcher,
        vec![held_refresh()],
        &authority,
        receiver,
        // Well past, so the deadline is ready on the owner's first wait.
        Instant::now()
            .checked_sub(Duration::from_secs(1))
            .expect("an earlier instant"),
        &CancellationToken::new(),
    );
    owner.await.expect("the owner ran");
    assert_eq!(count(&db, "SELECT COUNT(*) FROM action_intents").await, 0);
    assert_eq!(
        count(&db, "SELECT COUNT(*) FROM action_quarantines").await,
        0
    );
    assert_eq!(
        count(
            &db,
            "SELECT COUNT(*) FROM audit_events WHERE result = 'success'"
        )
        .await,
        1
    );
}

/// A refresh ruled out whose orphan settlement cannot be stored stays held, so a later look
/// settles it rather than leave its lease holding the target for the rest of the window.
#[tokio::test]
async fn a_ruled_out_refresh_that_could_not_be_settled_stays_held() {
    let db = memory().await;
    // No service row: the refresh can no longer land.
    acquire(&db, &held_refresh()).await;
    sqlx::query(
        "CREATE TRIGGER refuse_quarantine BEFORE INSERT ON action_quarantines \
         BEGIN SELECT RAISE(ABORT, 'refused'); END",
    )
    .execute(&db)
    .await
    .expect("make the quarantine fail");
    let dispatcher = dispatcher(&db, idle_hub(&db));
    let authority = Authority::new("s-1");
    let (marks, receiver) = watch::channel(None);
    let owner = spawn_owner(
        &dispatcher,
        vec![held_refresh()],
        &authority,
        receiver,
        Instant::now() + Duration::from_secs(60),
        &CancellationToken::new(),
    );
    authority.publish(&marks, "s-1", 1, &db).await;
    authority.checked.notified().await;
    assert_eq!(count(&db, "SELECT COUNT(*) FROM action_intents").await, 1);
    sqlx::query("DROP TRIGGER refuse_quarantine")
        .execute(&db)
        .await
        .expect("let the quarantine succeed");
    authority.publish(&marks, "s-1", 2, &db).await;
    tokio::time::timeout(Duration::from_secs(5), owner)
        .await
        .expect("settled before the deadline")
        .expect("the owner ran");
    assert_eq!(count(&db, "SELECT COUNT(*) FROM action_intents").await, 0);
    assert_eq!(
        count(&db, "SELECT COUNT(*) FROM action_quarantines").await,
        1
    );
}

/// A confirmed refresh's history row commits with its settlement: when the row cannot be
/// written, nothing is settled and the intent stays for the next look.
#[tokio::test]
async fn a_confirmation_keeps_its_history_with_its_settlement() {
    let db = memory().await;
    seed_service(&db, "web", Some("agent-1"), None).await;
    set_digest(&db, NEW).await;
    acquire(&db, &held_refresh()).await;
    sqlx::query(
        "CREATE TRIGGER refuse_history BEFORE INSERT ON image_update_history \
         BEGIN SELECT RAISE(ABORT, 'refused'); END",
    )
    .execute(&db)
    .await
    .expect("make the history insert fail");
    let dispatcher = dispatcher(&db, idle_hub(&db));
    let authority = Authority::new("s-1");
    let (marks, receiver) = watch::channel(None);
    let owner = spawn_owner(
        &dispatcher,
        vec![held_refresh()],
        &authority,
        receiver,
        Instant::now() + Duration::from_secs(60),
        &CancellationToken::new(),
    );
    authority.publish(&marks, "s-1", 1, &db).await;
    authority.checked.notified().await;
    assert_eq!(count(&db, "SELECT COUNT(*) FROM action_intents").await, 1);
    assert_eq!(count(&db, "SELECT COUNT(*) FROM audit_events").await, 0);
    sqlx::query("DROP TRIGGER refuse_history")
        .execute(&db)
        .await
        .expect("let the history insert succeed");
    authority.publish(&marks, "s-1", 2, &db).await;
    owner.await.expect("the owner ran");
    assert_eq!(count(&db, "SELECT COUNT(*) FROM action_intents").await, 0);
    assert_eq!(
        count(&db, "SELECT COUNT(*) FROM image_update_history").await,
        1
    );
}

/// The startup sweep takes every intent the previous process left, one stamped in this same
/// second included: before the listener opens, none can be the new process's.
#[tokio::test]
async fn the_startup_sweep_takes_an_intent_from_the_same_second() {
    let db = memory().await;
    seed_service(&db, "web", Some("agent-1"), None).await;
    let dispatcher = dispatcher(&db, idle_hub(&db));
    let mut intent = held_refresh();
    intent.started_at = dispatcher.clock().now();
    acquire(&db, &intent).await;
    let held = dispatcher
        .sweep_startup(intent.started_at)
        .await
        .expect("the listing");
    assert_eq!(held.len(), 1, "the refresh is held for reconciliation");
}

/// The verdict rests on the marked report, not on the stored row: a row another report kept with
/// the requested digest does not confirm a refresh the marked inventory still lists at the old
/// one, and a later report listing the digest does.
#[tokio::test]
async fn the_verdict_rests_on_the_marked_report_not_the_stored_row() {
    let db = memory().await;
    seed_service(&db, "web", Some("agent-1"), None).await;
    acquire(&db, &held_refresh()).await;
    let stale = listed(&db).await;
    set_digest(&db, NEW).await;
    let dispatcher = dispatcher(&db, idle_hub(&db));
    let authority = Authority::new("s-1");
    let (marks, receiver) = watch::channel(None);
    let owner = spawn_owner(
        &dispatcher,
        vec![held_refresh()],
        &authority,
        receiver,
        Instant::now() + Duration::from_secs(60),
        &CancellationToken::new(),
    );
    authority.publish_listing(&marks, "s-1", 1, stale);
    authority.checked.notified().await;
    assert_eq!(count(&db, "SELECT COUNT(*) FROM action_intents").await, 1);
    authority.publish(&marks, "s-1", 2, &db).await;
    owner.await.expect("the owner ran");
    assert_eq!(count(&db, "SELECT COUNT(*) FROM action_intents").await, 0);
    assert_eq!(
        count(
            &db,
            "SELECT COUNT(*) FROM audit_events WHERE result = 'success'"
        )
        .await,
        1
    );
}
/// A confirmed refresh its run tracks is waited on from the settlement: it landed, with no
/// version to read the rollout from and no dispatch line, since it applied.
#[tokio::test]
async fn a_confirmed_tracked_refresh_is_waited_on() {
    use crate::db::repo::ops_workset::{ROLLOUT_WAITING, RolloutArm};
    use crate::db::testing::{seed_workset, workset_row};

    let db = memory().await;
    seed_service(&db, "web", Some("agent-1"), None).await;
    set_digest(&db, NEW).await;
    seed_workset(&db, "run-1", "web").await;
    let refresh = ActionIntent {
        run_id: Some("run-1".to_owned()),
        ..held_refresh()
    };
    action_lifecycle::lease_action_intent(
        &db,
        &refresh,
        Some(NEW),
        Some(&RolloutArm {
            old_image: "nginx:latest".to_owned(),
            new_image: format!("{}@{NEW}", expected_ref()),
        }),
    )
    .await
    .expect("the lease");
    action_lifecycle::record_intent_sent(&db, &refresh.operation_id, &params())
        .await
        .expect("record the send");
    let dispatcher = dispatcher(&db, idle_hub(&db));
    let authority = Authority::new("s-1");
    let (marks, receiver) = watch::channel(None);
    let owner = spawn_owner(
        &dispatcher,
        vec![refresh],
        &authority,
        receiver,
        Instant::now() + Duration::from_secs(60),
        &CancellationToken::new(),
    );
    authority.publish(&marks, "s-1", 1, &db).await;
    owner.await.expect("the owner ran");
    assert_eq!(count(&db, "SELECT COUNT(*) FROM action_intents").await, 0);
    let row = workset_row(&db, "run-1", "web").await;
    assert_eq!(row.rollout_state, ROLLOUT_WAITING);
    assert_eq!(row.rollout_floor, None);
    assert_eq!(row.rollout_dispatch_result, None);
    assert_eq!(row.rollout_dispatch_detail, None);
}
