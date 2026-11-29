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

//! Every route of `buildRouter`, in its order, each in its group.

use http::Method;

use super::{Action, Group, Handler, Image, Live, Methods, Route, TableOptions};
use crate::auth::identity::Role;

/// The API mount.
pub const API_PREFIX: &str = "/api";

/// Where the Prometheus endpoint mounts when `metrics.prometheus.path` is empty
/// (`defaultMetricsPath`).
pub(super) const DEFAULT_METRICS_PATH: &str = "/metrics";

/// The variable that mounts `POST /api/_debug/audit` when it is exactly `true`
/// (`debugEndpointsEnvVar`). It is not configuration (difference 13 lists it as a known
/// non-config variable): only a test harness sets it.
pub const DEBUG_ENDPOINTS_ENV: &str = "RUNHOLD_DEBUG_ENDPOINTS";

use Group::{Admin, Protected, Public, Ticket};

fn route(method: Method, pattern: &str, group: Group, handler: Handler) -> Route {
    Route::new(Methods::One(method), pattern, group, handler)
}

fn get(pattern: &str, group: Group, handler: Handler) -> Route {
    route(Method::GET, pattern, group, handler)
}

fn post(pattern: &str, group: Group, handler: Handler) -> Route {
    route(Method::POST, pattern, group, handler)
}

fn delete(pattern: &str, group: Group, handler: Handler) -> Route {
    route(Method::DELETE, pattern, group, handler)
}

/// The protected group's [`Live`] routes, in `buildRouter`'s order.
fn live_routes() -> [Route; 15] {
    [
        get(
            "/api/containers/{id}/inspect",
            Protected,
            Handler::Live(Live::ContainersInspect),
        ),
        get(
            "/api/containers/{id}/health",
            Protected,
            Handler::Live(Live::ContainersHealth),
        ),
        get(
            "/api/services/{id}/inspect",
            Protected,
            Handler::Live(Live::ServicesInspect),
        ),
        get(
            "/api/nodes/{id}/inspect",
            Protected,
            Handler::Live(Live::NodesInspect),
        ),
        get(
            "/api/networks/{id}/inspect",
            Protected,
            Handler::Live(Live::NetworksInspect),
        ),
        get(
            "/api/volumes/{name}/inspect",
            Protected,
            Handler::Live(Live::VolumesInspect),
        ),
        get(
            "/api/configs/{id}/inspect",
            Protected,
            Handler::Live(Live::ConfigsInspect),
        ),
        get(
            "/api/secrets/{id}/inspect",
            Protected,
            Handler::Live(Live::SecretsInspect),
        ),
        get(
            "/api/containers/{id}/stats",
            Protected,
            Handler::Live(Live::ContainersStats),
        ),
        get(
            "/api/services/{id}/stats",
            Protected,
            Handler::Live(Live::ServicesStats),
        ),
        post(
            "/api/containers/{id}/logs",
            Protected,
            Handler::Live(Live::ContainersLogs),
        ),
        post(
            "/api/services/{id}/logs",
            Protected,
            Handler::Live(Live::ServicesLogs),
        ),
        post(
            "/api/agents/{agentId}/logs",
            Protected,
            Handler::Live(Live::AgentsLogs),
        ),
        delete(
            "/api/streams/{streamId}",
            Protected,
            Handler::Live(Live::StreamsStop),
        ),
        post(
            "/api/streams/{streamId}/keepalive",
            Protected,
            Handler::Live(Live::StreamsKeepalive),
        ),
    ]
}

