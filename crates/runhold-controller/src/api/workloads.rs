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

//! `/api/workloads` (`internal/api/workloads`): the inventory as Swarm services, Compose
//! services and standalone containers, one consistent snapshot per request, filtered, counted
//! and sorted. The digest refresh comes with a later M5 phase.

use runhold_protocol::selfid::SelfIdentity;
use std::collections::BTreeMap;
use std::sync::Arc;

use clock::Clock;
use runhold_protocol::go_text;
use runhold_protocol::labels::Defaults;
use serde::Serialize;
use sqlx::SqlitePool;

use super::common::{self, Response};
use crate::image::checkmodel::{
    RELEASE_STATUS_MAJOR_AVAILABLE, RELEASE_STATUS_MINOR_AVAILABLE, RELEASE_STATUS_PATCH_AVAILABLE,
    STATE_UPDATE_AVAILABLE,
};
use crate::inventory::consumers::{Projector, SessionSource};
use crate::inventory::container_state::HEALTH_UNHEALTHY;
use crate::inventory::{rollout, workload_id};
use crate::projections::release_view::ReleaseJson;
use crate::projections::workloads::{
    self, JobProgress, Lookups, RunningDigest, STATUS_FAILED, Snapshot, Workload, unique_sorted,
};

mod refresh;
#[cfg(test)]
mod tests;

const CHIP_ALL: &str = "all";
const CHIP_NEEDS_ATTENTION: &str = "needsAttention";
const CHIP_UPDATES_AVAILABLE: &str = "updatesAvailable";
const CHIP_NEW_RELEASE: &str = "newRelease";

/// The `/api/workloads` handlers (`workloads.Handler`).
#[derive(Clone)]
pub struct Handler {
    db: SqlitePool,
    defaults: Defaults,
    /// The declared Compose model orphan classification rests on; `None` suppresses the flag,
    /// the answer every unprovable case gives.
    projector: Option<Projector>,
    /// Each agent's live hub session, which makes a stored capability report current; `None`
    /// shows nothing as refreshable.
    presence: Option<Arc<dyn SessionSource>>,
    /// The Compose refresh's dispatch and its completion; `None` refuses every refresh.
    refresh: Option<refresh::Refresh>,
    /// What the controller runs as, so a refresh that would replace it is refused.
    self_identity: SelfIdentity,
    /// Records a refresh refused because it would replace Runhold; `None` records nothing.
    auditor: Option<crate::audit::Auditor>,
    clock: Arc<dyn Clock>,
}

impl std::fmt::Debug for Handler {
    fn fmt(&self, formatter: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        formatter
            .debug_struct("Handler")
            .field("projector", &self.projector)
            .finish_non_exhaustive()
    }
}

/// One workload (`workloadJSON`). Lists are always written, never null: empty is an answer.
#[derive(Debug, Serialize)]
#[serde(rename_all = "camelCase")]
struct WorkloadJson<'workload> {
    id: &'workload str,
    #[serde(rename = "type")]
    kind: &'static str,
    name: &'workload str,
    project: Option<&'workload str>,
    status: &'static str,
    replicas_desired: Option<i64>,
    replicas_running: Option<i64>,
    /// A Swarm job's completions; absent for anything that is not a job.
    #[serde(skip_serializing_if = "Option::is_none")]
    job_progress: Option<JobProgress>,
    image_ref: &'workload str,
    image_digest: Option<&'workload str>,
    remote_digest: Option<&'workload str>,
    image_state: &'static str,
    #[serde(skip_serializing_if = "<[String]>::is_empty")]
    image_refs: &'workload [String],
    #[serde(skip_serializing_if = "<[String]>::is_empty")]
    image_digests: &'workload [String],
    #[serde(skip_serializing_if = "<[RunningDigest]>::is_empty")]
    running_digests: &'workload [RunningDigest],
    update_state: Option<&'static str>,
    update_decision: Option<&'static str>,
    update_reason: Option<&'workload str>,
    rollout_state: Option<&'workload str>,
    refresh_blocked_reason: Option<&'workload str>,
    #[serde(skip_serializing_if = "<[String]>::is_empty")]
    refresh_command: &'workload [String],
    /// Absent when release detection has not answered: "no answer" is not "nothing newer".
    #[serde(skip_serializing_if = "Option::is_none")]
    release: Option<&'workload ReleaseJson>,
    flags: &'workload [&'static str],
    #[serde(skip_serializing_if = "Option::is_none")]
    group: Option<&'workload str>,
    #[serde(skip_serializing_if = "Option::is_none")]
    description: Option<&'workload str>,
    nodes: &'workload [String],
    agent_ids: &'workload [String],
    stale: bool,
    protected: bool,
    health: Option<&'workload str>,
    created_at: Option<&'workload str>,
}

