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

//! The cutoff's decisions, one gate at a time.

use std::sync::Arc;

use super::{Arbiter, Decision, Gate, Phase};

fn live(arbiter: &Arbiter, id: &str, run_id: Option<&str>, hand_off: bool) -> Arc<Gate> {
    let gate = Gate::new(run_id.map(str::to_owned), hand_off);
    arbiter.register(id, &gate);
    gate
}

#[test]
fn a_leased_operation_cut_before_its_send_is_never_sent() {
    let arbiter = Arbiter::default();
    let gate = live(&arbiter, "op-1", Some("run-1"), true);
    assert_eq!(arbiter.cut_all(), [("op-1".to_owned(), Decision::NotSent)]);
    assert!(!gate.begin_send(false), "the send path finds it decided");
}

/// The cutoff waits out a send in progress: one whose frame then fails to leave is over before the
/// cutoff sees it, so it is settled as the failure it is, never handed off as if it had gone out.
#[test]
fn a_cutoff_during_a_send_that_fails_finds_the_exchange_over() {
    let arbiter = Arc::new(Arbiter::default());
    let gate = live(&arbiter, "op-1", Some("run-1"), true);
    let decided = std::sync::Mutex::new(None);
    let sent = std::thread::scope(|scope| {
        gate.send(false, || {
            scope.spawn(|| {
                *decided.lock().expect("lock") = Some(arbiter.cut_all());
            });
            // Ordering barrier: the cutoff's thread reaches the gate while the send is under
            // way; a real elapsed window, since the thread has nothing to signal before it blocks.
            std::thread::sleep(std::time::Duration::from_millis(50));
            Err::<(), &str>("the session refused the frame")
        })
    });
    assert_eq!(sent, Some(Err("the session refused the frame")));
    assert_eq!(
        decided.into_inner().expect("lock"),
        Some(vec![("op-1".to_owned(), Decision::Settled)])
    );
    assert_eq!(gate.answered(), Phase::Answered);
}

/// While the frame is enqueued the operation reads as not yet sent, and a send that then fails
/// never reads as sent at all: a cancelled caller waiting for the request to leave is never
/// released by a frame that did not.
#[tokio::test]
async fn an_operation_whose_enqueue_fails_never_reads_as_left() {
    let gate = Gate::new(None, false);
    let mut during = None;
    let sent = gate.send(false, || {
        during = Some(*gate.phase.borrow());
        Err::<(), &str>("the session refused the frame")
    });
    assert_eq!(sent, Some(Err("the session refused the frame")));
    assert_eq!(
        during,
        Some(Phase::Leased),
        "nothing had left during the enqueue"
    );
    assert_eq!(*gate.phase.borrow(), Phase::Answered);
    // Negative assertion: a real elapsed window in which the gate must not report the request as
    // having left.
    assert!(
        tokio::time::timeout(std::time::Duration::from_millis(50), gate.left())
            .await
            .is_err(),
        "a frame that never left released the caller"
    );
}

#[test]
fn a_cut_flag_read_by_the_send_path_keeps_it_unsent() {
    let arbiter = Arbiter::default();
    let gate = live(&arbiter, "op-1", Some("run-1"), false);
    arbiter.cut_runs(&["run-1".to_owned()]);
    assert!(arbiter.is_cut(Some("run-1")));
    assert!(!arbiter.is_cut(Some("run-2")));
    assert!(!arbiter.is_cut(None));
    assert!(!gate.begin_send(arbiter.is_cut(Some("run-1"))));
}

#[test]
fn a_waiting_operation_is_handed_off_or_abandoned_by_its_kind() {
    let arbiter = Arbiter::default();
    let refresh = live(&arbiter, "op-refresh", None, true);
    let restart = live(&arbiter, "op-restart", None, false);
    assert!(refresh.begin_send(false));
    assert!(restart.begin_send(false));
    let mut decided = arbiter.cut_all();
    decided.sort_by(|first, second| first.0.cmp(&second.0));
    assert_eq!(
        decided,
        [
            ("op-refresh".to_owned(), Decision::HandedOff),
            ("op-restart".to_owned(), Decision::Abandoned),
        ]
    );
    assert_eq!(
        refresh.answered(),
        Phase::HandedOff,
        "a late answer does not undo it"
    );
    assert_eq!(restart.answered(), Phase::Abandoned);
}

#[test]
fn an_answered_operation_keeps_its_answer_and_a_decision_is_taken_once() {
    let arbiter = Arbiter::default();
    let gate = live(&arbiter, "op-1", Some("run-1"), true);
    assert!(gate.begin_send(false));
    assert_eq!(gate.answered(), Phase::Answered);
    assert_eq!(arbiter.cut_all(), [("op-1".to_owned(), Decision::Settled)]);
    assert_eq!(arbiter.cut_all(), [("op-1".to_owned(), Decision::Settled)]);
}

#[test]
fn a_run_s_cutoff_decides_only_its_own_operations() {
    let arbiter = Arbiter::default();
    let mine = live(&arbiter, "op-mine", Some("run-1"), true);
    let other = live(&arbiter, "op-other", Some("run-2"), true);
    assert_eq!(
        arbiter.cut_runs(&["run-1".to_owned()]),
        [("op-mine".to_owned(), Decision::NotSent)]
    );
    assert!(!mine.begin_send(false));
    assert!(other.begin_send(arbiter.is_cut(Some("run-2"))));
    arbiter.unregister("op-other");
    assert!(arbiter.cut_all().iter().all(|(id, _)| id != "op-other"));
}
