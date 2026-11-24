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
 * Adapted from bitgauge/src/server/routes.rs at feaeac0f5634, originally GPL-3.0-or-later, Copyright (c) 2026 Roberto Leinardi.
 * Adapted from bitgauge/src/server/router.rs at feaeac0f5634, originally GPL-3.0-or-later, Copyright (c) 2026 Roberto Leinardi.
 */

//! The route table (`internal/server/router.go`'s `buildRouter`) and the router built from it.
//!
//! Every Go route is a row: its method, its pattern, its group and its handler. A row whose
//! handler a later phase of the port writes is [`Handler::Pending`]: it sits in its Go group, and
//! after the group's checks it answers 501 `not_implemented` (decision 5 of the M4 plan). The
//! table is the one source of the router and of the spec-parity test.
//!
//! The routing is chi's, decided over the table rather than by axum's matcher, which picks one
//! pattern per path: chi tries the patterns that match a path in priority order (static, then a
//! `{param}`, then a trailing `*`, segment by segment) and takes the first that has the method,
//! so `GET /api/images/check` reaches `/api/images/*` although `/api/images/check` is a `POST`
//! row; and a 405's `Allow` names every method any matching pattern has. axum supplies the
//! service the server runs and the body types.
//!
//! Two scopes, as Go's router has them: `/api` and everything under it, where an unknown path is
//! the JSON 404 and a known one asked with the wrong method the JSON 405, both `no-store`; and the
//! rest, where `/healthz`, `/readyz` and `/metrics` answer `GET` and the SPA catch-all answers
//! every other request. A method chi does not know (`PROPFIND`) is chi's bare 405 in both.

use std::cmp::Ordering;
use std::fmt;
use std::sync::Arc;

use axum::body::Body;
use http::{HeaderValue, Method, Request, StatusCode};

use super::auth::Authenticator;
use super::middleware;
use crate::api::Services;
use crate::api::common::{self, Response};
use crate::auth::identity::Role;
use crate::config::ControllerConfig;

mod dispatch;
mod table;

#[cfg(test)]
pub(crate) mod tests;

pub use table::{API_PREFIX, DEBUG_ENDPOINTS_ENV, route_table};

/// The phase of the port that implements a pending route.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash, PartialOrd, Ord)]
pub enum Phase {
    /// M5: every route M4 does not port.
    M5,
}

impl fmt::Display for Phase {
    fn fmt(&self, formatter: &mut fmt::Formatter<'_>) -> fmt::Result {
        formatter.write_str(match self {
            Self::M5 => "M5",
        })
    }
}

