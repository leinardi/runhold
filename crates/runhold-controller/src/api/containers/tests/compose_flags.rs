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

//! The Compose flags and filters (`compose_flags_test.go`).

use serde_json::Value;
use sqlx::SqlitePool;

use super::{handler, ids, list, now, seed_agent, seed_container, seed_service};
use crate::db::repo::containers::UpsertContainer;
use crate::db::repo::services::UpsertService;
use crate::db::testing::memory;
use crate::inventory::consumers::Projector;

/// The badge that says "this container is a leftover, safe to delete" (`orphanFlag`).
pub(super) const ORPHAN_FLAG: &str = "orphaned-compose-container";

/// One Compose container to seed (`composeSeed`); an empty project or service is no label.
pub(super) struct ComposeSeed<'a> {
    pub(super) agent_id: &'a str,
    pub(super) id: &'a str,
    pub(super) name: &'a str,
    pub(super) project: &'a str,
    pub(super) service: &'a str,
    pub(super) status: &'a str,
}

/// Seeds the container and its agent (`seedComposeContainer`).
pub(super) async fn seed_compose_container(db: &SqlitePool, seed: &ComposeSeed<'_>) {
    seed_agent(db, seed.agent_id).await;
    let label = |text: &str| (!text.is_empty()).then(|| text.to_owned());
    seed_container(
        db,
        UpsertContainer {
            container_id: seed.id.to_owned(),
            agent_id: Some(seed.agent_id.to_owned()),
            name: seed.name.to_owned(),
            image_ref: "nginx:1".to_owned(),
            status: seed.status.to_owned(),
            compose_project: label(seed.project),
            compose_service: label(seed.service),
            collected_at: now(),
            ..UpsertContainer::default()
        },
    )
    .await;
}

/// One container's badges, read back through the list, where they are computed
/// (`containerFlagsFor`). No projector is the no-declaration-authority case.
pub(super) async fn container_flags_for(
    db: &SqlitePool,
    projector: Option<Projector>,
    container_id: &str,
) -> Vec<String> {
    let body = list(&handler(db, projector), None).await;
    let item = body["items"]
        .as_array()
        .expect("items")
        .iter()
        .find(|item| item["containerId"] == container_id)
        .unwrap_or_else(|| panic!("container {container_id:?} not in the list"))
        .clone();
    item.get("flags")
        .and_then(Value::as_array)
        .map(|flags| {
            flags
                .iter()
                .map(|flag| flag.as_str().expect("a flag").to_owned())
                .collect()
        })
        .unwrap_or_default()
}

/// With no declaration authority, a deliberately stopped Compose project is not orphaned.
/// Go: `TestContainerFlags_StoppedComposeProjectIsNotOrphaned`
#[tokio::test]
async fn container_flags_stopped_compose_project_is_not_orphaned() {
    let db = memory().await;
    seed_compose_container(
        &db,
        &ComposeSeed {
            agent_id: "agent-1",
            id: "ctr-stopped",
            name: "media-web",
            project: "media",
            service: "web",
            status: "exited",
        },
    )
    .await;
    let flags = container_flags_for(&db, None, "ctr-stopped").await;
    assert!(!flags.iter().any(|flag| flag == ORPHAN_FLAG), "{flags:?}");
}

/// A project name is not an identity: two agents running `media` run two projects.
/// Go: `TestContainerFlags_SameProjectNameOnTwoAgentsStaysSeparate`
#[tokio::test]
async fn container_flags_same_project_name_on_two_agents_stays_separate() {
    let db = memory().await;
    for (agent_id, id, name, status) in [
        ("agent-1", "ctr-a", "media-web-a", "running"),
        ("agent-2", "ctr-b", "media-web-b", "exited"),
    ] {
        seed_compose_container(
            &db,
            &ComposeSeed {
                agent_id,
                id,
                name,
                project: "media",
                service: "web",
                status,
            },
        )
        .await;
    }
    for id in ["ctr-a", "ctr-b"] {
        let flags = container_flags_for(&db, None, id).await;
        assert!(
            !flags.iter().any(|flag| flag == ORPHAN_FLAG),
            "{id}: {flags:?}"
        );
    }
}

/// One case of the managed-label test: the service's labels (none: no service row), the
/// container's own, its service, and whether it is tagged unmanaged.
struct ManagedCase {
    name: &'static str,
    service_labels: Option<&'static str>,
    container_labels: Option<&'static str>,
    service_id: Option<&'static str>,
    want: bool,
}

