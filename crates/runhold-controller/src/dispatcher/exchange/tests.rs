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
use super::*;

/// Go: `TestUnansweredErr`. The answer does not depend on which of two ready outcomes the select
/// picked: an expired budget decides it, and a stop only while the agent still had time.
#[test]
fn unanswered_err() {
    for (name, expired, reason, want) in [
        (
            "budget expired and caller canceled",
            true,
            StopReason::Canceled,
            "agent action timed out",
        ),
        (
            "budget expired and caller deadline passed",
            true,
            StopReason::DeadlineExceeded,
            "agent action timed out",
        ),
        (
            "caller canceled with budget left",
            false,
            StopReason::Canceled,
            "dispatch canceled before agent replied: context canceled",
        ),
        (
            "caller deadline passed with budget left",
            false,
            StopReason::DeadlineExceeded,
            "dispatch canceled before agent replied: context deadline exceeded",
        ),
    ] {
        let error = unanswered(expired, reason).into_dispatch("agent");
        assert_eq!(error.to_string(), want, "{name}");
    }
}

/// Go: `TestTimerFired`
#[test]
fn timer_fired() {
    let now = Instant::now();
    assert_eq!(
        stop_outcome(now + Duration::from_secs(3600), now),
        PendingOutcome::Canceled,
        "a budget with an hour to run has not fired"
    );
    assert_eq!(
        stop_outcome(now, now + Duration::from_millis(50)),
        PendingOutcome::Timeout,
        "an expired budget has fired"
    );
}
