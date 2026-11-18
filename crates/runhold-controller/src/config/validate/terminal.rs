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

//! Go's `validateTerminal`. A negative duration is refused rather than clamped: it reads as "no
//! limit" to an operator and would behave as "expire immediately" to a timer. Zero turns a bound
//! off. A counter must be positive, since zero would leave the terminal enabled with every start
//! refused (`terminal.enabled: false` says that), and a per-owner or per-agent cap above the
//! global one would be a dead setting.

use super::{Report, quoted};

pub(super) fn validate(report: &mut Report<'_>) {
    let terminal = &report.config().terminal;
    for (key, value, off) in [
        ("max_idle", terminal.max_idle, "the idle timeout"),
        (
            "max_session_lifetime",
            terminal.max_session_lifetime,
            "the lifetime cap",
        ),
    ] {
        if value.is_negative() {
            let message = format!("{}: must not be negative (0 disables {off})", quoted(value));
            report.push(&format!("terminal.{key}"), &[], message);
        }
    }

    // The shells only matter to a terminal that can start, so a disabled one need not keep a
    // valid list.
    if terminal.enabled {
        if terminal.default_shells.is_empty() {
            report.push(
                "terminal.default_shells",
                &["terminal.enabled", "terminal"],
                "must list at least one shell when terminal.enabled is true",
            );
        }
        for (index, shell) in terminal.default_shells.iter().enumerate() {
            if shell.trim().is_empty() {
                let path = format!("terminal.default_shells[{index}]");
                report.push(&path, &["terminal.default_shells"], "must not be empty");
            }
        }
    }

    let limits = [
        ("terminal.max_sessions", terminal.max_sessions),
        (
            "terminal.max_sessions_per_owner",
            terminal.max_sessions_per_owner,
        ),
        (
            "terminal.max_sessions_per_agent",
            terminal.max_sessions_per_agent,
        ),
    ];
    for (path, value) in limits {
        if value <= 0 {
            let message = format!(
                "{value}: must be greater than 0 (use terminal.enabled: false to disable terminals)"
            );
            report.push(path, &["terminal"], message);
        }
    }
    let global = terminal.max_sessions;
    if global > 0 && report.all_read(&["terminal.max_sessions"]) {
        for (path, value) in &limits[1..] {
            if *value > global {
                let message = format!("{value}: must not exceed terminal.max_sessions {global}");
                report.push(path, &[], message);
            }
        }
    }
}