/// What answers a route once its group's checks pass.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash)]
pub enum Handler {
    /// `GET /healthz`.
    Healthz,
    /// `GET /readyz`.
    Readyz,
    /// `GET /api/me`.
    Me,
    /// `GET /api/controller/status`.
    ControllerStatus,
    /// `GET /api/server/info`.
    ServerInfo,
    /// `POST /api/agents/enroll`.
    AgentsEnroll,
    /// `GET /api/agents/connect`: the agent hub's socket.
    AgentsConnect,
    /// `GET /api/stream/events`: the browser's event stream.
    StreamEvents,
    /// `GET /api/agents`.
    AgentsList,
    /// `GET /api/nodes`.
    NodesList,
    /// `GET /api/nodes/{id}`.
    NodesGet,
    /// `GET /api/services`.
    ServicesList,
    /// `GET /api/services/{id}`.
    ServicesGet,
    /// `GET /api/services/{id}/timeline`.
    ServicesTimeline,
    /// `GET /api/workloads`.
    WorkloadsList,
    /// `GET /api/workloads/{id}`.
    WorkloadsGet,
    /// `GET /api/containers`.
    ContainersList,
    /// `GET /api/containers/{id}`.
    ContainersGet,
    /// An image route: the tracked images, their refresh history and the checks.
    Image(Image),
    /// A route that reaches an agent at request time.
    Live(Live),
    /// An admin's runtime action on one object, dispatched to an agent and audited.
    Action(Action),
    /// `GET /api/networks`.
    NetworksList,
    /// `GET /api/networks/{id}`.
    NetworksGet,
    /// `GET /api/volumes`.
    VolumesList,
    /// `GET /api/volumes/{name}`.
    VolumesGet,
    /// `GET /api/configs`.
    ConfigsList,
    /// `GET /api/configs/{id}`.
    ConfigsGet,
    /// `GET /api/secrets`.
    SecretsList,
    /// `GET /api/secrets/{id}`.
    SecretsGet,
    /// `GET /api/tasks`.
    TasksList,
    /// `GET /api/tasks/{id}`.
    TasksGet,
    /// `POST /api/stream/tickets`.
    StreamTickets,
    /// `POST /api/agents/{agentId}/revoke`.
    AgentsRevoke,
    /// `GET /api/audit`.
    AuditList,
    /// `GET /api/audit/export`.
    AuditExport,
    /// `GET /api/audit/{operationId}`.
    AuditGet,
    /// `GET /api/quarantines`.
    QuarantinesList,
    /// `GET /api/problems`.
    ProblemsList,
    /// `POST /api/quarantines/{targetType}/{targetId}/acknowledge`.
    QuarantinesAcknowledge,
    /// `GET /api/jobs`.
    JobsList,
    /// `POST /api/jobs/{jobName}/run`.
    JobsRun,
    /// `POST /api/nodes/{id}/prune`: it reads a body, so it is no [`Action`].
    NodesPrune,
    /// `GET /api/maintenance/runs`.
    MaintenanceRunsList,
    /// `GET /api/maintenance/runs/{runId}`.
    MaintenanceRunsGet,
    /// `GET /api/stream/terminal`: the browser's terminal socket.
    TerminalStream,
    /// `GET /api/terminal/sessions`.
    TerminalSessions,
    /// `DELETE /api/terminal/sessions/{sessionId}`.
    TerminalEnd,
    /// `POST /api/_debug/audit`, mounted only with `RUNHOLD_DEBUG_ENDPOINTS=true`.
    DebugAudit,
    /// Not ported yet: 501 `not_implemented`.
    Pending(Phase),
}

/// An image route (`api/images`, and the two under `/api/services/{id}` it serves).
#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash)]
pub enum Image {
    /// `GET /api/images`.
    List,
    /// `GET /api/images/*`: an image's row, or its history.
    GetOrHistory,
    /// `GET /api/images/{imageRef}/refresh-history`.
    RefreshHistory,
    /// `GET /api/images/refresh-history/failed`.
    RefreshHistoryFailed,
    /// `GET /api/services/{id}/refresh-history`.
    ServiceRefreshHistory,
    /// `POST /api/images/check`.
    Check,
    /// `POST /api/services/{id}/check`.
    ServiceCheck,
}

/// The routes that reach an agent at request time rather than read the inventory: the inspects,
/// the live readings and the log streams.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash)]
pub enum Live {
    /// `GET /api/containers/{id}/inspect`.
    ContainersInspect,
    /// `GET /api/services/{id}/inspect`.
    ServicesInspect,
    /// `GET /api/nodes/{id}/inspect`.
    NodesInspect,
    /// `GET /api/networks/{id}/inspect`.
    NetworksInspect,
    /// `GET /api/volumes/{name}/inspect`.
    VolumesInspect,
    /// `GET /api/configs/{id}/inspect`.
    ConfigsInspect,
    /// `GET /api/secrets/{id}/inspect`.
    SecretsInspect,
    /// `GET /api/containers/{id}/stats`.
    ContainersStats,
    /// `GET /api/services/{id}/stats`.
    ServicesStats,
    /// `POST /api/containers/{id}/logs`.
    ContainersLogs,
    /// `POST /api/services/{id}/logs`.
    ServicesLogs,
    /// `POST /api/agents/{agentId}/logs`.
    AgentsLogs,
    /// `DELETE /api/streams/{streamId}`.
    StreamsStop,
    /// `POST /api/streams/{streamId}/keepalive`.
    StreamsKeepalive,
}