/// The chip counts (`chipCountsJSON`).
#[derive(Debug, Default, Serialize)]
#[serde(rename_all = "camelCase")]
struct ChipCounts {
    all: usize,
    needs_attention: usize,
    updates_available: usize,
    /// A newer release exists: reported, never acted on, so apart from updates.
    releases_available: usize,
}

/// One facet value and how many workloads choosing it would leave (`facetCountJSON`).
#[derive(Debug, Serialize)]
struct FacetCount {
    value: String,
    count: usize,
}

/// The type, project and group menus (`facetsJSON`).
#[derive(Debug, Serialize)]
struct Facets {
    types: Vec<FacetCount>,
    projects: Vec<FacetCount>,
    groups: Vec<FacetCount>,
}

/// The list answer (`listResponse`). The projects and groups are the whole inventory's, so a
/// picker can offer the value the page does not contain.
#[derive(Debug, Serialize)]
struct ListResponse<'workload> {
    items: Vec<WorkloadJson<'workload>>,
    total: usize,
    projects: Vec<String>,
    groups: Vec<String>,
    counts: ChipCounts,
    facets: Facets,
}

/// The narrowing query parameters, all optional (`filters`).
#[derive(Debug, Clone, Default)]
struct Filters {
    search: String,
    kind: String,
    project: String,
    group: String,
    /// A node ID: the workloads with an instance on it.
    node: String,
}

impl Handler {
    /// The handlers over `db`, with the label `defaults`, the Compose model of `projector` and
    /// the live sessions of `presence` (`New`, `WithRefresh`'s presence).
    #[must_use]
    pub fn new(
        db: SqlitePool,
        defaults: Defaults,
        projector: Option<Projector>,
        presence: Option<Arc<dyn SessionSource>>,
        clock: Arc<dyn Clock>,
    ) -> Self {
        Self {
            db,
            defaults,
            projector,
            presence,
            refresh: None,
            self_identity: SelfIdentity::Native,
            auditor: None,
            clock,
        }
    }

    /// The handlers recording a refused self-refresh with `auditor`.
    #[must_use]
    pub fn with_auditor(mut self, auditor: crate::audit::Auditor) -> Self {
        self.auditor = Some(auditor);
        self
    }

    /// What the controller runs as (detected at startup); a native controller, the default, is
    /// in no workload a refresh could replace.
    #[must_use]
    pub fn with_self_identity(mut self, self_identity: SelfIdentity) -> Self {
        self.self_identity = self_identity;
        self
    }

    /// The handlers refreshing Compose digests through `dispatcher`, settled by `refresher`
    /// (`WithRefresh`).
    #[must_use]
    pub fn with_refresh(
        mut self,
        dispatcher: crate::dispatcher::Dispatcher,
        refresher: crate::maintenance::refresh::Refresher,
    ) -> Self {
        self.refresh = Some(refresh::Refresh {
            dispatcher,
            refresher,
        });
        self
    }

