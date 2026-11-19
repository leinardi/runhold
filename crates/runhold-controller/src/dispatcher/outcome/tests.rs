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

//! The Compose verdict against `composecli`'s determination table (`outcome.go`'s `terminal`
//! and `resolveTerminal`), whose audit column this port carries without the rest of the table.

use runhold_protocol::wire::ComposeRefreshResult;

use super::compose_audit_result;
use crate::audit::AuditResult;

fn verdict(determination: &str, exit_code: i64) -> AuditResult {
    compose_audit_result(&ComposeRefreshResult {
        determination: determination.to_owned(),
        exit_code,
        ..ComposeRefreshResult::default()
    })
    .0
}

/// Each determination's audit result, and the one override: unchanged after a failed command
/// is a failure.
#[test]
fn the_compose_verdict_is_the_determination_table_s() {
    for (determination, exit_code, want) in [
        ("refreshed", 0, AuditResult::Success),
        ("refreshed", 1, AuditResult::Success),
        ("unchanged", 0, AuditResult::Success),
        ("unchanged", 1, AuditResult::Failure),
        ("unchanged", -1, AuditResult::Failure),
        ("mixed", 0, AuditResult::Partial),
        ("unevaluated", 0, AuditResult::Indeterminate),
        ("unauthorized-change", 0, AuditResult::Indeterminate),
        ("unknown", 0, AuditResult::Indeterminate),
        ("refused", 0, AuditResult::Failure),
        ("something-newer", 0, AuditResult::Indeterminate),
        ("", 0, AuditResult::Indeterminate),
    ] {
        assert_eq!(
            verdict(determination, exit_code),
            want,
            "{determination:?} exit {exit_code}"
        );
    }
}

/// The detail is the refusal when the operation never ran, the cause otherwise.
#[test]
fn the_compose_detail_is_the_refusal_else_the_cause() {
    let refused = ComposeRefreshResult {
        determination: "refused".to_owned(),
        cause: "ignored".to_owned(),
        refusal: "compose_unavailable".to_owned(),
        ..ComposeRefreshResult::default()
    };
    assert_eq!(compose_audit_result(&refused).1, "compose_unavailable");
    let mixed = ComposeRefreshResult {
        determination: "mixed".to_owned(),
        cause: "node-unobservable".to_owned(),
        ..ComposeRefreshResult::default()
    };
    assert_eq!(compose_audit_result(&mixed).1, "node-unobservable");
}
