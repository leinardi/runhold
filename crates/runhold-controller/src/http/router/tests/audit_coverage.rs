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

//! Every mutating route is audited (`internal/server/audit_coverage_test.go`'s
//! `TestMutatingSpecRoutesAreCovered`), and the audit vocabulary matches the contract
//! (`openapi_audit_action_test.go`).
//!
//! Go drives each covered route through a live server and asserts its row. Here a covered route
//! names the test that does that for its handler, and every other mutating route is either
//! exempt, for Go's reasons, or still pending: the phase that ports it moves it to the covered
//! list with its test (`TestMutatingRoutesProduceAuditEvents`'s rows arrive with their routes).

use std::collections::BTreeSet;

use super::*;
use crate::api::agents::revoke::ACTION_AGENT_REVOKE;
use crate::api::quarantines::ACTION_QUARANTINE_ACKNOWLEDGE;
use crate::audit::ACTIONS;

/// The mutating routes that record nothing (`auditExemptSpecRoutes`), with Go's reasons: a
/// read-only stream and its bookkeeping, a ticket that changes nothing until its upgrade, an
/// image check that only queries a registry, and enrollment.
const EXEMPT: &[&str] = &[
    "POST /api/agents/enroll",
    "POST /api/containers/{containerId}/logs",
    "POST /api/services/{serviceId}/logs",
    "POST /api/agents/{agentId}/logs",
    "DELETE /api/streams/{streamId}",
    "POST /api/streams/{streamId}/keepalive",
    "POST /api/stream/tickets",
    "POST /api/images/check",
    "POST /api/services/{serviceId}/check",
];

/// The ported mutating routes, each with its audited action and the test asserting its row. The
/// test is named by its path, not by text, so renaming or deleting it breaks this build
/// (`#[tokio::test]` leaves a plain `fn()` behind).
const COVERED: &[(&str, &str, fn())] = &[
    (
        "POST /api/agents/{agentId}/revoke",
        ACTION_AGENT_REVOKE,
        crate::api::agents::revoke::tests::revoke_withdraws_the_credential_and_records_it,
    ),
    (
        "POST /api/quarantines/{targetType}/{targetId}/acknowledge",
        ACTION_QUARANTINE_ACKNOWLEDGE,
        crate::api::quarantines::tests::acknowledge_through_the_router_records_the_clearing,
    ),
    (
        "DELETE /api/terminal/sessions/{sessionId}",
        "terminal.end_requested",
        crate::api::terminal::tests::end_session_records_the_request_and_ends,
    ),
    (
        "POST /api/jobs/{jobName}/run",
        "job.run",
        crate::api::jobs::tests::a_triggered_run_is_audited,
    ),
    (
        "POST /api/services/{serviceId}/refresh-digest",
        "service.image_digest_refresh",
        super::audit_rows::maintenance::the_maintenance_actions_produce_their_audit_rows,
    ),
    (
        "POST /api/nodes/{nodeId}/prune/plan",
        "node.prune",
        super::audit_rows::maintenance::the_maintenance_actions_produce_their_audit_rows,
    ),
    (
        "POST /api/nodes/{nodeId}/prune",
        "job.run",
        super::audit_rows::maintenance::the_maintenance_actions_produce_their_audit_rows,
    ),
    (
        "POST /api/workloads/{workloadId}/refresh-digest",
        "compose.image_digest_refresh",
        super::audit_rows::maintenance::the_maintenance_actions_produce_their_audit_rows,
    ),
    (
        "POST /api/containers/{containerId}/restart",
        "container.restart",
        super::audit_rows::the_workload_actions_produce_their_audit_rows,
    ),
    (
        "POST /api/containers/{containerId}/stop",
        "container.stop",
        super::audit_rows::the_workload_actions_produce_their_audit_rows,
    ),
    (
        "DELETE /api/containers/{containerId}",
        "container.remove",
        super::audit_rows::the_workload_actions_produce_their_audit_rows,
    ),
    (
        "POST /api/services/{serviceId}/restart",
        "service.restart",
        super::audit_rows::the_workload_actions_produce_their_audit_rows,
    ),
    (
        "DELETE /api/services/{serviceId}",
        "service.remove",
        super::audit_rows::the_workload_actions_produce_their_audit_rows,
    ),
    (
        "DELETE /api/networks/{networkId}",
        "network.remove",
        super::audit_rows::the_resource_removals_produce_their_audit_rows,
    ),
    (
        "DELETE /api/volumes/{volumeName}",
        "volume.remove",
        super::audit_rows::the_resource_removals_produce_their_audit_rows,
    ),
    (
        "DELETE /api/configs/{configId}",
        "config.remove",
        super::audit_rows::the_resource_removals_produce_their_audit_rows,
    ),
    (
        "DELETE /api/secrets/{secretId}",
        "secret.remove",
        super::audit_rows::the_resource_removals_produce_their_audit_rows,
    ),
];

