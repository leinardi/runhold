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

use std::sync::Arc;
use std::sync::mpsc::sync_channel;
use std::thread;

use clock::FakeClock;
use jiff::Timestamp;

use super::{
    DEFAULT_MAX_SUBSCRIBERS, DEFAULT_RING_BYTES, MAX_LINE_BYTES, Ring, SUBSCRIBER_BUFFER,
    TRUNCATED_MARKER, TooManySubscribers,
};

fn ring(max_bytes: usize) -> Ring {
    Ring::new(max_bytes, Arc::new(FakeClock::new(Timestamp::UNIX_EPOCH)))
}

/// Go: `TestRingEvictsOldestPastItsBudget`
#[test]
fn ring_evicts_oldest_past_its_budget() {
    let ring = ring(100);
    for index in 0..30 {
        ring.append(&format!("line {index:02}"));
    }
    let lines = ring.snapshot(0);
    let total: usize = lines.iter().map(|line| line.text.len()).sum();
    assert!(total <= 100, "ring retains {total} bytes");
    assert_eq!(lines.last().map(|line| line.text.as_str()), Some("line 29"));
    assert!(
        lines.windows(2).all(|pair| pair[1].seq == pair[0].seq + 1),
        "retained lines are not a contiguous run"
    );
    let tail = ring.snapshot(3);
    assert_eq!(tail.len(), 3);
    assert_eq!(tail[2].text, "line 29");
}

/// Go: `TestRingCapsALongLine`
#[test]
fn ring_caps_a_long_line() {
    let ring = ring(DEFAULT_RING_BYTES);
    ring.append(&"é".repeat(MAX_LINE_BYTES));
    let text = ring.snapshot(0).remove(0).text;
    let kept = text
        .strip_suffix(TRUNCATED_MARKER)
        .expect("a long line is marked as truncated");
    assert!(kept.len() <= MAX_LINE_BYTES, "kept {} bytes", kept.len());
    assert!(
        kept.starts_with('é') && !kept.contains('\u{fffd}'),
        "the cut split a character"
    );
}

/// Go: `TestSnapshotAndSubscribeLosesAndRepeatsNothing`: lines written while a reader joins land
/// either in its snapshot or on its channel, exactly once, in order.
#[test]
fn snapshot_and_subscribe_loses_and_repeats_nothing() {
    const TOTAL: usize = 2000;
    // The writer still has credit when the reader joins, so it keeps appending meanwhile.
    const JOIN_AT: usize = SUBSCRIBER_BUFFER / 2;

    let ring = ring(DEFAULT_RING_BYTES);
    // Credits bound how far the writer runs ahead: unbounded, a descheduled reader falls behind
    // and is dropped by design, which is not what this test is about.
    let (credit, credits) = sync_channel::<()>(SUBSCRIBER_BUFFER);
    for _ in 0..SUBSCRIBER_BUFFER {
        credit.send(()).expect("credit");
    }
    let (joined_tx, joined) = sync_channel::<()>(1);
    let writer = {
        let ring = ring.clone();
        thread::spawn(move || {
            for index in 0..TOTAL {
                if credits.recv().is_err() {
                    return;
                }
                ring.append(&format!("line {index}"));
                if index + 1 == JOIN_AT {
                    joined_tx.send(()).expect("joined");
                }
            }
        })
    };
    joined.recv().expect("the writer reached the join point");

    let (snapshot, mut subscription) = ring.snapshot_and_subscribe(0).expect("subscribe");
    let mut seen: Vec<u64> = Vec::with_capacity(TOTAL);
    for line in snapshot {
        seen.push(line.seq);
        let _ = credit.send(());
    }
    while seen.len() < TOTAL {
        let Some(line) = subscription.lines.blocking_recv() else {
            panic!(
                "subscription closed after {} of {TOTAL} lines (overflowed: {})",
                seen.len(),
                subscription.overflowed()
            );
        };
        seen.push(line.seq);
        let _ = credit.send(());
    }
    writer.join().expect("the writer");
    for (index, seq) in seen.iter().enumerate() {
        assert_eq!(*seq, index as u64 + 1, "a line was lost or repeated");
    }
}

/// Go: `TestSlowSubscriberIsDroppedNotWaitedFor`
#[test]
fn slow_subscriber_is_dropped_not_waited_for() {
    let ring = ring(DEFAULT_RING_BYTES);
    let mut subscription = ring.subscribe().expect("subscribe");
    for index in 0..=SUBSCRIBER_BUFFER {
        ring.append(&format!("line {index}"));
    }
    let mut received = 0;
    while subscription.lines.blocking_recv().is_some() {
        received += 1;
    }
    assert_eq!(received, SUBSCRIBER_BUFFER, "lines before the drop");
    assert!(
        subscription.overflowed(),
        "the drop was not reported as an overflow"
    );
    assert_eq!(
        ring.subscriber_count(),
        0,
        "the dropped reader still counts"
    );
}

/// Go: `TestRingLimitsSubscribersAndReleasesOnCancel`
#[test]
fn ring_limits_subscribers_and_releases_on_cancel() {
    let ring = ring(DEFAULT_RING_BYTES);
    let mut subscriptions: Vec<_> = (0..DEFAULT_MAX_SUBSCRIBERS)
        .map(|_| ring.subscribe().expect("subscribe within the cap"))
        .collect();
    assert_eq!(
        ring.snapshot_and_subscribe(10).map(|_| ()),
        Err(TooManySubscribers)
    );
    subscriptions[0].cancel();
    subscriptions[0].cancel();
    assert!(
        subscriptions[0].lines.blocking_recv().is_none(),
        "a cancelled subscription's channel is still open"
    );
    assert!(
        !subscriptions[0].overflowed(),
        "a cancel was reported as an overflow"
    );
    let freed = ring.subscribe().expect("a cancel frees a slot");
    drop(freed);
    assert_eq!(
        ring.subscriber_count(),
        DEFAULT_MAX_SUBSCRIBERS - 1,
        "a drop frees a slot too"
    );
}
