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

//! A matched route: its group's checks in Go's order, then its handler.

use axum::body::Body;
use http::Request;
use http::request::Parts;
use service_kit::http::Peer;

use super::{Action, Group, Handler, Image, Live, Route};
use crate::api::Services;
use crate::api::common::{Mutation, Response};
use crate::auth::identity::{Identity, Role};
use crate::http::auth::{self, Authenticator};
use crate::http::{Rejection, meta};

/// Runs `route` for `request`: the group's checks, then the handler.
///
/// The checks read the request's head only: the body is not `Sync`, so it is held apart.
pub(super) async fn run(
    route: &Route,
    checks: &Authenticator,
    services: &Services,
    request: Request<Body>,
) -> Response {
    let (head, body) = request.into_parts();
    let identity = match admit(route, checks, services, &head).await {
        Ok(identity) => identity,
        Err(refused) => return refused.into_response(),
    };
    match route.handler {
        Handler::Healthz => meta::healthz(),
        Handler::Readyz => meta::readyz(&services.auditor),
        Handler::Metrics => meta::metrics(&services.metrics),
        Handler::Me => meta::me(identity.as_ref()),
        Handler::ControllerStatus => services.controller_status.status().await,
        Handler::ServerInfo => meta::server_info(&services.server_info),
        Handler::AgentsEnroll => {
            services
                .agents
                .enroll(Request::from_parts(head, body))
                .await
        }
        Handler::AgentsConnect => {
            services
                .hub
                .connect(&mut Request::from_parts(head, body))
                .await
        }
        Handler::StreamEvents => services
            .events
            .connect(&mut Request::from_parts(head, body)),
        Handler::AgentsList => services.agents.list().await,
        Handler::NodesList => services.nodes.list().await,
        Handler::NodesGet => services.nodes.get(first_param(route, &head)).await,
        Handler::ServicesList => services.services.list(head.uri.query()).await,
        Handler::ServicesGet => services.services.get(first_param(route, &head)).await,
        Handler::ServicesTimeline => {
            services
                .services
                .timeline(first_param(route, &head), head.uri.query())
                .await
        }
        Handler::WorkloadsList => services.workloads.list(head.uri.query()).await,
        Handler::WorkloadsGet => services.workloads.get(first_param(route, &head)).await,
        Handler::ContainersList => services.containers.list(head.uri.query()).await,
        Handler::ContainersGet => services.containers.get(first_param(route, &head)).await,
        Handler::Image(image) => run_image(image, route, services, head, body).await,
        Handler::Live(live) => {
            let id = first_param(route, &head);
            run_live(live, services, id, head.uri.query(), body).await
        }
        Handler::Action(action) => {
            let mutation = Mutation::of(identity.as_ref(), &head.headers, head.uri.query());
            let id = first_param(route, &head);
            run_action(action, services, mutation, id, head.uri.query()).await
        }
        Handler::NetworksList => services.networks.list(head.uri.query()).await,
        Handler::NetworksGet => services.networks.get(first_param(route, &head)).await,
        Handler::VolumesList => services.volumes.list(head.uri.query()).await,
        Handler::VolumesGet => {
            services
                .volumes
                .get(first_param(route, &head), head.uri.query())
                .await
        }
        Handler::ConfigsList => services.configs.list(head.uri.query()).await,
        Handler::ConfigsGet => services.configs.get(first_param(route, &head)).await,
        Handler::SecretsList => services.secrets.list(head.uri.query()).await,
        Handler::SecretsGet => services.secrets.get(first_param(route, &head)).await,
        Handler::TasksList => services.tasks.list(head.uri.query()).await,
        Handler::TasksGet => services.tasks.get(first_param(route, &head)).await,
        Handler::StreamTickets => services.tickets.issue(identity.as_ref(), body).await,
        Handler::AgentsRevoke => {
            let agent_id = first_param(route, &head);
            services.revoke.revoke(identity.as_ref(), agent_id).await
        }
        Handler::AuditList => services.audit.list(head.uri.query()).await,
        Handler::AuditExport => services.audit.export(head.uri.query()).await,
        Handler::AuditGet => services.audit.get(first_param(route, &head)).await,
        Handler::QuarantinesList => services.quarantines.list().await,
        Handler::ProblemsList => services.problems.list().await,
        Handler::QuarantinesAcknowledge => {
            acknowledge_quarantine(route, services, identity.as_ref(), &head).await
        }
        Handler::JobsList => services.jobs.list().await,
        Handler::JobsRun => run_job(route, services, identity.as_ref(), &head, body).await,
        Handler::NodesPrune => prune_node(route, services, identity.as_ref(), &head, body).await,
        Handler::MaintenanceRunsList => services.jobs.list_runs(head.uri.query()).await,
        Handler::MaintenanceRunsGet => services.jobs.get_run(first_param(route, &head)).await,
        Handler::TerminalStream => services
            .terminal
            .connect(identity.as_ref(), &mut Request::from_parts(head, body)),
        Handler::TerminalSessions => services.terminal.list().await,
        Handler::TerminalEnd => {
            let session_id = first_param(route, &head);
            services.terminal.end(identity.as_ref(), session_id).await
        }
        Handler::DebugAudit => meta::debug_audit(&services.auditor, services.clock.now()).await,
        Handler::Spa => services.spa.serve(&head),
    }
}

/// A quarantine acknowledged, by its target's type and ID.
async fn acknowledge_quarantine(
    route: &Route,
    services: &Services,
    identity: Option<&Identity>,
    head: &Parts,
) -> Response {
    let params = route.params(head.uri.path());
    let target_type = params.first().copied().unwrap_or_default();
    let target_id = params.get(1).copied().unwrap_or_default();
    services
        .quarantines
        .acknowledge(identity, target_type, target_id)
        .await
}