/// `METHOD /path` of the contract as the parity key writes it.
fn spec_key(route: &str) -> String {
    let (method, path) = route.split_once(' ').expect("METHOD path");
    key(method, path)
}

/// Go: `TestMutatingSpecRoutesAreCovered`
#[test]
fn the_mutating_spec_routes_are_covered() {
    let spec = openapi();
    let table = route_table(&spec_options());
    let exempt: BTreeSet<String> = EXEMPT.iter().map(|route| spec_key(route)).collect();
    let covered: BTreeSet<String> = COVERED
        .iter()
        .map(|(route, _, _)| spec_key(route))
        .collect();
    let handler_of = |wanted: &str| {
        table
            .iter()
            .find(|route| match &route.methods {
                Methods::One(method) => key(method.as_str(), &route.pattern) == wanted,
                Methods::Any => false,
            })
            .map(|route| route.handler)
    };
    let mut missing = Vec::new();
    for route in documented(&spec) {
        let method = route.split(' ').next().unwrap_or_default();
        if ["GET", "HEAD", "OPTIONS"].contains(&method) || exempt.contains(&route) {
            continue;
        }
        match handler_of(&route) {
            Some(Handler::Pending(_)) => assert!(
                !covered.contains(&route),
                "{route} is listed as covered but still pending"
            ),
            Some(_) if covered.contains(&route) => {}
            _ => missing.push(route),
        }
    }
    assert!(
        missing.is_empty(),
        "mutating spec routes without audit coverage (add to COVERED with the test asserting \
         the row, or to EXEMPT): {missing:?}"
    );
}

/// Go: `TestOpenAPIAuditActionParity`
#[test]
fn the_audit_actions_are_the_contract_s() {
    let spec = openapi();
    let in_spec: BTreeSet<&str> = spec["components"]["schemas"]["AuditAction"]["enum"]
        .as_array()
        .expect("components.schemas.AuditAction.enum")
        .iter()
        .map(|value| value.as_str().expect("a string action"))
        .collect();
    let in_rust: BTreeSet<&str> = ACTIONS.iter().copied().collect();
    assert_eq!(
        in_rust.len(),
        ACTIONS.len(),
        "an action is listed twice in ACTIONS"
    );
    assert_eq!(in_rust, in_spec, "ACTIONS against the OpenAPI enum");
}

/// Go: `TestAuditActionsCoverWhatIsRecorded`
#[test]
fn the_audit_actions_cover_what_is_recorded() {
    // Go's list of the actions written outside the coverage table; the ones this port records
    // so far come from their constants, the rest by name until their phase ports them.
    let named = [
        ACTION_AGENT_REVOKE,
        "quarantine.acknowledge",
        "prune.protect_override",
        "service.image_digest_refresh",
        "compose.image_digest_refresh",
        "node.prune",
        "job.run",
        "job.dry_run",
        "job.skip",
        "refresh.skipped",
        "terminal.start",
        "terminal.attach",
        "terminal.detach",
        "terminal.end_requested",
        "terminal.end",
    ];
    let recorded = named
        .iter()
        .copied()
        .chain(COVERED.iter().map(|(_, action, _)| *action));
    for action in recorded {
        assert!(
            ACTIONS.contains(&action),
            "recorded audit action {action:?} is missing from ACTIONS"
        );
    }
}