    /// `GET /api/workloads` (`List`): search, type, project, group and node narrow the set,
    /// the chip counts are over that set, the chip filters it, then it is sorted and paged.
    pub async fn list(&self, query: Option<&str>) -> Response {
        let snapshot = match Snapshot::read(&self.db).await {
            Ok(snapshot) => snapshot,
            Err(error) => return common::internal("project workloads", &error),
        };
        let all = self.project(&snapshot);
        let param = |name| common::query_value(query, name).unwrap_or_default();
        let filters = Filters {
            search: param("search").trim().to_owned(),
            kind: param("type"),
            project: param("project"),
            group: param("group"),
            node: param("node"),
        };
        let chip = param("chip");
        let narrowed = apply_filters(&all, &filters);
        let counts = count_chips(&narrowed);
        let mut matched: Vec<Workload> = apply_chip(narrowed, &chip).into_iter().cloned().collect();
        workloads::sort_workloads(&mut matched, &param("sort"), &param("dir"));
        let (limit, offset) = common::parse_pagination(query);
        let items = common::paginate(&matched, offset, limit)
            .iter()
            .map(workload_json)
            .collect();
        common::json(
            "encode workloads",
            &ListResponse {
                items,
                total: matched.len(),
                projects: unique_sorted(all.iter().map(|workload| workload.project.as_str())),
                groups: unique_sorted(all.iter().map(|workload| workload.group.as_str())),
                counts,
                facets: count_facets(&all, &filters, &chip),
            },
        )
    }

    /// `GET /api/workloads/{id}` (`Get`), matched on the decoded identity rather than the
    /// string, since the server and the browser both encode it.
    pub async fn get(&self, id: &str) -> Response {
        let snapshot = match Snapshot::read(&self.db).await {
            Ok(snapshot) => snapshot,
            Err(error) => return common::internal("project workloads", &error),
        };
        let all = self.project(&snapshot);
        let Ok(wanted) = workload_id::parse(id) else {
            return common::not_found();
        };
        all.iter()
            .find(|workload| workload_id::parse(&workload.id).is_ok_and(|parsed| parsed == wanted))
            .map_or_else(common::not_found, |workload| {
                common::json("encode workload", &workload_json(workload))
            })
    }

    /// The projection of one snapshot (`project`, `lookups`): the orphan authority is built
    /// from rows the snapshot already read, so the flag describes the same moment.
    fn project(&self, snapshot: &Snapshot) -> Vec<Workload> {
        let authority = self
            .projector
            .as_ref()
            .map(|projector| projector.build_compose_authority(&snapshot.compose_rows));
        let lookups = Lookups::new(
            snapshot,
            self.defaults.clone(),
            self.presence.as_deref(),
            self.clock.now(),
            authority,
        );
        workloads::derive(snapshot, &lookups)
    }
}

/// Each facet counted with every other filter applied but its own (`countFacets`), so a count
/// is what choosing the value would show.
fn count_facets(all: &[Workload], filters: &Filters, chip: &str) -> Facets {
    let without = |unset: fn(&mut Filters)| {
        let mut scoped = filters.clone();
        unset(&mut scoped);
        apply_chip(apply_filters(all, &scoped), chip)
    };
    Facets {
        types: facet_counts(&without(|scoped| scoped.kind.clear()), |workload| {
            workload.kind
        }),
        projects: facet_counts(&without(|scoped| scoped.project.clear()), |workload| {
            &workload.project
        }),
        groups: facet_counts(&without(|scoped| scoped.group.clear()), |workload| {
            &workload.group
        }),
    }
}

/// One facet's values over `rows`, by value (`facetCounts`); no value is not a value.
fn facet_counts(rows: &[&Workload], get: impl Fn(&Workload) -> &str) -> Vec<FacetCount> {
    let mut counts: BTreeMap<&str, usize> = BTreeMap::new();
    for row in rows {
        let value = get(row);
        if !value.is_empty() {
            *counts.entry(value).or_default() += 1;
        }
    }
    counts
        .into_iter()
        .map(|(value, count)| FacetCount {
            value: value.to_owned(),
            count,
        })
        .collect()
}

fn apply_filters<'all>(all: &'all [Workload], filters: &Filters) -> Vec<&'all Workload> {
    all.iter()
        .filter(|workload| {
            (filters.kind.is_empty() || workload.kind == filters.kind)
                && (filters.project.is_empty() || workload.project == filters.project)
                && (filters.group.is_empty() || workload.group == filters.group)
                && (filters.node.is_empty() || workload.node_ids.contains(&filters.node))
                && matches_search(workload, &filters.search)
        })
        .collect()
}

