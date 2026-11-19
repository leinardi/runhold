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

//! The session limits (`limits_test.go`).

use futures_util::future::join_all;

use super::{CONTAINER, HARNESS_ENDING, Harness, alice, bob, enabled_config, far, start_params};
use crate::config::Terminal;
use crate::terminal::{TerminalError, reason};

/// Every limit counts every live state, detached included: a detached session still holds a PTY.
/// Go: `TestLimits_PerOwnerAndPerAgent`
#[tokio::test]
async fn limits_per_owner_and_per_agent() {
    let harness = Harness::with(
        Terminal {
            max_sessions: 3,
            max_sessions_per_owner: 2,
            max_sessions_per_agent: 3,
            ..enabled_config()
        },
        &["cont-b", "cont-c"],
        HARNESS_ENDING,
    )
    .await;
    let first = harness.start_started(&alice()).await;
    harness
        .manager
        .detach(&first.session_id, &first.id, reason::CLIENT_DISCONNECTED)
        .await;
    let _second = harness.start_on(&alice(), "cont-b").await;
    let third = harness
        .manager
        .start(&alice(), start_params("cont-c", ""))
        .await;
    assert!(
        matches!(third, Err(TerminalError::SessionLimit)),
        "third start: {third:?}"
    );
    let _bobs = harness.start_on(&bob(), "cont-c").await;
    let global = harness
        .manager
        .start(&bob(), start_params(CONTAINER, ""))
        .await;
    assert!(
        matches!(global, Err(TerminalError::SessionLimit)),
        "global-limit start: {global:?}"
    );
}

/// Two starts can never both take the last slot.
/// Go: `TestLimits_ConcurrentStartsNeverExceed`
#[tokio::test(flavor = "multi_thread", worker_threads = 4)]
async fn limits_concurrent_starts_never_exceed() {
    const ATTEMPTS: usize = 40;
    const LIMIT: usize = 5;
    let harness = Harness::new(Terminal {
        max_sessions: 5,
        max_sessions_per_owner: 5,
        max_sessions_per_agent: 5,
        ..enabled_config()
    })
    .await;
    let starts = (0..ATTEMPTS).map(|_| {
        let manager = harness.manager.clone();
        tokio::spawn(async move {
            manager
                .start(&alice(), start_params(CONTAINER, ""))
                .await
                .is_ok()
        })
    });
    let succeeded = join_all(starts)
        .await
        .into_iter()
        .filter(|started| *started.as_ref().expect("a start task"))
        .count();
    assert!(succeeded <= LIMIT, "{succeeded} starts succeeded");
    assert!(harness.manager.sessions(far()).await.len() <= LIMIT);
}
