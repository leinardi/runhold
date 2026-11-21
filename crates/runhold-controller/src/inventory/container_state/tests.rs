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

/// Marks a row whose exit code no agent reported (`unknownExit`).
const UNKNOWN_EXIT: i64 = -1;

struct Case {
    name: &'static str,
    status: &'static str,
    exit: i64,
    oom: bool,
    engine_error: &'static str,
    task_state: &'static str,
    task_desired: &'static str,
    want: Reading,
}

const fn case(name: &'static str, status: &'static str, exit: i64, want: Reading) -> Case {
    Case {
        name,
        status,
        exit,
        oom: false,
        engine_error: "",
        task_state: "",
        task_desired: "",
        want,
    }
}

const fn task(mut base: Case, state: &'static str, desired: &'static str) -> Case {
    base.task_state = state;
    base.task_desired = desired;
    base
}

/// The rows of [`classify_cases`].
fn classify_table() -> Vec<Case> {
    let mut rows = vec![
        case("running", "running", UNKNOWN_EXIT, Reading::Running),
        case("restarting", "restarting", 1, Reading::Restarting),
        case("paused", "paused", UNKNOWN_EXIT, Reading::Paused),
        task(
            case("137 no OOM, task failed", "exited", 137, Reading::Failed),
            "failed",
            "shutdown",
        ),
        task(
            case(
                "137 no OOM, task replaced",
                "exited",
                137,
                Reading::Replaced,
            ),
            "shutdown",
            "shutdown",
        ),
        case("137 no OOM, no task", "exited", 137, Reading::Stopped),
        task(
            case("143 no OOM, task rejected", "exited", 143, Reading::Failed),
            "rejected",
            "shutdown",
        ),
        Case {
            oom: true,
            ..case("143 OOM, no task", "exited", 143, Reading::Failed)
        },
        task(
            case("2, task replaced", "exited", 2, Reading::Replaced),
            "shutdown",
            "shutdown",
        ),
        task(
            case("1, task failed", "exited", 1, Reading::Failed),
            "failed",
            "shutdown",
        ),
        task(
            case("0, task complete", "exited", 0, Reading::Complete),
            "complete",
            "complete",
        ),
        case("3, no task", "exited", 3, Reading::Failed),
        case("created, no error, 127", "created", 127, Reading::Failed),
        Case {
            engine_error: "exec: not found",
            ..case(
                "created, error, unknown",
                "created",
                UNKNOWN_EXIT,
                Reading::Failed,
            )
        },
    ];
    rows.extend(classify_table_rest());
    rows
}

/// The second half of [`classify_table`], split for the line limit.
fn classify_table_rest() -> Vec<Case> {
    vec![
        case("created, no error, 0", "created", 0, Reading::Pending),
        case(
            "created, no error, unknown",
            "created",
            UNKNOWN_EXIT,
            Reading::Pending,
        ),
        Case {
            engine_error: "driver failed",
            task_state: "complete",
            ..case("dead", "dead", 0, Reading::Failed)
        },
        Case {
            engine_error: "killed",
            ..case(
                "137 with an Engine error, no task",
                "exited",
                137,
                Reading::Failed,
            )
        },
        case(
            "exited, unknown code, no task",
            "exited",
            UNKNOWN_EXIT,
            Reading::Failed,
        ),
        Case {
            oom: true,
            ..case("0 OOM", "exited", 0, Reading::Failed)
        },
        task(
            case("0, task failed", "exited", 0, Reading::Failed),
            "failed",
            "shutdown",
        ),
        task(
            case(
                "143, desired shutdown, still running",
                "exited",
                143,
                Reading::Stopped,
            ),
            "running",
            "shutdown",
        ),
    ]
}

/// The one case table of the container-state model, which the console's reading mirrors row for
/// row.
/// Go: `TestClassify`
#[test]
fn classify_cases() {
    for case in classify_table() {
        let container = Container {
            status: case.status.to_owned(),
            exit_code: (case.exit != UNKNOWN_EXIT).then_some(case.exit),
            oom_killed: Some(i64::from(case.oom)),
            error: (!case.engine_error.is_empty()).then(|| case.engine_error.to_owned()),
            ..Container::default()
        };
        assert_eq!(
            classify(&container, case.task_state, case.task_desired),
            case.want,
            "{}",
            case.name
        );
    }
}

/// Docker keeps a stopped container's last health verdict, so only a live container is unhealthy.
/// Go: `TestUnhealthy`
#[test]
fn unhealthy_only_when_live() {
    for (status, health, want) in [
        ("running", "unhealthy", true),
        ("restarting", "unhealthy", true),
        ("exited", "unhealthy", false),
        ("running", "healthy", false),
        ("running", "", false),
    ] {
        let container = Container {
            status: status.to_owned(),
            health_status: (!health.is_empty()).then(|| health.to_owned()),
            ..Container::default()
        };
        assert_eq!(unhealthy(&container), want, "{status}/{health}");
    }
}
