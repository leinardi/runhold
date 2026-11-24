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

//! The tables the projection reads, in one transaction, and the indexes built over them
//! (`projection.go`).

use std::collections::HashMap;
use std::fmt::Display;

use jiff::Timestamp;
use runhold_protocol::labels::Defaults;
use sqlx::SqlitePool;

use crate::compose_plan::{self, cap};
use crate::db::repo::agents::{self, Agent};
use crate::db::repo::audit_events::{self, AuditLastAction};
use crate::db::repo::compose_declarations;
use crate::db::repo::containers::{self, Container, ListFilter};
use crate::db::repo::image_checks::{self, ImageCheck};
use crate::db::repo::image_release_checks::{self, ImageReleaseCheck};
use crate::db::repo::nodes::{self, Node};
use crate::db::repo::services::{self, Service};
use crate::db::repo::tasks::{self, Task};
use crate::inventory::consumers::SessionSource;
use crate::inventory::consumers::compose_authority::{ComposeAuthority, Rows};

/// A Swarm task's desired state for a job, and the state a finished job task reaches.
pub(super) const TASK_STATE_COMPLETE: &str = "complete";

/// Every table the projection reads, taken together (`snapshot`).
#[derive(Debug, Default)]
pub struct Snapshot {
    pub(super) services: Vec<Service>,
    pub(super) tasks: Vec<Task>,
    pub(super) containers: Vec<Container>,
    pub(super) nodes: Vec<Node>,
    pub(super) image_checks: Vec<ImageCheck>,
    /// Read in the same transaction: the release badge and the update badge sit side by side.
    pub(super) release_checks: Vec<ImageReleaseCheck>,
    /// The declared Compose model and its coverage, for the orphan flag, which describes the same
    /// moment as the rest; its agents are the snapshot's.
    pub compose_rows: Rows,
    /// The newest audit event per target, for the Last action sort.
    pub(super) last_actions: Vec<AuditLastAction>,
}

/// Why the snapshot could not be read, in Go's wrapping.
#[derive(Debug, thiserror::Error)]
#[error("{0}")]
pub struct SnapshotError(String);

fn wrap<E: Display>(action: &'static str) -> impl FnOnce(E) -> SnapshotError {
    move |error| SnapshotError(format!("{action}: {error}"))
}

impl Snapshot {
    /// The containers it read, which a Compose refresh's instances are drawn from.
    pub(crate) fn containers(&self) -> &[Container] {
        &self.containers
    }

    /// Reads every input table inside one read transaction (`readSnapshot`): sequential reads
    /// could describe a replica count from one moment and its instances from another, and
    /// consistency is the reason this endpoint exists.
    ///
    /// # Errors
    ///
    /// [`SnapshotError`] naming the read that failed.
    pub async fn read(db: &SqlitePool) -> Result<Self, SnapshotError> {
        let mut tx = db
            .begin()
            .await
            .map_err(wrap("begin workload read transaction"))?;
        let services = services::list_services(&mut *tx)
            .await
            .map_err(wrap("list services"))?;
        let tasks = tasks::list_tasks(&mut *tx)
            .await
            .map_err(wrap("list tasks"))?;
        let containers = containers::list_containers(&mut *tx, ListFilter::All)
            .await
            .map_err(wrap("list containers"))?;
        let agents: Vec<Agent> = agents::list_agents(&mut *tx)
            .await
            .map_err(wrap("list agents"))?;
        let nodes = nodes::list_nodes(&mut *tx)
            .await
            .map_err(wrap("list nodes"))?;
        let image_checks = image_checks::list_image_checks(&mut *tx)
            .await
            .map_err(wrap("list image checks"))?;
        let release_checks = image_release_checks::list_image_release_checks(&mut *tx)
            .await
            .map_err(wrap("list image release checks"))?;
        let declarations = compose_declarations::list_project_declarations(&mut *tx)
            .await
            .map_err(wrap("list compose declarations"))?;
        let coverage = compose_declarations::list_coverage(&mut *tx)
            .await
            .map_err(wrap("list compose declaration coverage"))?;
        let last_actions = audit_events::list_audit_last_action_by_target(&mut *tx)
            .await
            .map_err(wrap("list audit last actions"))?;
        tx.rollback()
            .await
            .map_err(wrap("close workload read transaction"))?;
        Ok(Self {
            services,
            tasks,
            containers,
            nodes,
            image_checks,
            release_checks,
            compose_rows: Rows {
                agents,
                declarations,
                coverage,
            },
            last_actions,
        })
    }

