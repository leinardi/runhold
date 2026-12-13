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
 *
 */
use std::sync::mpsc;

use super::*;
use crate::auth::identity::Role;

/// How long a wait the test expects to end promptly may take (`waitBound`).
const WAIT_BOUND: Duration = Duration::from_secs(5);

fn anonymous() -> Caller {
    Caller::from_identity(None, "")
}

/// Go: `TestDetach_SurvivesCallerCancellation`. The operation is an owned value with its own
/// deadline: nothing the caller does after detaching can end it, which in Rust is the request
/// future being dropped.
#[tokio::test]
async fn detach_survives_caller_cancellation() {
    let tracker = Tracker::new();
    let (sender, received) = tokio::sync::oneshot::channel();
    let request = tokio::spawn({
        let tracker = tracker.clone();
        async move {
            let op = tracker.detach(anonymous(), Duration::ZERO).unwrap();
            let _ = sender.send(op);
            std::future::pending::<()>().await;
        }
    });
    let op = received.await.unwrap();
    request.abort();
    let _ = request.await;
    assert!(
        op.deadline() > Instant::now(),
        "the operation outlives its caller"
    );
    assert_eq!(tracker.open_operations(), ["unlabeled"]);
}

/// Go: `TestDetach_CarriesIdentityAndRunID`
#[test]
fn detach_carries_identity_and_run_id() {
    let identity = Identity {
        actor: "alice".to_owned(),
        role: Role::Admin,
        source: Source::Scheduler,
    };
    let op = Tracker::new()
        .detach(
            Caller::from_identity(Some(&identity), "run-42"),
            Duration::ZERO,
        )
        .unwrap();
    assert_eq!(op.caller().actor, "alice");
    assert_eq!(op.caller().trigger, Trigger::Schedule);
    // The run ID links scheduled work to its run report: losing it would unlink every scheduled
    // mutation.
    assert_eq!(op.caller().run_id, "run-42");
    assert_eq!(op.nested().caller().run_id, "run-42");
}

/// Go: `TestDetach_NestedReusesTheSameOperation`
#[tokio::test(start_paused = true)]
async fn detach_nested_reuses_the_same_operation() {
    let tracker = Tracker::new();
    let outer = tracker
        .detach(anonymous(), Duration::from_secs(60))
        .unwrap();
    let inner = outer.nested();
    assert_eq!(
        inner.deadline(),
        outer.deadline(),
        "the outer operation's deadline"
    );
    // Ending the inner one does not end the operation the outer caller still owns.
    drop(inner);
    assert_eq!(tracker.open_operations().len(), 1);
}

/// Go: `TestTriggerFromSource`. Go's open string becomes the closed source; every source but
/// the API token and the scheduler is manual.
#[test]
fn trigger_from_source() {
    for (source, want) in [
        (Source::ApiToken, Trigger::ApiToken),
        (Source::Scheduler, Trigger::Schedule),
        (Source::LocalAdmin, Trigger::Manual),
        (Source::ReverseProxy, Trigger::Manual),
        (Source::None, Trigger::Manual),
    ] {
        assert_eq!(trigger_of(source), want, "{source:?}");
    }
    assert_eq!(
        anonymous().trigger,
        Trigger::Manual,
        "no identity is Go's zero source"
    );
    assert_eq!(anonymous().actor, "");
}

/// Go: `TestTracker_CloseAdmissionRefusesNewOperations`
#[test]
fn close_admission_refuses_new_operations() {
    let tracker = Tracker::new();
    tracker.close_admission();
    assert_eq!(
        tracker.detach(anonymous(), Duration::ZERO).err(),
        Some(ShuttingDown)
    );
    assert!(
        tracker.open_operations().is_empty(),
        "a refused operation was registered"
    );
}

/// Go: `TestTracker_CloseAdmissionReturnsAtOnceAndWaitFollowsRelease`
#[tokio::test]
async fn close_admission_returns_at_once_and_wait_follows_release() {
    let tracker = Tracker::new();
    let op = tracker.detach(anonymous(), Duration::ZERO).unwrap();
    // Synchronous: it cannot wait for the open operation.
    tracker.close_admission();
    let waited = tokio::spawn({
        let tracker = tracker.clone();
        async move { tracker.wait(Instant::now() + WAIT_BOUND).await }
    });
    // A negative assertion over a real window: the wait must still be blocked.
    tokio::time::sleep(Duration::from_millis(50)).await;
    assert!(
        !waited.is_finished(),
        "the wait returned with an operation still open"
    );
    drop(op);
    tokio::time::timeout(WAIT_BOUND, waited)
        .await
        .expect("the wait did not return after the last release")
        .unwrap()
        .unwrap();
}