/// A node pruned now, its override read from the body, the header or the query.
async fn prune_node(
    route: &Route,
    services: &Services,
    identity: Option<&Identity>,
    head: &Parts,
    body: Body,
) -> Response {
    let node_id = first_param(route, head);
    services
        .nodes
        .prune(identity, node_id, &head.headers, head.uri.query(), body)
        .await
}

/// A manual job run.
async fn run_job(
    route: &Route,
    services: &Services,
    identity: Option<&Identity>,
    head: &Parts,
    body: Body,
) -> Response {
    let job_name = first_param(route, head);
    services
        .jobs
        .run(identity, job_name, &head.headers, head.uri.query(), body)
        .await
}

/// An image route.
async fn run_image(
    image: Image,
    route: &Route,
    services: &Services,
    head: Parts,
    body: Body,
) -> Response {
    let images = &services.images;
    match image {
        Image::List => images.list(head.uri.query()).await,
        Image::GetOrHistory => images.get_or_history(route.wildcard(head.uri.path())).await,
        Image::RefreshHistory => {
            images
                .refresh_history_by_param(first_param(route, &head))
                .await
        }
        Image::RefreshHistoryFailed => images.refresh_history_failed().await,
        Image::ServiceRefreshHistory => {
            services
                .services
                .refresh_history(first_param(route, &head))
                .await
        }
        Image::Check => images.check_all(&head.headers, body).await,
        Image::ServiceCheck => images.check_service(first_param(route, &head)).await,
    }
}

/// Runs the [`Live`] route `live` on `id`, its first path parameter.
async fn run_live(
    live: Live,
    services: &Services,
    id: &str,
    query: Option<&str>,
    body: Body,
) -> Response {
    match live {
        Live::ContainersInspect => services.containers.inspect(id).await,
        Live::ContainersHealth => services.containers.health(id).await,
        Live::ServicesInspect => services.services.inspect(id).await,
        Live::NodesInspect => services.nodes.inspect(id).await,
        Live::NetworksInspect => services.networks.inspect(id).await,
        Live::VolumesInspect => services.volumes.inspect(id, query).await,
        Live::ConfigsInspect => services.configs.inspect(id).await,
        Live::SecretsInspect => services.secrets.inspect(id).await,
        Live::ContainersStats => services.containers.stats(id).await,
        Live::ServicesStats => services.services.stats(id).await,
        Live::ContainersLogs => services.logs.start_container(id, body).await,
        Live::ServicesLogs => services.logs.start_service(id, body).await,
        Live::AgentsLogs => services.logs.start_agent(id, body).await,
        Live::StreamsStop => services.logs.stop(id),
        Live::StreamsKeepalive => services.logs.renew(id),
    }
}

/// Runs the [`Action`] `action` on `id`, its first path parameter.
async fn run_action(
    action: Action,
    services: &Services,
    mutation: Mutation<'_>,
    id: &str,
    query: Option<&str>,
) -> Response {
    match action {
        Action::ServicesRestart => services.services.restart(mutation, id).await,
        Action::ServicesRemove => services.services.remove(mutation, id).await,
        Action::ContainersRestart => services.containers.restart(mutation, id).await,
        Action::ContainersStop => services.containers.stop(mutation, id).await,
        Action::ContainersRemove => services.containers.remove(mutation, id).await,
        Action::NetworksRemove => services.networks.remove(mutation, id).await,
        Action::VolumesRemove => services.volumes.remove(mutation, id, query).await,
        Action::ConfigsRemove => services.configs.remove(mutation, id).await,
        Action::SecretsRemove => services.secrets.remove(mutation, id).await,
        Action::ServicesRefreshDigest => services.services.refresh_digest(mutation, id).await,
        Action::WorkloadsRefreshDigest => {
            services
                .workloads
                .refresh_digest(mutation.identity, id)
                .await
        }
        Action::NodesPrunePlan => services.nodes.prune_plan(mutation.identity, id).await,
    }
}

/// The first path parameter of `route` in `request`'s path, empty when it has none.
fn first_param<'path>(route: &Route, request: &'path Parts) -> &'path str {
    route
        .params(request.uri.path())
        .first()
        .copied()
        .unwrap_or_default()
}

/// The group's checks: none, the ticket then the role, or the mode's check then the CSRF rule
/// (then the admin role).
async fn admit(
    route: &Route,
    checks: &Authenticator,
    services: &Services,
    request: &Parts,
) -> Result<Option<Identity>, Rejection> {
    let group = route.group;
    match group {
        Group::Public => Ok(None),
        Group::Ticket(role) => {
            let target = auth::ticket_target(&route.pattern, request.uri.query());
            let identity = auth::redeem_ticket(
                &request.method,
                &request.headers,
                request.uri.query(),
                &target,
                &services.tickets_store,
            )?;
            auth::require_role(Some(&identity), role)?;
            Ok(Some(identity))
        }
        Group::Protected | Group::Admin => {
            let view = crate::auth::Request {
                method: &request.method,
                path: request.uri.path(),
                peer: request.extensions.get::<Peer>().map(|peer| peer.0),
                headers: &request.headers,
            };
            let identity = checks.authenticate(&view).await?;
            auth::require_csrf_header(&request.method, &request.headers, &identity)?;
            if group == Group::Admin {
                auth::require_role(Some(&identity), Role::Admin)?;
            }
            Ok(Some(identity))
        }
    }
}