/// The admin's runtime actions: the restarts, the stop, the removals, the digest refreshes and
/// the prune preview. Each changes runtime state only, never what a service or stack declares.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash)]
pub enum Action {
    /// `POST /api/services/{id}/restart`.
    ServicesRestart,
    /// `DELETE /api/services/{id}`.
    ServicesRemove,
    /// `POST /api/containers/{id}/restart`.
    ContainersRestart,
    /// `POST /api/containers/{id}/stop`.
    ContainersStop,
    /// `DELETE /api/containers/{id}`.
    ContainersRemove,
    /// `DELETE /api/networks/{id}`.
    NetworksRemove,
    /// `DELETE /api/volumes/{name}`.
    VolumesRemove,
    /// `DELETE /api/configs/{id}`.
    ConfigsRemove,
    /// `DELETE /api/secrets/{id}`.
    SecretsRemove,
    /// `POST /api/services/{id}/refresh-digest`.
    ServicesRefreshDigest,
    /// `POST /api/workloads/{id}/refresh-digest`: a Compose workload's.
    WorkloadsRefreshDigest,
    /// `POST /api/nodes/{id}/prune/plan`.
    NodesPrunePlan,
}

/// The checks a route's group runs before its handler, as `buildRouter` groups them.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash)]
pub enum Group {
    /// No check: the health probes, `/metrics`, enrollment, the agent connect (which checks its
    /// own bearer) and the SPA.
    Public,
    /// A WebSocket upgrade redeeming a single-use ticket, then the role.
    Ticket(Role),
    /// The configured auth mode, then the CSRF header for an ambient credential.
    Protected,
    /// [`Group::Protected`], then the admin role.
    Admin,
}

/// The methods a route answers.
#[derive(Debug, Clone, PartialEq, Eq, Hash)]
pub enum Methods {
    /// One method.
    One(Method),
    /// Every method (chi's `Handle`): the SPA catch-all.
    Any,
}

impl Methods {
    fn allows(&self, method: &Method) -> bool {
        match self {
            Self::One(own) => own == method,
            Self::Any => true,
        }
    }
}

/// One segment of a pattern.
#[derive(Debug, Clone, PartialEq, Eq, Hash)]
enum Segment {
    Static(String),
    /// `{name}`: one segment; empty only when more of the path follows (chi's rule).
    Param,
    /// A trailing `*`: the rest of the path, possibly empty.
    Wildcard,
}

impl Segment {
    /// chi's priority: a static segment before a parameter before a wildcard.
    const fn rank(&self) -> u8 {
        match self {
            Self::Static(_) => 0,
            Self::Param => 1,
            Self::Wildcard => 2,
        }
    }
}

/// One row of the route table.
#[derive(Debug, Clone, PartialEq, Eq, Hash)]
pub struct Route {
    /// The method or methods.
    pub methods: Methods,
    /// The pattern, chi's syntax: `{param}` segments and a trailing `*`.
    pub pattern: String,
    /// The checks before the handler.
    pub group: Group,
    /// The handler.
    pub handler: Handler,
    segments: Vec<Segment>,
}

impl Route {
    fn new(methods: Methods, pattern: &str, group: Group, handler: Handler) -> Self {
        let segments = pattern
            .strip_prefix('/')
            .unwrap_or(pattern)
            .split('/')
            .map(|segment| match segment {
                "*" => Segment::Wildcard,
                param if param.starts_with('{') && param.ends_with('}') => Segment::Param,
                other => Segment::Static(other.to_owned()),
            })
            .collect();
        Self {
            methods,
            pattern: pattern.to_owned(),
            group,
            handler,
            segments,
        }
    }