    fn agents(&self) -> &[Agent] {
        &self.compose_rows.agents
    }
}

/// The indexes the derivation reads, built once per request (`lookups`).
pub struct Lookups<'snap> {
    pub(super) agent_status: HashMap<&'snap str, &'snap str>,
    /// What each agent advertises about itself: "will never report" against "not yet".
    pub(super) agent_protocol: HashMap<&'snap str, i64>,
    /// Each agent's stored capability report; absence is never read as ineligible.
    pub(super) compose_capability: HashMap<String, cap::Capability>,
    /// The session each report was made on, and each agent's live one: a report is a fact about
    /// one connection, so both are compared.
    pub(super) compose_report_session: HashMap<&'snap str, &'snap str>,
    pub(super) compose_session: HashMap<&'snap str, String>,
    node_name: HashMap<&'snap str, &'snap str>,
    /// The agent on each Swarm node, matched by hostname: a task's own agent is the manager
    /// that reported it.
    pub(super) node_agent: HashMap<&'snap str, &'snap str>,
    /// Keyed by the resolved reference the engine persisted under.
    pub(super) checks_by_ref: HashMap<&'snap str, Vec<ImageCheck>>,
    releases_by_ref: HashMap<&'snap str, &'snap ImageReleaseCheck>,
    pub(super) defaults: Defaults,
    /// A service's live tasks: desired running, or complete for a job.
    pub(super) tasks_by_service: HashMap<&'snap str, Vec<&'snap Task>>,
    /// Every task Swarm retained for a service: a job's outcome and a crash loop live on tasks
    /// no longer desired.
    pub(super) all_tasks_by_service: HashMap<&'snap str, Vec<&'snap Task>>,
    /// The moment the projection describes.
    pub(super) now: Timestamp,
    /// What each node's configured Compose projects declare; `None` suppresses the orphan flag.
    pub(super) compose_authority: Option<ComposeAuthority>,
    last_action_at: HashMap<(&'snap str, &'snap str), &'snap str>,
}

