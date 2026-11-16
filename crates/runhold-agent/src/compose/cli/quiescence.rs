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

//! How long the agent watches a force-killed operation before giving up (Go's `Quiescence`).

use std::time::Duration;

use runhold_docker::CallContext;
use tokio::time::Instant;

/// How long the agent watches after a forced kill, and what counts as settled (`Quiescence`).
///
/// It bounds waiting; it never establishes an outcome: a quiet interval cannot mean the daemon
/// finished (see [`Execution::indeterminate`](super::Execution::indeterminate)).
#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub struct Quiescence {
    /// The total time to watch.
    pub window: Duration,
    /// How often to sample.
    pub interval: Duration,
    /// How many consecutive identical samples count as settled.
    pub stable: u32,
}

impl Default for Quiescence {
    /// The milestone's fixed policy (`DefaultQuiescence`): a minute of watching, judged over
    /// three consecutive five-second samples.
    fn default() -> Self {
        Self {
            window: Duration::from_secs(60),
            interval: Duration::from_secs(5),
            stable: 3,
        }
    }
}

impl Quiescence {
    /// Samples until the fingerprint stops changing, the window expires, or `cx` ends
    /// (`Wait`); answers whether things stopped moving within the window.
    ///
    /// That answer is not an outcome: a caller that turned "settled" into "the refresh failed
    /// cleanly" would be claiming the daemon finished, which nothing here can establish. A zero
    /// value takes the default's, since a zero interval would busy-loop and a zero count would
    /// make the first sample settled.
    pub async fn wait<Sample, Fut, Failure>(&self, cx: &CallContext, mut sample: Sample) -> bool
    where
        Sample: FnMut() -> Fut,
        Fut: Future<Output = Result<String, Failure>>,
    {
        let defaults = Self::default();
        let window = non_zero(self.window, defaults.window);
        let interval = non_zero(self.interval, defaults.interval);
        let stable = if self.stable < 1 {
            defaults.stable
        } else {
            self.stable
        };
        let deadline = Instant::now() + window;
        let mut previous: Option<String> = None;
        let mut seen = 0_u32;
        while Instant::now() < deadline {
            match sample().await {
                // A sample that could not be taken is not a stable sample: the run of identical
                // answers starts again rather than being carried across a gap.
                Err(_) => {
                    seen = 0;
                    previous = None;
                }
                Ok(fingerprint) => {
                    seen = if previous.as_ref() == Some(&fingerprint) {
                        seen + 1
                    } else {
                        1
                    };
                    previous = Some(fingerprint);
                    if seen >= stable {
                        return true;
                    }
                }
            }
            tokio::select! {
                _ = cx.done() => return false,
                () = tokio::time::sleep(interval) => {}
            }
        }
        false
    }
}

fn non_zero(value: Duration, default: Duration) -> Duration {
    if value.is_zero() { default } else { value }
}