/// The routes `options` mount, in `buildRouter`'s order: the probes and `/metrics`, the public
/// API, the two ticket routes, the protected group, its admin group, and the SPA catch-all.
#[must_use]
pub fn route_table(options: &TableOptions) -> Vec<Route> {
    let mut table = vec![
        get("/healthz", Public, Handler::Healthz),
        get("/readyz", Public, Handler::Readyz),
    ];
    if let Some(path) = &options.metrics_path {
        table.push(get(path, Public, Handler::Metrics));
    }
    table.extend([
        post("/api/agents/enroll", Public, Handler::AgentsEnroll),
        get("/api/agents/connect", Public, Handler::AgentsConnect),
        get(
            "/api/stream/events",
            Ticket(Role::Viewer),
            Handler::StreamEvents,
        ),
        get(
            "/api/stream/terminal",
            Ticket(Role::Admin),
            Handler::TerminalStream,
        ),
        get("/api/me", Protected, Handler::Me),
        get(
            "/api/controller/status",
            Protected,
            Handler::ControllerStatus,
        ),
    ]);
    if options.debug_endpoints {
        table.push(post("/api/_debug/audit", Protected, Handler::DebugAudit));
    }
    table.extend([
        get("/api/agents", Protected, Handler::AgentsList),
        get("/api/nodes", Protected, Handler::NodesList),
        get("/api/nodes/{id}", Protected, Handler::NodesGet),
        get("/api/services", Protected, Handler::ServicesList),
        get("/api/services/{id}", Protected, Handler::ServicesGet),
        get("/api/tasks", Protected, Handler::TasksList),
        get("/api/tasks/{id}", Protected, Handler::TasksGet),
        get("/api/containers", Protected, Handler::ContainersList),
        get("/api/containers/{id}", Protected, Handler::ContainersGet),
        get("/api/workloads", Protected, Handler::WorkloadsList),
        get("/api/workloads/{id}", Protected, Handler::WorkloadsGet),
        get("/api/networks", Protected, Handler::NetworksList),
        get("/api/networks/{id}", Protected, Handler::NetworksGet),
        get("/api/volumes", Protected, Handler::VolumesList),
        get("/api/volumes/{name}", Protected, Handler::VolumesGet),
        get("/api/configs", Protected, Handler::ConfigsList),
        get("/api/configs/{id}", Protected, Handler::ConfigsGet),
        get("/api/secrets", Protected, Handler::SecretsList),
        get("/api/secrets/{id}", Protected, Handler::SecretsGet),
    ]);
    table.extend(live_routes());
    table.extend([
        post("/api/stream/tickets", Protected, Handler::StreamTickets),
        get("/api/audit", Protected, Handler::AuditList),
        get("/api/audit/export", Protected, Handler::AuditExport),
        get("/api/audit/{operationId}", Protected, Handler::AuditGet),
        get("/api/images", Protected, Handler::Image(Image::List)),
        get(
            "/api/images/*",
            Protected,
            Handler::Image(Image::GetOrHistory),
        ),
        get(
            "/api/images/{imageRef}/refresh-history",
            Protected,
            Handler::Image(Image::RefreshHistory),
        ),
        get(
            "/api/services/{id}/refresh-history",
            Protected,
            Handler::Image(Image::ServiceRefreshHistory),
        ),
        get(
            "/api/services/{id}/timeline",
            Protected,
            Handler::ServicesTimeline,
        ),
        get(
            "/api/images/refresh-history/failed",
            Protected,
            Handler::Image(Image::RefreshHistoryFailed),
        ),
        get("/api/quarantines", Protected, Handler::QuarantinesList),
        get("/api/problems", Protected, Handler::ProblemsList),
        get("/api/jobs", Protected, Handler::JobsList),
        get(
            "/api/maintenance/runs",
            Protected,
            Handler::MaintenanceRunsList,
        ),
        get(
            "/api/maintenance/runs/{runId}",
            Protected,
            Handler::MaintenanceRunsGet,
        ),
        get("/api/server/info", Admin, Handler::ServerInfo),
        post(
            "/api/services/{id}/restart",
            Admin,
            Handler::Action(Action::ServicesRestart),
        ),
        post(
            "/api/services/{id}/refresh-digest",
            Admin,
            Handler::Action(Action::ServicesRefreshDigest),
        ),
        post(
            "/api/workloads/{id}/refresh-digest",
            Admin,
            Handler::Action(Action::WorkloadsRefreshDigest),
        ),
        delete(
            "/api/services/{id}",
            Admin,
            Handler::Action(Action::ServicesRemove),
        ),
        post(
            "/api/quarantines/{targetType}/{targetId}/acknowledge",
            Admin,
            Handler::QuarantinesAcknowledge,
        ),
        post(
            "/api/containers/{id}/restart",
            Admin,
            Handler::Action(Action::ContainersRestart),
        ),
        post(
            "/api/containers/{id}/stop",
            Admin,
            Handler::Action(Action::ContainersStop),
        ),
        delete(
            "/api/containers/{id}",
            Admin,
            Handler::Action(Action::ContainersRemove),
        ),
        delete(
            "/api/networks/{id}",
            Admin,
            Handler::Action(Action::NetworksRemove),
        ),
        delete(
            "/api/volumes/{name}",
            Admin,
            Handler::Action(Action::VolumesRemove),
        ),
        delete(
            "/api/configs/{id}",
            Admin,
            Handler::Action(Action::ConfigsRemove),
        ),
        delete(
            "/api/secrets/{id}",
            Admin,
            Handler::Action(Action::SecretsRemove),
        ),
        post("/api/images/check", Admin, Handler::Image(Image::Check)),
        post(
            "/api/services/{id}/check",
            Admin,
            Handler::Image(Image::ServiceCheck),
        ),
        post("/api/agents/{agentId}/revoke", Admin, Handler::AgentsRevoke),
        post("/api/jobs/{jobName}/run", Admin, Handler::JobsRun),
        post(
            "/api/nodes/{id}/prune/plan",
            Admin,
            Handler::Action(Action::NodesPrunePlan),
        ),
        post("/api/nodes/{id}/prune", Admin, Handler::NodesPrune),
        get("/api/terminal/sessions", Admin, Handler::TerminalSessions),
        delete(
            "/api/terminal/sessions/{sessionId}",
            Admin,
            Handler::TerminalEnd,
        ),
        // The SPA fallback, after every /api route.
        Route::new(Methods::Any, "/*", Public, Handler::Spa),
    ]);
    table
}