impl<'snap> Lookups<'snap> {
    /// The indexes over `snapshot` (`buildLookups`), with each agent's live session from
    /// `presence` (none: nothing can be shown as refreshable).
    #[must_use]
    pub fn new(
        snapshot: &'snap Snapshot,
        defaults: Defaults,
        presence: Option<&dyn SessionSource>,
        now: Timestamp,
        compose_authority: Option<ComposeAuthority>,
    ) -> Self {
        let mut lookups = Self {
            agent_status: HashMap::new(),
            agent_protocol: HashMap::new(),
            compose_capability: compose_plan::capabilities(snapshot.agents()),
            compose_report_session: HashMap::new(),
            compose_session: HashMap::new(),
            node_name: HashMap::new(),
            node_agent: HashMap::new(),
            checks_by_ref: HashMap::new(),
            releases_by_ref: HashMap::new(),
            defaults,
            tasks_by_service: HashMap::new(),
            all_tasks_by_service: HashMap::new(),
            now,
            compose_authority,
            last_action_at: HashMap::new(),
        };
        for row in &snapshot.last_actions {
            lookups.last_action_at.insert(
                (row.target_type.as_str(), row.target_id.as_str()),
                row.last_action_at.as_str(),
            );
        }
        for check in &snapshot.image_checks {
            lookups
                .checks_by_ref
                .entry(check.image_ref.as_str())
                .or_default()
                .push(check.clone());
        }
        for release in &snapshot.release_checks {
            lookups
                .releases_by_ref
                .insert(release.image_ref.as_str(), release);
        }
        let mut agent_by_hostname = HashMap::new();
        for agent in snapshot.agents() {
            let agent_id = agent.agent_id.as_str();
            lookups.agent_status.insert(agent_id, agent.status.as_str());
            lookups
                .agent_protocol
                .insert(agent_id, agent.protocol_version);
            if let Some(session) = agent.compose_capability_session.as_deref() {
                lookups.compose_report_session.insert(agent_id, session);
            }
            if let Some(session) =
                presence.and_then(|presence| presence.current_session_id(agent_id))
            {
                lookups.compose_session.insert(agent_id, session);
            }
            agent_by_hostname.insert(agent.hostname.as_str(), agent_id);
        }
        for node in &snapshot.nodes {
            lookups
                .node_name
                .insert(node.node_id.as_str(), node.hostname.as_str());
            if let Some(agent_id) = agent_by_hostname.get(node.hostname.as_str()) {
                lookups.node_agent.insert(node.node_id.as_str(), agent_id);
            }
        }
        // Only live tasks in the first index: a retained shutdown task would keep a finished
        // rollout's previous image, and an old failure would pin the service at failed.
        for task in &snapshot.tasks {
            let Some(service_id) = task.service_id.as_deref() else {
                continue;
            };
            lookups
                .all_tasks_by_service
                .entry(service_id)
                .or_default()
                .push(task);
            if task.desired_state == "running" || task.desired_state == TASK_STATE_COMPLETE {
                lookups
                    .tasks_by_service
                    .entry(service_id)
                    .or_default()
                    .push(task);
            }
        }
        lookups
    }

    /// The newest audit time across `target_ids` of one type (`latestAction`), empty when none
    /// has one; stored RFC 3339 UTC text, so the text maximum is the newest.
    pub(super) fn latest_action<'id>(
        &self,
        target_type: &str,
        target_ids: impl IntoIterator<Item = &'id str>,
    ) -> &'snap str {
        target_ids
            .into_iter()
            .filter_map(|target_id| self.last_action_at.get(&(target_type, target_id)).copied())
            .fold("", |latest, at| if at > latest { at } else { latest })
    }

    /// The release row of a resolved reference, `None` when release detection has not answered.
    pub(super) fn release(&self, resolved: &str) -> Option<&'snap ImageReleaseCheck> {
        self.releases_by_ref.get(resolved).copied()
    }

    /// The check rows of a resolved reference.
    pub(super) fn checks(&self, resolved: &str) -> &[ImageCheck] {
        self.checks_by_ref.get(resolved).map_or(&[], Vec::as_slice)
    }

    /// What the capability decision is made from, for one agent and project (`composeQuery`).
    pub(super) fn compose_query<'query>(
        &'query self,
        agent_id: &str,
        project: &'query str,
    ) -> cap::Query<'query> {
        cap::Query {
            protocol_version: self
                .agent_protocol
                .get(agent_id)
                .copied()
                .unwrap_or_default(),
            capability: self.compose_capability.get(agent_id),
            report_session: self
                .compose_report_session
                .get(agent_id)
                .copied()
                .unwrap_or_default(),
            current_session: self
                .compose_session
                .get(agent_id)
                .map_or("", String::as_str),
            project_name: project,
        }
    }

    /// A node's hostname, or its ID when it has none (`nodeDisplay`).
    pub(super) fn node_display(&self, node_id: &str) -> String {
        self.node_name
            .get(node_id)
            .filter(|name| !name.is_empty())
            .map_or(node_id, |name| name)
            .to_owned()
    }

    /// Whether any of `agent_ids` is offline (`anyAgentOffline`).
    pub(super) fn any_agent_offline(&self, agent_ids: &[String]) -> bool {
        agent_ids
            .iter()
            .any(|agent_id| self.agent_status.get(agent_id.as_str()) == Some(&"offline"))
    }
}