/// A task container is managed when its service is; one whose service row is gone, and a
/// container with no service, read their own labels.
/// Go: `TestContainerFlags_TaskContainerReadsItsServiceManagedLabel`
#[tokio::test]
async fn container_flags_task_container_reads_its_service_managed_label() {
    const MANAGED: &str = r#"{"runhold.managed":"true"}"#;
    const UNMANAGED: &str = r#"{"runhold.managed":"false"}"#;
    let case = |name, service_labels, container_labels, service_id, want| ManagedCase {
        name,
        service_labels,
        container_labels,
        service_id,
        want,
    };
    let cases = [
        case(
            "task container of a managed service",
            Some(MANAGED),
            None,
            Some("svc-1"),
            false,
        ),
        case(
            "task container of an unmanaged service, even with its own label",
            Some(UNMANAGED),
            Some(MANAGED),
            Some("svc-1"),
            true,
        ),
        case(
            "task container whose service row is gone reads its own labels",
            None,
            Some(MANAGED),
            Some("svc-gone"),
            false,
        ),
        case(
            "task container whose service row is gone, without its own label",
            None,
            None,
            Some("svc-gone"),
            true,
        ),
        case(
            "standalone container reads its own labels",
            Some(UNMANAGED),
            Some(MANAGED),
            None,
            false,
        ),
    ];
    for ManagedCase {
        name,
        service_labels,
        container_labels,
        service_id,
        want,
    } in cases
    {
        let db = memory().await;
        if let Some(labels) = service_labels {
            seed_service(
                &db,
                UpsertService {
                    service_id: "svc-1".to_owned(),
                    image_ref: "nginx:1".to_owned(),
                    labels: Some(labels.to_owned()),
                    ..UpsertService::default()
                },
            )
            .await;
        }
        seed_container(
            &db,
            UpsertContainer {
                container_id: "ctr-1".to_owned(),
                image_ref: "nginx:1".to_owned(),
                status: "running".to_owned(),
                labels: container_labels.map(str::to_owned),
                swarm_service_id: service_id.map(str::to_owned),
                collected_at: now(),
                ..UpsertContainer::default()
            },
        )
        .await;
        let flags = container_flags_for(&db, None, "ctr-1").await;
        let tagged = flags.iter().any(|flag| flag == "unmanaged-resource");
        assert_eq!(tagged, want, "{name}: {flags:?}");
    }
}

/// A Compose service is (agent, project, service); the filters narrow by the whole identity,
/// and the total counts the matching set.
/// Go: `TestContainersList_ComposeFiltersNarrowByIdentity`
#[tokio::test]
async fn containers_list_compose_filters_narrow_by_identity() {
    let db = memory().await;
    for (agent_id, id, name, project, service) in [
        ("agent-1", "ctr-wanted-1", "media-web-1", "media", "web"),
        ("agent-1", "ctr-wanted-2", "media-web-2", "media", "web"),
        ("agent-1", "ctr-other-service", "media-db", "media", "db"),
        ("agent-2", "ctr-other-agent", "media-web-b", "media", "web"),
        ("agent-1", "ctr-standalone", "solo", "", ""),
    ] {
        seed_compose_container(
            &db,
            &ComposeSeed {
                agent_id,
                id,
                name,
                project,
                service,
                status: "running",
            },
        )
        .await;
    }
    let body = list(
        &handler(&db, None),
        Some("agent_id=agent-1&compose_project=media&compose_service=web"),
    )
    .await;
    assert_eq!(ids(&body), ["ctr-wanted-1", "ctr-wanted-2"]);
    assert_eq!(body["total"], 2);
}

/// The filter runs before the page is cut.
/// Go: `TestContainersList_ComposeFilterCountsBeforePagination`
#[tokio::test]
async fn containers_list_compose_filter_counts_before_pagination() {
    let db = memory().await;
    for (id, name, project) in [
        ("ctr-a", "ctr-a", "media"),
        ("ctr-b", "ctr-b", "media"),
        ("ctr-c", "ctr-c", "media"),
        ("ctr-z", "other", "shop"),
    ] {
        seed_compose_container(
            &db,
            &ComposeSeed {
                agent_id: "agent-1",
                id,
                name,
                project,
                service: "web",
                status: "running",
            },
        )
        .await;
    }
    let body = list(&handler(&db, None), Some("compose_project=media&limit=1")).await;
    assert_eq!(ids(&body).len(), 1);
    assert_eq!(body["total"], 3);
}

/// The spec's `camelCase` and the handler's `snake_case` both filter.
/// Go: `TestContainersList_AcceptsBothParamSpellings`
#[tokio::test]
async fn containers_list_accepts_both_param_spellings() {
    let db = memory().await;
    for (agent_id, id) in [("agent-1", "ctr-a"), ("agent-2", "ctr-b")] {
        seed_compose_container(
            &db,
            &ComposeSeed {
                agent_id,
                id,
                name: id,
                project: "",
                service: "",
                status: "running",
            },
        )
        .await;
    }
    for query in ["agent_id=agent-1", "agentId=agent-1"] {
        let body = list(&handler(&db, None), Some(query)).await;
        assert_eq!(ids(&body), ["ctr-a"], "{query}");
    }
}