/// Go: `TestTracker_NestedDetachAfterCloseReusesTheParentSlot`
#[tokio::test]
async fn nested_detach_after_close_reuses_the_parent_slot() {
    let tracker = Tracker::new();
    let outer = tracker
        .detach(anonymous(), Duration::from_secs(60))
        .unwrap();
    tracker.close_admission();
    let inner = outer.nested();
    drop(inner);
    assert_eq!(
        tracker.open_operations().len(),
        1,
        "the outer one is still open"
    );
    drop(outer);
    tracker.wait(Instant::now() + WAIT_BOUND).await.unwrap();
}

/// Go: `TestTracker_CancelTwiceReleasesOnce`. A drop runs once; a second owner's slot is
/// untouched by the first's release.
#[test]
fn cancel_twice_releases_once() {
    let tracker = Tracker::new();
    let first = tracker.detach(anonymous(), Duration::ZERO).unwrap();
    let second = tracker.detach(anonymous(), Duration::ZERO).unwrap();
    second.label("second");
    let first_id = first.root.id;
    drop(first);
    tracker.release(first_id);
    assert_eq!(tracker.open_operations(), ["second"]);
    drop(second);
    assert!(tracker.open_operations().is_empty());
}

/// Go: `TestTracker_WaitNamesTheOperationsStillOpen`
#[tokio::test]
async fn wait_names_the_operations_still_open() {
    let tracker = Tracker::new();
    let op = tracker.detach(anonymous(), Duration::ZERO).unwrap();
    let nested = op.nested();
    nested.label("op-123");
    nested.label("op-456");

    let waited = tracker
        .wait(Instant::now() + Duration::from_millis(20))
        .await;

    let open = waited.expect_err("the operation is still open");
    assert_eq!(open, OperationsOpen(vec!["op-123+op-456".to_owned()]));
    assert_eq!(
        open.to_string(),
        "operations still open (op-123+op-456): context deadline exceeded"
    );
}

/// Go: `TestTracker_RegistrationPausedAcrossCloseIsRefused`. The hook runs before the lock, so a
/// registration paused there and resumed after the close is refused rather than slipping in.
#[test]
fn registration_paused_across_close_is_refused() {
    let (paused, on_pause) = mpsc::channel::<()>();
    let (resume, on_resume) = mpsc::channel::<()>();
    let on_resume = Mutex::new(on_resume);
    let tracker = Tracker::with_admission_hook(move || {
        let _ = paused.send(());
        let _ = lock(&on_resume).recv();
    });
    let registering = std::thread::spawn({
        let tracker = tracker.clone();
        move || tracker.detach(anonymous(), Duration::ZERO).map(drop)
    });
    on_pause
        .recv_timeout(WAIT_BOUND)
        .expect("the registration paused");
    tracker.close_admission();
    resume.send(()).unwrap();
    assert_eq!(registering.join().unwrap(), Err(ShuttingDown));
    assert!(tracker.open_operations().is_empty());
}

/// The shutdown's wait also waits for a write an operation left running beside it, so a sent
/// request's record is not cut off by the database closing.
#[tokio::test]
async fn the_wait_lets_a_left_write_finish() {
    let tracker = Tracker::new();
    let (release, released) = tokio::sync::oneshot::channel::<()>();
    let finished = Arc::new(std::sync::atomic::AtomicBool::new(false));
    let marked = Arc::clone(&finished);
    tracker.spawn_marker(async move {
        let _ = released.await;
        marked.store(true, std::sync::atomic::Ordering::SeqCst);
    });
    let deadline = Instant::now() + Duration::from_secs(5);
    let waiting = tokio::spawn({
        let tracker = tracker.clone();
        async move { tracker.wait(deadline).await }
    });
    tokio::task::yield_now().await;
    assert!(!waiting.is_finished());
    let _ = release.send(());
    waiting.await.expect("the wait").expect("nothing left open");
    assert!(finished.load(std::sync::atomic::Ordering::SeqCst));
}
