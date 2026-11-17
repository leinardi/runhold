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
 * Adapted from swarm-scheduler-exporter/testenv/tests/integration/wait.rs at 2b6846a0f521, originally MIT, Copyright (c) 2026 Roberto Leinardi.
 */

//! Waiting for a condition: one poll loop for the harness, the launcher and the tests.

use std::time::Duration;

use testenv_core::context::Context;
use tokio::time::{Instant, MissedTickBehavior};

/// How often a wait re-checks its condition, as Go's `serviceReadyPoll` and `dindPollInterval`.
pub const POLL_INTERVAL: Duration = Duration::from_millis(500);

/// A std duration as text (`30s`, `1.5s`).
#[must_use]
pub fn go_duration(value: Duration) -> String {
    format!("{value:?}")
}

/// Calls `check` every [`POLL_INTERVAL`] until it succeeds, `timeout` elapses or `ctx` ends, and
/// returns its last error otherwise, after what was awaited.
///
/// # Errors
///
/// `what`, then why the wait ended, then the check's last error.
pub async fn poll_until(
    ctx: &Context,
    timeout: Duration,
    what: &str,
    mut check: impl AsyncFnMut() -> Result<(), String>,
) -> Result<(), String> {
    poll_for(ctx, timeout, what, async || match check().await {
        Ok(()) => Attempt::Done(()),
        Err(last) => Attempt::Retry(last),
    })
    .await
}

/// One look at a condition [`poll_for`] waits on.
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum Attempt<T> {
    /// The condition holds, with what it produced.
    Done(T),
    /// Not yet, and why: the wait goes on.
    Retry(String),
    /// It never will, and why: the wait ends at once.
    Fail(String),
}

/// Calls `check` every [`POLL_INTERVAL`] until it is [`Attempt::Done`] and returns what it
/// produced; an [`Attempt::Fail`] ends the wait at once.
///
/// # Errors
///
/// `what`, then why the wait ended (the check failed, `timeout` elapsed or `ctx` ended), then the
/// check's last answer.
pub async fn poll_for<T>(
    ctx: &Context,
    timeout: Duration,
    what: &str,
    mut check: impl AsyncFnMut() -> Attempt<T>,
) -> Result<T, String> {
    let deadline = Instant::now() + timeout;
    let mut ticker = tokio::time::interval(POLL_INTERVAL);
    ticker.set_missed_tick_behavior(MissedTickBehavior::Skip);
    // The first tick is immediate; Go's ticker first fires after one interval.
    ticker.tick().await;
    loop {
        let last = match check().await {
            Attempt::Done(value) => return Ok(value),
            Attempt::Fail(why) => return Err(format!("{what}: {why}")),
            Attempt::Retry(last) => last,
        };
        let tick = tokio::time::timeout_at(deadline, ticker.tick());
        match ctx.run(tick).await {
            Err(ended) => return Err(format!("{what}: {ended}: {last}")),
            Ok(Err(_)) => {
                return Err(format!(
                    "{what}: not met within {}: {last}",
                    go_duration(timeout)
                ));
            }
            Ok(Ok(_)) => {}
        }
    }
}

#[cfg(test)]
mod tests {
    use std::time::Duration;

    use testenv_core::context::Context;

    use super::{Attempt, poll_for, poll_until};

    /// A check that passes on its third call ends the wait; one that never passes ends it at the
    /// timeout with its last error.
    #[tokio::test(start_paused = true)]
    async fn polls_until_the_check_passes_or_time_runs_out() {
        let ctx = Context::background();
        let mut calls = 0;
        poll_until(&ctx, Duration::from_secs(5), "third call", async || {
            calls += 1;
            if calls < 3 {
                Err(format!("call {calls}"))
            } else {
                Ok(())
            }
        })
        .await
        .unwrap();
        assert_eq!(calls, 3);

        let error = poll_until(&ctx, Duration::from_secs(2), "never", async || {
            Err("still not".to_owned())
        })
        .await
        .unwrap_err();
        assert_eq!(error, "never: not met within 2s: still not");
    }

    /// A check that fails ends the wait at once, without waiting out the timeout; one that is
    /// done returns what it produced.
    #[tokio::test(start_paused = true)]
    async fn a_failed_check_ends_the_wait_at_once() {
        let ctx = Context::background();
        let started = tokio::time::Instant::now();
        let mut calls = 0;
        let error = poll_for::<()>(&ctx, Duration::from_secs(60), "refused", async || {
            calls += 1;
            if calls < 2 {
                Attempt::Retry("not yet".to_owned())
            } else {
                Attempt::Fail("answered 500".to_owned())
            }
        })
        .await
        .unwrap_err();
        assert_eq!(error, "refused: answered 500");
        assert!(
            started.elapsed() < Duration::from_secs(2),
            "{:?}",
            started.elapsed()
        );

        let value = poll_for(&ctx, Duration::from_secs(5), "value", async || {
            Attempt::Done(7)
        })
        .await
        .unwrap();
        assert_eq!(value, 7);
    }
}
