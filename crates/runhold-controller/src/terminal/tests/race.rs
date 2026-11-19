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

//! Concurrent access from every direction a deployment has (`race_test.go`). Go's carry no
//! assertion beyond the race detector's; here each also runs on several worker threads and
//! must finish, which is what a lock-order or ownership mistake would break.

use std::future::Future;
use std::sync::Arc;
use std::time::Duration;

use futures_util::future::join_all;
use jiff::SignedDuration;

use super::attach::attach_params;
use super::{
    CONTAINER, Harness, alice, enabled_config, end_env, far, output_env, poll_frame, start_params,
};
use crate::config::Terminal;
use crate::terminal::{AttachParams, reason};

/// Runs `tasks` at once and waits for every one, failing on a panic or a hang.
async fn all<F>(tasks: Vec<F>)
where
    F: Future<Output = ()> + Send + 'static,
{
    let handles = tasks.into_iter().map(tokio::spawn);
    let joined = tokio::time::timeout(Duration::from_secs(30), join_all(handles))
        .await
        .expect("the racing tasks did not finish");
    for task in joined {
        task.expect("a racing task panicked");
    }
}

/// Boxes a racing task so differently typed ones share a list.
fn task(
    future: impl Future<Output = ()> + Send + 'static,
) -> std::pin::Pin<Box<dyn Future<Output = ()> + Send>> {
    Box::pin(future)
}

fn takeover(session_id: &str) -> AttachParams {
    AttachParams {
        takeover: true,
        ..attach_params(session_id, 80, 24)
    }
}

/// Go: `TestRace_AttachVersusOutput`
#[tokio::test(flavor = "multi_thread", worker_threads = 4)]
async fn race_attach_versus_output() {
    let harness = Arc::new(Harness::new(enabled_config()).await);
    let attachment = Arc::new(harness.start_started(&alice()).await);
    let delivering = {
        let (harness, attachment) = (Arc::clone(&harness), Arc::clone(&attachment));
        task(async move {
            for _ in 0..50 {
                harness.hub.deliver(
                    &attachment.session_id,
                    output_env(&attachment.session_id, b"noise"),
                );
                tokio::task::yield_now().await;
            }
        })
    };
    let attaching = {
        let (harness, attachment) = (Arc::clone(&harness), Arc::clone(&attachment));
        task(async move {
            let mut previous = attachment.id.clone();
            for _ in 0..10 {
                let Ok(next) = harness
                    .manager
                    .attach(
                        &alice(),
                        AttachParams {
                            previous_attachment_id: previous.clone(),
                            ..attach_params(&attachment.session_id, 80, 24)
                        },
                    )
                    .await
                else {
                    return;
                };
                previous = next.id;
            }
        })
    };
    let polling = {
        let attachment = Arc::clone(&attachment);
        task(async move {
            for _ in 0..50 {
                let _ = poll_frame(&attachment, Duration::from_millis(1)).await;
            }
        })
    };
    all(vec![delivering, attaching, polling]).await;
}

/// Go: `TestRace_ReplacementVersusInput`
#[tokio::test(flavor = "multi_thread", worker_threads = 4)]
async fn race_replacement_versus_input() {
    let harness = Arc::new(Harness::new(enabled_config()).await);
    let attachment = Arc::new(harness.start_started(&alice()).await);
    let typing = {
        let (harness, attachment) = (Arc::clone(&harness), Arc::clone(&attachment));
        task(async move {
            for _ in 0..100 {
                let session_id = &attachment.session_id;
                let _ = harness
                    .manager
                    .input(session_id, &attachment.id, Some(b"x".to_vec()))
                    .await;
                let _ = harness
                    .manager
                    .resize(session_id, &attachment.id, 100, 40)
                    .await;
            }
        })
    };
    let replacing = {
        let (harness, attachment) = (Arc::clone(&harness), Arc::clone(&attachment));
        task(async move {
            for _ in 0..10 {
                let _ = harness
                    .manager
                    .attach(&alice(), takeover(&attachment.session_id))
                    .await;
            }
        })
    };
    all(vec![typing, replacing]).await;
}

/// Go: `TestRace_IdleVersusInput`
#[tokio::test(flavor = "multi_thread", worker_threads = 4)]
async fn race_idle_versus_input() {
    let harness = Arc::new(
        Harness::new(Terminal {
            max_idle: SignedDuration::from_millis(20),
            ..enabled_config()
        })
        .await,
    );
    let attachment = Arc::new(harness.start_started(&alice()).await);
    let typing = {
        let (harness, attachment) = (Arc::clone(&harness), Arc::clone(&attachment));
        task(async move {
            for _ in 0..100 {
                let _ = harness
                    .manager
                    .input(&attachment.session_id, &attachment.id, Some(b"x".to_vec()))
                    .await;
                tokio::time::sleep(Duration::from_millis(1)).await;
            }
        })
    };
    let listing = {
        let harness = Arc::clone(&harness);
        task(async move {
            for _ in 0..20 {
                let _ = harness.manager.sessions(far()).await;
                tokio::time::sleep(Duration::from_millis(2)).await;
            }
        })
    };
    all(vec![typing, listing]).await;
}

