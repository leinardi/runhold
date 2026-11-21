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

fn finished_at(at: Timestamp) -> Task {
    Task {
        current_state: "failed".to_owned(),
        finished_at: Some(stamp::rfc3339(at)),
        ..Task::default()
    }
}

/// A failure inside the window counts, one before it does not, and one with no finish time never
/// does.
/// Go: `TestRecent_KeepsOnlyTheWindow`
#[test]
fn recent_keeps_only_the_window() {
    let now = Timestamp::from_second(1_780_000_000).expect("a timestamp");
    let minute = SignedDuration::from_mins(1);
    let tasks = [
        finished_at(now.checked_sub(minute).expect("a timestamp")),
        finished_at(now.checked_sub(WINDOW + minute).expect("a timestamp")),
        Task {
            current_state: "failed".to_owned(),
            ..Task::default()
        },
    ];
    let recent = recent(&tasks, now);
    assert_eq!(recent.len(), 1, "{recent:?}");
    assert_eq!(recent[0].finished_at, tasks[0].finished_at);
}

/// Go: `TestIsFailure`
#[test]
fn is_failure_states() {
    for (state, want) in [
        ("failed", true),
        ("rejected", true),
        ("complete", false),
        ("shutdown", false),
        ("running", false),
    ] {
        let task = Task {
            current_state: state.to_owned(),
            ..Task::default()
        };
        assert_eq!(is_failure(&task), want, "{state}");
    }
}