/// The name, project, image references and node names, what an operator has in front of them
/// (`matchesSearch`).
fn matches_search(workload: &Workload, search: &str) -> bool {
    if search.is_empty() {
        return true;
    }
    let needle = go_text::to_lower(search);
    [&workload.name, &workload.project, &workload.image_ref]
        .into_iter()
        .chain(&workload.nodes)
        .chain(&workload.image_refs)
        .any(|value| go_text::to_lower(value).contains(&needle))
}

/// Failed, unhealthy, or rolling back right now (`needsAttention`): a finished rollback is not.
fn needs_attention(workload: &Workload) -> bool {
    workload.status == STATUS_FAILED
        || workload.health == HEALTH_UNHEALTHY
        || rollout::is_active(&workload.rollout_state)
}

fn updates_available(workload: &Workload) -> bool {
    workload.update_state == STATE_UPDATE_AVAILABLE
}

/// A newer release under the workload's policy (`releaseAvailable`): a minor or patch never
/// changes the update state.
fn release_available(workload: &Workload) -> bool {
    workload.release.as_ref().is_some_and(|release| {
        matches!(
            release.status.as_str(),
            RELEASE_STATUS_MAJOR_AVAILABLE
                | RELEASE_STATUS_MINOR_AVAILABLE
                | RELEASE_STATUS_PATCH_AVAILABLE
        )
    })
}

fn count_chips(all: &[&Workload]) -> ChipCounts {
    ChipCounts {
        all: all.len(),
        needs_attention: all
            .iter()
            .filter(|workload| needs_attention(workload))
            .count(),
        updates_available: all
            .iter()
            .filter(|workload| updates_available(workload))
            .count(),
        releases_available: all
            .iter()
            .filter(|workload| release_available(workload))
            .count(),
    }
}

/// The chip filter (`applyChip`); an unknown chip filters nothing rather than everything.
fn apply_chip<'all>(all: Vec<&'all Workload>, chip: &str) -> Vec<&'all Workload> {
    let keep: fn(&Workload) -> bool = match chip {
        CHIP_NEEDS_ATTENTION => needs_attention,
        CHIP_UPDATES_AVAILABLE => updates_available,
        CHIP_NEW_RELEASE => release_available,
        "" | CHIP_ALL => return all,
        _ => |_| true,
    };
    all.into_iter().filter(|workload| keep(workload)).collect()
}

fn non_empty(value: &str) -> Option<&str> {
    (!value.is_empty()).then_some(value)
}

/// The wire shape (`toJSON`): an empty value is null, never a zero that reads as an answer.
fn workload_json(workload: &Workload) -> WorkloadJson<'_> {
    WorkloadJson {
        id: &workload.id,
        kind: workload.kind,
        name: &workload.name,
        project: non_empty(&workload.project),
        status: workload.status,
        replicas_desired: workload.replicas_desired,
        replicas_running: workload.replicas_running,
        job_progress: workload.job_progress,
        image_ref: &workload.image_ref,
        image_digest: non_empty(&workload.image_digest),
        remote_digest: non_empty(&workload.remote_digest),
        image_state: workload.image_state,
        image_refs: &workload.image_refs,
        image_digests: &workload.image_digests,
        running_digests: &workload.running_digests,
        update_state: (!workload.update_state.is_empty()).then_some(workload.update_state),
        update_decision: (!workload.update_decision.is_empty()).then_some(workload.update_decision),
        update_reason: non_empty(&workload.update_reason),
        rollout_state: non_empty(&workload.rollout_state),
        refresh_blocked_reason: non_empty(&workload.refresh_blocked_reason),
        refresh_command: &workload.refresh_command,
        release: workload.release.as_ref(),
        flags: &workload.flags,
        group: non_empty(&workload.group),
        description: non_empty(&workload.description),
        nodes: &workload.nodes,
        agent_ids: &workload.agent_ids,
        stale: workload.stale,
        protected: workload.protected,
        health: non_empty(&workload.health),
        created_at: non_empty(&workload.created_at),
    }
}