/// Go: `TestRace_OverrunVersusAttach`
#[tokio::test(flavor = "multi_thread", worker_threads = 4)]
async fn race_overrun_versus_attach() {
    let harness = Arc::new(Harness::new(enabled_config()).await);
    let attachment = Arc::new(harness.start_started(&alice()).await);
    let delivering = {
        let (harness, attachment) = (Arc::clone(&harness), Arc::clone(&attachment));
        task(async move {
            let chunk = vec![0; 32 * 1024];
            for _ in 0..20 {
                harness.hub.deliver(
                    &attachment.session_id,
                    output_env(&attachment.session_id, &chunk),
                );
                tokio::task::yield_now().await;
            }
        })
    };
    let replacing = {
        let (harness, attachment) = (Arc::clone(&harness), Arc::clone(&attachment));
        task(async move {
            for _ in 0..10 {
                let _ = harness
                    .manager
                    .attach(&alice(), takeover(&attachment.session_id))
                    .await;
            }
        })
    };
    all(vec![delivering, replacing]).await;
}

/// Go: `TestRace_EndVersusNaturalEOF`
#[tokio::test(flavor = "multi_thread", worker_threads = 4)]
async fn race_end_versus_natural_eof() {
    let harness = Arc::new(Harness::new(enabled_config()).await);
    let attachment = Arc::new(harness.start_started(&alice()).await);
    let ending = {
        let (harness, attachment) = (Arc::clone(&harness), Arc::clone(&attachment));
        task(async move {
            let _ = harness.manager.end(&alice(), &attachment.session_id).await;
        })
    };
    let eof = {
        let (harness, attachment) = (Arc::clone(&harness), Arc::clone(&attachment));
        task(async move {
            harness.hub.deliver(
                &attachment.session_id,
                end_env(&attachment.session_id, "eof", None),
            );
        })
    };
    all(vec![ending, eof]).await;
    harness.wait_for_no_sessions().await;
}

/// Go: `TestRace_OverflowVersusEnd`
#[tokio::test(flavor = "multi_thread", worker_threads = 4)]
async fn race_overflow_versus_end() {
    let harness = Arc::new(Harness::new(enabled_config()).await);
    let attachment = Arc::new(harness.start_started(&alice()).await);
    let overflowing = {
        let (harness, attachment) = (Arc::clone(&harness), Arc::clone(&attachment));
        task(async move {
            harness.hub.overflow_sink(&attachment.session_id);
        })
    };
    let ending = {
        let (harness, attachment) = (Arc::clone(&harness), Arc::clone(&attachment));
        task(async move {
            let _ = harness.manager.end(&alice(), &attachment.session_id).await;
        })
    };
    all(vec![overflowing, ending]).await;
    harness.hub.deliver(
        &attachment.session_id,
        end_env(&attachment.session_id, "stopped", None),
    );
    harness.wait_for_no_sessions().await;
}

/// Close against starts in all three windows (before the reservation, between the record and
/// the dispatch, after the dispatch), against attaches and an agent disconnect; also the lock
/// order of the registry over the hub.
/// Go: `TestRace_CloseVersusStartAndAttach`
#[tokio::test(flavor = "multi_thread", worker_threads = 4)]
async fn race_close_versus_start_and_attach() {
    let harness = Arc::new(
        Harness::new(Terminal {
            max_sessions: 40,
            max_sessions_per_owner: 40,
            max_sessions_per_agent: 40,
            ..enabled_config()
        })
        .await,
    );
    let existing = Arc::new(harness.start_started(&alice()).await);
    let mut tasks = Vec::new();
    for _ in 0..12 {
        let harness = Arc::clone(&harness);
        tasks.push(task(async move {
            if let Ok(attachment) = harness
                .manager
                .start(&alice(), start_params(CONTAINER, ""))
                .await
            {
                harness
                    .manager
                    .detach(
                        &attachment.session_id,
                        &attachment.id,
                        reason::CLIENT_DISCONNECTED,
                    )
                    .await;
            }
        }));
    }
    for _ in 0..4 {
        let (harness, existing) = (Arc::clone(&harness), Arc::clone(&existing));
        tasks.push(task(async move {
            let _ = harness
                .manager
                .attach(&alice(), takeover(&existing.session_id))
                .await;
        }));
    }
    {
        let (harness, existing) = (Arc::clone(&harness), Arc::clone(&existing));
        tasks.push(task(async move {
            harness.hub.disconnect_agent(&existing.session_id);
        }));
    }
    {
        let harness = Arc::clone(&harness);
        tasks.push(task(async move {
            tokio::time::sleep(Duration::from_millis(5)).await;
            let _ = harness.manager.close(far()).await;
        }));
    }
    all(tasks).await;
}