    /// Whether the pattern matches `path` (chi's tree, without regard to the method).
    fn matches(&self, path: &str) -> bool {
        let Some(rest) = path.strip_prefix('/') else {
            return false;
        };
        let parts: Vec<&str> = rest.split('/').collect();
        for (index, segment) in self.segments.iter().enumerate() {
            let Some(part) = parts.get(index) else {
                return false;
            };
            match segment {
                Segment::Static(text) if text == part => {}
                Segment::Static(_) => return false,
                Segment::Param if part.is_empty() && index + 1 == parts.len() => return false,
                Segment::Param => {}
                Segment::Wildcard => return true,
            }
        }
        parts.len() == self.segments.len()
    }

    /// The values of the pattern's `{param}` segments in `path`, in order (chi's `URLParam`).
    /// A value is the segment as sent, still escaped, as chi's is whenever it routes on
    /// `URL.RawPath`; chi decodes only an escape Go's own escaping would write (a space, a
    /// non-ASCII character), which no generated ID holds, so an ID is looked up as in Go.
    fn params<'path>(&self, path: &'path str) -> Vec<&'path str> {
        let parts = path.strip_prefix('/').unwrap_or(path).split('/');
        self.segments
            .iter()
            .zip(parts)
            .filter(|(segment, _)| matches!(segment, Segment::Param))
            .map(|(_, part)| part)
            .collect()
    }

    /// The path's tail the pattern's trailing `*` matches, still escaped (chi's `URLParam("*")`);
    /// empty for a pattern without one.
    fn wildcard<'path>(&self, path: &'path str) -> &'path str {
        if self.segments.last() != Some(&Segment::Wildcard) {
            return "";
        }
        path.strip_prefix('/')
            .unwrap_or(path)
            .splitn(self.segments.len(), '/')
            .nth(self.segments.len() - 1)
            .unwrap_or_default()
    }

    /// chi's order between two patterns that can match the same path.
    fn priority(&self, other: &Self) -> Ordering {
        let ranks =
            |route: &Self| -> Vec<u8> { route.segments.iter().map(Segment::rank).collect() };
        ranks(self).cmp(&ranks(other))
    }
}

/// What the router reads of the configuration.
#[derive(Debug, Clone, Default, PartialEq, Eq)]
pub struct TableOptions {
    /// `RUNHOLD_DEBUG_ENDPOINTS=true`: `POST /api/_debug/audit` exists.
    pub debug_endpoints: bool,
    /// `metrics.prometheus.enabled`: the endpoint's path, `/metrics` when the configured one is
    /// empty; `None` when it is off.
    pub metrics_path: Option<String>,
}

impl TableOptions {
    /// The options of `config`, with the debug routes as the environment says.
    #[must_use]
    pub fn new(config: &ControllerConfig, debug_endpoints: bool) -> Self {
        let prometheus = &config.metrics.prometheus;
        Self {
            debug_endpoints,
            metrics_path: prometheus.enabled.then(|| {
                if prometheus.path.is_empty() {
                    table::DEFAULT_METRICS_PATH.to_owned()
                } else {
                    prometheus.path.clone()
                }
            }),
        }
    }
}

/// The routes of one scope, in chi's priority order.
#[derive(Debug, Clone)]
struct Scope {
    routes: Vec<Route>,
}

impl Scope {
    fn new(mut routes: Vec<Route>) -> Self {
        routes.sort_by(Route::priority);
        Self { routes }
    }

    /// The first route matching `path` that has `method`.
    fn find(&self, method: &Method, path: &str) -> Option<&Route> {
        self.routes
            .iter()
            .find(|route| route.methods.allows(method) && route.matches(path))
    }

    fn knows(&self, path: &str) -> bool {
        self.routes.iter().any(|route| route.matches(path))
    }
}

/// The router's state: the two scopes, the checks and the handlers' services.
#[derive(Debug)]
pub struct App {
    api: Scope,
    top: Scope,
    auth: Authenticator,
    services: Services,
}

impl App {
    /// The router over `table`, authenticating with `auth`, its handlers on `services`.
    #[must_use]
    pub fn new(table: Vec<Route>, auth: Authenticator, services: Services) -> Self {
        let (api, top): (Vec<Route>, Vec<Route>) = table
            .into_iter()
            .partition(|route| is_api_path(&route.pattern));
        Self {
            api: Scope::new(api),
            top: Scope::new(top),
            auth,
            services,
        }
    }

    /// The axum router that serves every request through this table.
    pub fn into_router(self) -> axum::Router {
        let app = Arc::new(self);
        axum::Router::new().fallback(move |request: Request<Body>| {
            let app = Arc::clone(&app);
            async move { middleware::outer(request, |request| app.dispatch(request)).await }
        })
    }

    /// One request below the outer middleware: the method check, the scope, `GET` for `HEAD`,
    /// the route, its group and its handler.
    async fn dispatch(&self, request: Request<Body>) -> Response {
        if !is_chi_method(request.method()) {
            return bare_method_not_allowed();
        }
        let path = request.uri().path().to_owned();
        let api = is_api_path(&path);
        let scope = if api { &self.api } else { &self.top };
        let mut response = self.route(scope, api, &path, request).await;
        if api {
            middleware::no_store(&mut response);
        }
        response
    }

    async fn route(
        &self,
        scope: &Scope,
        api: bool,
        path: &str,
        request: Request<Body>,
    ) -> Response {
        // chi's GetHead: HEAD runs the GET route unless a route takes HEAD itself (the SPA does).
        let method =
            if request.method() == Method::HEAD && scope.find(&Method::HEAD, path).is_none() {
                Method::GET
            } else {
                request.method().clone()
            };
        match scope.find(&method, path) {
            Some(route) => dispatch::run(route, &self.auth, &self.services, request).await,
            None if api && scope.knows(path) => method_not_allowed(scope, path),
            None => common::not_found(),
        }
    }
}

/// Whether `path` is under the `/api` mount (chi mounts `/api` and `/api/*`).
#[must_use]
pub fn is_api_path(path: &str) -> bool {
    path.strip_prefix(API_PREFIX)
        .is_some_and(|rest| rest.is_empty() || rest.starts_with('/'))
}

/// The methods chi routes; any other is refused before routing.
fn is_chi_method(method: &Method) -> bool {
    [
        Method::CONNECT,
        Method::DELETE,
        Method::GET,
        Method::HEAD,
        Method::OPTIONS,
        Method::PATCH,
        Method::POST,
        Method::PUT,
        Method::TRACE,
    ]
    .contains(method)
}

/// chi's own 405 for a method it does not know: no body, no `Allow`.
fn bare_method_not_allowed() -> Response {
    let mut response = Response::new(Body::empty());
    *response.status_mut() = StatusCode::METHOD_NOT_ALLOWED;
    response
}

/// The methods a 405's `Allow` is built from, in its order (`methodsToProbe`).
const PROBED: [Method; 6] = [
    Method::GET,
    Method::HEAD,
    Method::POST,
    Method::PUT,
    Method::PATCH,
    Method::DELETE,
];

/// The JSON 405 (`apiMethodNotAllowed`): `Allow` names every probed method some route of the
/// path has, `HEAD` wherever `GET` is.
fn method_not_allowed(scope: &Scope, path: &str) -> Response {
    let allowed: Vec<&str> = PROBED
        .iter()
        .filter(|method| {
            let probe = if **method == Method::HEAD {
                &Method::GET
            } else {
                *method
            };
            scope.find(probe, path).is_some()
        })
        .map(Method::as_str)
        .collect();
    let mut response = common::error(
        StatusCode::METHOD_NOT_ALLOWED,
        "method_not_allowed",
        "method not allowed for this resource",
    );
    if !allowed.is_empty()
        && let Ok(value) = HeaderValue::try_from(allowed.join(", "))
    {
        response.headers_mut().insert(http::header::ALLOW, value);
    }
    response
}
