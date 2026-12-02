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

//! The projection's answers (`workloads_test.go`).

use jiff::SignedDuration;
use runhold_protocol::labels;

use super::*;
use crate::db::testing::memory;

/// A Compose container of `media/web` running `nginx:1`.
fn web<'seed>(id: &'seed str, name: &'seed str) -> ContainerSeed<'seed> {
    ContainerSeed {
        id,
        name,
        project: "media",
        service: "web",
        image: "nginx:1",
        status: "running",
        ..ContainerSeed::default()
    }
}

/// A standalone container.
fn solo<'seed>(id: &'seed str, name: &'seed str, image: &'seed str) -> ContainerSeed<'seed> {
    ContainerSeed {
        id,
        name,
        image,
        status: "running",
        ..ContainerSeed::default()
    }
}

/// A replicated service.
fn service<'seed>(
    id: &'seed str,
    name: &'seed str,
    image: &'seed str,
    desired: i64,
    running: i64,
) -> ServiceSeed<'seed> {
    ServiceSeed {
        id,
        name,
        mode: "replicated",
        image,
        desired,
        running,
        ..ServiceSeed::default()
    }
}

/// A running task on `node_id`.
fn running_task<'seed>(
    id: &'seed str,
    service_id: &'seed str,
    node_id: &'seed str,
    image: &'seed str,
) -> TaskSeed<'seed> {
    TaskSeed {
        id,
        service_id,
        node_id,
        image,
        current: "running",
        desired: "running",
        ..TaskSeed::default()
    }
}

/// Go: `TestWorkloads_GroupsComposeServicesAndExcludesInstances`
#[tokio::test]
async fn groups_compose_services_and_excludes_instances() {
    let db = memory().await;
    seed_agent(&db, "online").await;
    seed_container(&db, &web("ctr-web-1", "media-web-1")).await;
    seed_container(&db, &web("ctr-web-2", "media-web-2")).await;
    seed_container(&db, &solo("ctr-solo", "solo", "redis:7")).await;
    seed_container(
        &db,
        &ContainerSeed {
            swarm_service_id: "svc-1",
            swarm_task_id: "task-1",
            ..solo("ctr-task", "svc.1.abc", "nginx:1")
        },
    )
    .await;
    let one_off = format!(r#"{{"{}":"True"}}"#, labels::compose::ONE_OFF);
    seed_container(
        &db,
        &ContainerSeed {
            project: "media",
            service: "migrate",
            status: "exited",
            labels: &one_off,
            ..solo("ctr-oneoff", "media-migrate-run", "migrate:1")
        },
    )
    .await;
    let body = list(&db, "").await;
    assert_eq!(
        items(&body).len(),
        2,
        "one Compose service and one standalone: {:?}",
        names(&body)
    );
    let all = by_name(&body);
    assert_eq!(all["web"]["type"], "compose");
    assert_eq!(all["web"]["project"], "media");
    assert_eq!(
        all["web"]["replicasRunning"], 2,
        "two instances of one workload"
    );
    assert!(all.contains_key("solo"));
}

/// A Compose service and a standalone container on locally built images read local-image from
/// the inventory rows alone, with the reason a refresh cannot help; a Compose service with one
/// pulled instance is no local image.
#[tokio::test]
async fn local_images_read_local_image() {
    let db = memory().await;
    seed_agent(&db, "online").await;
    for (id, name, service) in [
        ("ctr-a", "herd-quay-1", "quay"),
        ("ctr-b", "herd-quay-2", "quay"),
        ("ctr-c", "herd-mixed-1", "mixed"),
        ("ctr-d", "herd-mixed-2", "mixed"),
    ] {
        seed_container(
            &db,
            &ContainerSeed {
                project: "herd",
                service,
                ..solo(id, name, "herdquay:local")
            },
        )
        .await;
    }
    seed_container(&db, &solo("ctr-solo", "solo-local", "herdquay:local")).await;
    sqlx::query(
        "UPDATE containers SET repo_digests_json = CASE container_id \
         WHEN 'ctr-d' THEN '[\"herdquay@sha256:aaa\"]' ELSE '[]' END",
    )
    .execute(&db)
    .await
    .expect("record the repo digests");

    let all = by_name(&list(&db, "").await);
    for name in ["quay", "solo-local"] {
        let item = &all[name];
        assert_eq!(item["updateState"], "local-image", "{name}: {item}");
        assert_eq!(item["updateDecision"], "informational", "{name}: {item}");
    }
    // A standalone container is blocked for its own reason first; a Compose service by its image.
    assert!(
        all["quay"]["refreshBlockedReason"]
            .as_str()
            .unwrap_or_default()
            .contains("built or loaded locally"),
        "{}",
        all["quay"]
    );
    assert_ne!(
        all["mixed"]["updateState"], "local-image",
        "{}",
        all["mixed"]
    );
}

/// A local workload sharing its tag with a pulled one reads none of the cache the pulled one's
/// checks filled: no remote digest and no release, only local-image.
#[tokio::test]
async fn a_local_image_reads_no_cached_registry_answer() {
    use crate::db::repo::image_checks::{UpsertImageCheck, upsert_image_check};
    use crate::db::repo::image_release_checks::{
        UpsertImageReleaseCheck, upsert_image_release_check,
    };

    let db = memory().await;
    seed_agent(&db, "online").await;
    for (id, name, service) in [
        ("ctr-local", "herd-local-1", "local"),
        ("ctr-pulled", "herd-pulled-1", "pulled"),
    ] {
        seed_container(
            &db,
            &ContainerSeed {
                project: "herd",
                service,
                platform: Some(("linux", "amd64")),
                ..solo(id, name, "nginx:1.2.3")
            },
        )
        .await;
    }
    seed_container(&db, &solo("ctr-solo", "solo-local", "nginx:1.2.3")).await;
    sqlx::query(
        "UPDATE containers SET repo_digests_json = CASE container_id \
         WHEN 'ctr-pulled' THEN '[\"nginx@sha256:aaa\"]' ELSE '[]' END",
    )
    .execute(&db)
    .await
    .expect("record the repo digests");
    upsert_image_check(
        &db,
        &UpsertImageCheck {
            image_ref: "nginx:1.2.3".to_owned(),
            platform: "linux/amd64".to_owned(),
            remote_digest: Some("sha256:remote".to_owned()),
            last_check_at: 1,
            last_success_at: Some(1),
            ..UpsertImageCheck::default()
        },
    )
    .await
    .expect("seed the check");
    upsert_image_release_check(
        &db,
        &UpsertImageReleaseCheck {
            image_ref: "nginx:1.2.3".to_owned(),
            repository: "index.docker.io/library/nginx".to_owned(),
            running_tag: "1.2.3".to_owned(),
            status: "major-available".to_owned(),
            latest_major: Some("2.0.0".to_owned()),
            candidates_json: r#"[{"tag":"2.0.0","kind":"major"}]"#.to_owned(),
            checked_at: 1,
            last_success_at: Some(1),
            ..UpsertImageReleaseCheck::default()
        },
    )
    .await
    .expect("seed the release");

    let all = by_name(&list(&db, "").await);
    for name in ["local", "solo-local"] {
        let item = &all[name];
        assert_eq!(item["updateState"], "local-image", "{name}: {item}");
        assert!(item["remoteDigest"].is_null(), "{name}: {item}");
        assert!(
            item.get("release").is_none_or(Value::is_null),
            "{name}: {item}"
        );
    }
    let pulled = &all["pulled"];
    assert_eq!(pulled["remoteDigest"], "sha256:remote", "{pulled}");
    assert_eq!(pulled["release"]["status"], "major-available", "{pulled}");
}

/// Go: `TestWorkloads_MixedImagesBlockRefresh`
#[tokio::test]
async fn mixed_images_block_refresh() {
    let db = memory().await;
    seed_agent(&db, "online").await;
    for (id, name, image) in [
        ("ctr-a", "shop-api-1", "api:previous"),
        ("ctr-b", "shop-api-2", "api:1.1"),
    ] {
        seed_container(
            &db,
            &ContainerSeed {
                project: "shop",
                service: "api",
                ..solo(id, name, image)
            },
        )
        .await;
    }
    let body = list(&db, "").await;
    assert_eq!(items(&body).len(), 1);
    let item = &items(&body)[0];
    assert_eq!(item["imageState"], "mixed");
    assert_eq!(item["imageRef"], "", "there is no single current image");
    assert_eq!(item["imageRefs"].as_array().map(Vec::len), Some(2));
    assert!(
        item["refreshBlockedReason"]
            .as_str()
            .unwrap_or_default()
            .contains("different images")
    );
    assert!(has_flag(item, "image-digest-drift"));
}

/// Go: `TestWorkloads_StoppedComposeProjectIsStoppedNotFailed`
#[tokio::test]
async fn stopped_compose_project_is_stopped_not_failed() {
    let db = memory().await;
    seed_agent(&db, "online").await;
    seed_container(
        &db,
        &ContainerSeed {
            status: "exited",
            exit_code: Some(143),
            ..web("ctr-stopped", "media-web")
        },
    )
    .await;
    let body = list(&db, "").await;
    assert_eq!(items(&body)[0]["status"], "stopped");
    assert_eq!(
        body["counts"]["needsAttention"], 0,
        "a stopped project is not a failure"
    );
}

/// Go: `TestWorkloads_ChipCountsCoverTheWholeFilteredSet`
#[tokio::test]
async fn chip_counts_cover_the_whole_filtered_set() {
    let db = memory().await;
    seed_agent(&db, "online").await;
    for (id, name, status) in [
        ("ctr-1", "alpha", "running"),
        ("ctr-2", "beta", "dead"),
        ("ctr-3", "gamma", "dead"),
    ] {
        seed_container(
            &db,
            &ContainerSeed {
                status,
                ..solo(id, name, "nginx:1")
            },
        )
        .await;
    }
    let body = list(&db, "limit=1").await;
    assert_eq!(items(&body).len(), 1);
    assert_eq!(body["total"], 3, "the whole matching set, not the page");
    assert_eq!(body["counts"]["all"], 3);
    assert_eq!(body["counts"]["needsAttention"], 2);
}

/// Go: `TestWorkloads_SearchAndFiltersNarrowTheSet`
#[tokio::test]
async fn search_and_filters_narrow_the_set() {
    let db = memory().await;
    seed_agent(&db, "online").await;
    seed_container(&db, &web("ctr-web", "media-web")).await;
    seed_container(
        &db,
        &ContainerSeed {
            project: "shop",
            service: "db",
            ..solo("ctr-db", "shop-db", "postgres:16")
        },
    )
    .await;
    seed_container(&db, &solo("ctr-solo", "solo", "redis:7")).await;
    for (name, query, want) in [
        ("by type", "type=standalone", "solo"),
        ("by project", "project=media", "web"),
        ("by name substring", "search=db", "db"),
        ("by image", "search=postgres", "db"),
        // The project is on the card beside the name.
        ("by project in search", "search=shop", "db"),
    ] {
        assert_eq!(names(&list(&db, query).await).join(","), want, "{name}");
    }
}

/// Go: `TestWorkloads_GetReturnsOneAndMissesHonestly`
#[tokio::test]
async fn get_returns_one_and_misses_honestly() {
    let db = memory().await;
    seed_agent(&db, "online").await;
    seed_container(&db, &solo("ctr-solo", "solo", "redis:7")).await;
    // The encoded identity the list hands out, node included.
    let body = list(&db, "").await;
    let id = items(&body)[0]["id"].as_str().expect("an ID").to_owned();
    assert_eq!(get(&db, &id).await.status, 200);
    assert_eq!(get(&db, "no-such-workload").await.status, 404);
}

/// Go: `TestWorkloads_OfflineAgentMarksStale`
#[tokio::test]
async fn offline_agent_marks_stale() {
    let db = memory().await;
    seed_agent(&db, "offline").await;
    seed_container(&db, &solo("ctr-solo", "solo", "redis:7")).await;
    let body = list(&db, "").await;
    let item = &items(&body)[0];
    assert_eq!(item["stale"], true);
    assert!(has_flag(item, "agent-offline"));
    assert!(item["refreshBlockedReason"].is_string());
}

/// Go: `TestWorkloads_SwarmServiceIgnoresRetainedTerminalTasks`
#[tokio::test]
async fn swarm_service_ignores_retained_terminal_tasks() {
    let db = memory().await;
    seed_agent(&db, "online").await;
    seed_node(&db, "node-1", "agent-1-host").await;
    seed_service(&db, &service("svc-1", "api", "api:stable", 2, 2)).await;
    seed_task(
        &db,
        &running_task("task-live-1", "svc-1", "node-1", "api:stable"),
    )
    .await;
    seed_task(
        &db,
        &running_task("task-live-2", "svc-1", "node-1", "api:stable"),
    )
    .await;
    // Retained history: the previous image and an old failure, both shut down.
    for (id, current) in [("task-old", "shutdown"), ("task-failed", "failed")] {
        seed_task(
            &db,
            &TaskSeed {
                current,
                desired: "shutdown",
                ..running_task(id, "svc-1", "node-1", "api:previous")
            },
        )
        .await;
    }
    let body = list(&db, "").await;
    let item = &items(&body)[0];
    assert_eq!(
        item["status"], "running",
        "the failed task is retained history"
    );
    assert_eq!(item["imageState"], "uniform");
    assert_eq!(item["imageRef"], "api:stable");
    assert!(item["refreshBlockedReason"].is_null(), "{item}");
    assert!(!has_flag(item, "image-digest-drift"));
}

/// Go: `TestWorkloads_SwarmStaleFollowsTheExecutingNodesAgent`
#[tokio::test]
async fn swarm_stale_follows_the_executing_nodes_agent() {
    let db = memory().await;
    seed_agent(&db, "online").await;
    seed_named_agent(&db, "agent-worker", "worker-host", "offline").await;
    seed_node(&db, "node-worker", "worker-host").await;
    seed_service(&db, &service("svc-1", "api", "api:1", 1, 1)).await;
    seed_task(
        &db,
        &running_task("task-1", "svc-1", "node-worker", "api:1"),
    )
    .await;
    let body = list(&db, "").await;
    let item = &items(&body)[0];
    assert_eq!(item["stale"], true, "the executing node's agent is offline");
    assert!(has_flag(item, "agent-offline"));
}

/// Go: `TestWorkloads_GlobalServiceIsNotStopped`
#[tokio::test]
async fn global_service_is_not_stopped() {
    for (name, desired, running, want) in [
        ("every node runs it", 3, 3, "running"),
        ("a node short", 3, 2, "pending"),
        ("no desired count reported", 0, 3, "running"),
        ("no eligible node", 0, 0, "exited"),
    ] {
        let db = memory().await;
        seed_agent(&db, "online").await;
        seed_service(
            &db,
            &ServiceSeed {
                mode: "global",
                ..service("svc-global", "node-exporter", "exporter:1", desired, 0)
            },
        )
        .await;
        for index in 1..=running {
            let node_id = format!("node-{index}");
            seed_node(&db, &node_id, &format!("{node_id}-host")).await;
            seed_task(
                &db,
                &running_task(
                    &format!("task-{node_id}"),
                    "svc-global",
                    &node_id,
                    "exporter:1",
                ),
            )
            .await;
        }
        let body = list(&db, "").await;
        assert_eq!(items(&body)[0]["status"], want, "{name}");
    }
}

/// Go: `TestWorkloads_ReplicatedScaledToZeroIsScaledDown`
#[tokio::test]
async fn replicated_scaled_to_zero_is_scaled_down() {
    let db = memory().await;
    seed_agent(&db, "online").await;
    seed_service(&db, &service("svc-zero", "scaled-zero", "nginx:1", 0, 0)).await;
    let body = list(&db, "").await;
    assert_eq!(items(&body)[0]["status"], "scaled-down");
    assert_eq!(body["counts"]["needsAttention"], 0);
}

/// Go: `TestWorkloads_JobStateComesFromItsTasks`
#[tokio::test]
async fn job_state_comes_from_its_tasks() {
    let cases: [(&str, &str, &[&str], &str); 6] = [
        (
            "finished replicated job",
            "replicated-job",
            &["complete", "complete"],
            "complete",
        ),
        (
            "finished global job",
            "global-job",
            &["complete"],
            "complete",
        ),
        (
            "job still running",
            "replicated-job",
            &["complete", "running"],
            "running",
        ),
        (
            "job starting",
            "replicated-job",
            &["complete", "starting"],
            "pending",
        ),
        (
            "job with a failed task",
            "replicated-job",
            &["complete", "failed"],
            "failed",
        ),
        ("job whose tasks aged out", "replicated-job", &[], "exited"),
    ];
    for (name, mode, currents, want) in cases {
        let db = memory().await;
        seed_agent(&db, "online").await;
        seed_node(&db, "node-1", "castor").await;
        seed_service(
            &db,
            &ServiceSeed {
                mode,
                ..service("svc-job", "backup-runner", "backup:2", 2, 0)
            },
        )
        .await;
        for (index, current) in currents.iter().enumerate() {
            seed_task(
                &db,
                &TaskSeed {
                    current,
                    desired: "complete",
                    ..running_task(&format!("task-{index}"), "svc-job", "node-1", "backup:2")
                },
            )
            .await;
        }
        let body = list(&db, "").await;
        let item = &items(&body)[0];
        assert_eq!(item["status"], want, "{name}: {item}");
        if !currents.is_empty() {
            assert_eq!(item["nodes"], serde_json::json!(["castor"]), "{name}");
        }
        if want == "complete" {
            assert_eq!(body["counts"]["needsAttention"], 0, "{name}");
        }
    }
}

/// Go: `TestWorkloads_PendingServiceIsNotFailed`
#[tokio::test]
async fn pending_service_is_not_failed() {
    let now = now();
    let cases: [(&str, &[&str], Option<SignedDuration>, &str); 5] = [
        ("waiting for a node", &["pending"], None, "pending"),
        (
            "preparing and starting",
            &["preparing", "starting"],
            None,
            "pending",
        ),
        (
            "a failure inside the window",
            &["pending"],
            Some(SignedDuration::from_mins(5)),
            "failed",
        ),
        (
            "a failure long before the window",
            &["pending"],
            Some(SignedDuration::from_hours(2)),
            "pending",
        ),
        ("no task at all", &[], None, "failed"),
    ];
    for (name, live, failed_ago, want) in cases {
        let db = memory().await;
        seed_agent(&db, "online").await;
        seed_node(&db, "node-1", "castor").await;
        let desired = i64::try_from(live.len().max(1)).expect("a small count");
        seed_service(&db, &service("svc-1", "api", "api:1", desired, 0)).await;
        for (index, current) in live.iter().enumerate() {
            seed_task(
                &db,
                &TaskSeed {
                    current,
                    ..running_task(&format!("task-{index}"), "svc-1", "node-1", "api:1")
                },
            )
            .await;
        }
        if let Some(ago) = failed_ago {
            seed_task(
                &db,
                &TaskSeed {
                    current: "rejected",
                    desired: "shutdown",
                    finished_at: Some(now - ago),
                    ..running_task("task-failed", "svc-1", "node-1", "api:1")
                },
            )
            .await;
        }
        let body = list(&db, "").await;
        assert_eq!(items(&body)[0]["status"], want, "{name}");
    }
}

/// Go: `TestWorkloads_JobOutcomeIsTerminal`
#[tokio::test]
async fn job_outcome_is_terminal() {
    let now = now();
    let ago = |minutes: i64| Some(now - SignedDuration::from_mins(minutes));
    let attempt = |id, slot, current, desired, created, finished| TaskSeed {
        id,
        slot,
        current,
        desired,
        created_at: ago(created),
        finished_at: ago(finished),
        ..TaskSeed::default()
    };
    // A one-completion job runs every attempt in slot 0, stored as NULL.
    let cases = [
        (
            "a global job that failed hours ago",
            "global-job",
            vec![attempt("task-1", None, "failed", "shutdown", 180, 120)],
            "failed",
        ),
        (
            "a replicated job whose every attempt failed long ago",
            "replicated-job",
            vec![
                attempt("task-1", Some(1), "failed", "shutdown", 3000, 3000),
                attempt("task-2", Some(1), "failed", "shutdown", 2940, 2940),
            ],
            "failed",
        ),
        (
            "a failed attempt then a newer successful one",
            "replicated-job",
            vec![
                attempt("task-1", None, "failed", "shutdown", 10, 9),
                attempt("task-2", None, "complete", "complete", 8, 7),
            ],
            "complete",
        ),
        (
            "a retried slot completes while another slot's newest attempt failed",
            "replicated-job",
            vec![
                attempt("task-1", None, "failed", "shutdown", 10, 9),
                attempt("task-2", None, "complete", "complete", 8, 7),
                attempt("task-3", Some(1), "failed", "shutdown", 6, 5),
            ],
            "failed",
        ),
    ];
    for (name, mode, tasks, want) in cases {
        let db = memory().await;
        seed_agent(&db, "online").await;
        seed_node(&db, "node-1", "castor").await;
        seed_service(
            &db,
            &ServiceSeed {
                mode,
                ..service("svc-job", "backup-runner", "backup:2", 1, 0)
            },
        )
        .await;
        for task in tasks {
            seed_task(
                &db,
                &TaskSeed {
                    service_id: "svc-job",
                    node_id: "node-1",
                    image: "backup:2",
                    ..task
                },
            )
            .await;
        }
        let body = list(&db, "").await;
        assert_eq!(items(&body)[0]["status"], want, "{name}");
    }
}

/// Go: `TestWorkloads_NodeFilterMatchesEveryKindOnTheNode`
#[tokio::test]
async fn node_filter_matches_every_kind_on_the_node() {
    let db = memory().await;
    seed_agent(&db, "online").await;
    seed_node(&db, "node-1", "twin").await;
    seed_node(&db, "node-2", "twin").await;
    seed_service(&db, &service("svc-1", "api", "api:1", 2, 2)).await;
    seed_task(&db, &running_task("task-1", "svc-1", "node-1", "api:1")).await;
    seed_task(&db, &running_task("task-2", "svc-1", "node-2", "api:1")).await;
    seed_service(&db, &service("svc-2", "worker", "worker:1", 1, 1)).await;
    seed_task(&db, &running_task("task-3", "svc-2", "node-2", "worker:1")).await;
    seed_container(
        &db,
        &ContainerSeed {
            node_id: "node-1",
            ..web("ctr-web", "media-web-1")
        },
    )
    .await;
    seed_container(
        &db,
        &ContainerSeed {
            node_id: "node-1",
            ..solo("ctr-solo", "solo", "redis:7")
        },
    )
    .await;
    seed_container(
        &db,
        &ContainerSeed {
            node_id: "node-2",
            ..solo("ctr-other", "other", "redis:7")
        },
    )
    .await;
    let body = list(&db, "node=node-1&sort=name").await;
    assert_eq!(names(&body).join(","), "api,solo,web");
    assert_eq!(body["total"], 3);
    assert_eq!(
        body["counts"]["all"], 3,
        "the chips count the node's workloads"
    );
}

/// Go: `TestWorkloads_ComposeDetailIsAddressable`
#[tokio::test]
async fn compose_detail_is_addressable() {
    let db = memory().await;
    seed_agent(&db, "online").await;
    seed_container(&db, &web("ctr-web", "media-web")).await;
    let body = list(&db, "").await;
    let id = items(&body)[0]["id"].as_str().expect("an ID").to_owned();
    assert!(!id.contains(['/', '?', '#']), "{id}");
    let answer = get(&db, &id).await;
    assert_eq!(answer.status, 200, "{}", answer.body);
}

/// Go: `TestWorkloads_InstanceStatesAreDistinguished`
#[tokio::test]
async fn instance_states_are_distinguished() {
    let cases: [(&str, &[&str], &str); 12] = [
        ("all running", &["running", "running"], "running"),
        (
            "one crash-looping",
            &["running", "restarting"],
            "restarting",
        ),
        ("all paused", &["paused", "paused"], "paused"),
        ("created but not started", &["created"], "pending"),
        ("partially up", &["running", "exited/0"], "pending"),
        (
            "deliberately stopped",
            &["exited/137", "exited/143"],
            "stopped",
        ),
        (
            "stopped and finished",
            &["exited/137", "exited/0"],
            "exited",
        ),
        ("all finished", &["exited/0", "exited/0"], "exited"),
        ("one dead", &["running", "dead"], "failed"),
        ("an error exit", &["running", "exited/3"], "failed"),
        ("an OOM kill, though 137", &["exited/137/oom"], "failed"),
        ("an exit nobody reported", &["exited"], "failed"),
    ];
    for (name, instances, want) in cases {
        let db = memory().await;
        seed_agent(&db, "online").await;
        for (index, instance) in instances.iter().enumerate() {
            let id = format!("ctr-{index}");
            let container_name = format!("media-web-{index}");
            seed_container(&db, &web(&id, &container_name).instance(instance)).await;
        }
        let body = list(&db, "").await;
        assert_eq!(items(&body)[0]["status"], want, "{name}: {instances:?}");
    }
}

/// Go: `TestWorkloads_StartFailedContainerIsFailed`
#[tokio::test]
async fn start_failed_container_is_failed() {
    for (name, exit_code, start_error, want) in [
        (
            "start error",
            None,
            r#"exec: "nope": executable file not found"#,
            "failed",
        ),
        ("non-zero exit code", Some(127), "", "failed"),
        ("exit code 0 and no error", Some(0), "", "pending"),
        ("nothing reported", None, "", "pending"),
    ] {
        let db = memory().await;
        seed_agent(&db, "online").await;
        seed_container(
            &db,
            &ContainerSeed {
                status: "created",
                exit_code,
                start_error,
                ..solo("ctr-created", "start-failed", "busybox:1")
            },
        )
        .await;
        let body = list(&db, "").await;
        assert_eq!(items(&body)[0]["status"], want, "{name}");
    }
}

/// Go: `TestWorkloads_NeedsAttentionCountsOnlyLiveRollbacks`
#[tokio::test]
async fn needs_attention_counts_only_live_rollbacks() {
    let db = memory().await;
    seed_agent(&db, "online").await;
    seed_node(&db, "node-1", "agent-1-host").await;
    for (id, name, rollout, task) in [
        ("svc-live", "live", "rollback_paused", "task-live"),
        ("svc-done", "done", "rollback_completed", "task-done"),
    ] {
        seed_service(
            &db,
            &ServiceSeed {
                rollout,
                ..service(id, name, "api:stable", 1, 1)
            },
        )
        .await;
        seed_task(&db, &running_task(task, id, "node-1", "api:stable")).await;
    }
    let body = list(&db, "").await;
    assert_eq!(
        body["counts"]["needsAttention"], 1,
        "only the rollback still in progress"
    );
    assert_eq!(names(&list(&db, "chip=needsAttention").await), ["live"]);
}

/// Go: `TestWorkloads_HealthIsTheWorstLiveVerdict`
#[tokio::test]
async fn health_is_the_worst_live_verdict() {
    let db = memory().await;
    seed_agent(&db, "online").await;
    seed_node(&db, "node-1", "agent-1-host").await;
    seed_service(&db, &service("svc-api", "api", "api:stable", 2, 2)).await;
    for (index, health) in ["healthy", "unhealthy"].into_iter().enumerate() {
        let task_id = format!("task-{index}");
        seed_task(
            &db,
            &running_task(&task_id, "svc-api", "node-1", "api:stable"),
        )
        .await;
        let id = format!("ctr-api-{index}");
        let name = format!("api.{}", index + 1);
        seed_container(
            &db,
            &ContainerSeed {
                swarm_service_id: "svc-api",
                swarm_task_id: &task_id,
                health,
                ..solo(&id, &name, "api:stable")
            },
        )
        .await;
    }
    // A Compose service whose only unhealthy container has stopped: healthy.
    seed_container(
        &db,
        &ContainerSeed {
            health: "starting",
            ..web("ctr-web-1", "media-web-1")
        },
    )
    .await;
    seed_container(
        &db,
        &ContainerSeed {
            status: "exited",
            exit_code: Some(0),
            health: "unhealthy",
            ..web("ctr-web-2", "media-web-2")
        },
    )
    .await;
    seed_container(&db, &solo("ctr-solo", "solo", "busybox:1")).await;
    let body = list(&db, "").await;
    for (name, want) in [("api", "unhealthy"), ("web", "starting"), ("solo", "")] {
        let all = by_name(&body);
        assert_eq!(
            all[name]["health"].as_str().unwrap_or_default(),
            want,
            "{name}"
        );
    }
    assert_eq!(
        body["counts"]["needsAttention"], 1,
        "only the unhealthy service"
    );
}

/// Go: `TestWorkloads_PausedRolloutReadsUpdatePaused`
#[tokio::test]
async fn paused_rollout_reads_update_paused() {
    for (rollout, attention) in [("paused", 0), ("rollback_paused", 1)] {
        let db = memory().await;
        seed_agent(&db, "online").await;
        seed_node(&db, "node-1", "agent-1-host").await;
        seed_service(
            &db,
            &ServiceSeed {
                rollout,
                ..service("svc-paused", "paused", "api:stable", 1, 0)
            },
        )
        .await;
        seed_task(
            &db,
            &TaskSeed {
                current: "failed",
                ..running_task("task-failed", "svc-paused", "node-1", "api:stable")
            },
        )
        .await;
        let body = list(&db, "").await;
        assert_eq!(items(&body)[0]["status"], "update-paused", "{rollout}");
        assert_eq!(body["counts"]["needsAttention"], attention, "{rollout}");
    }
}

/// Go: `TestWorkloads_RolloutStateIsReportedSeparately`
#[tokio::test]
async fn rollout_state_is_reported_separately() {
    let db = memory().await;
    seed_agent(&db, "online").await;
    seed_node(&db, "node-1", "agent-1-host").await;
    seed_service(
        &db,
        &ServiceSeed {
            rollout: "updating",
            ..service("svc-1", "api", "api:stable", 1, 1)
        },
    )
    .await;
    seed_task(
        &db,
        &running_task("task-1", "svc-1", "node-1", "api:stable"),
    )
    .await;
    seed_container(&db, &solo("ctr-solo", "solo", "redis:7")).await;
    let all = by_name(&list(&db, "").await);
    assert_eq!(all["api"]["rolloutState"], "updating");
    // An in-flight rollout is not an image-policy answer.
    assert!(all["api"]["updateState"].is_null(), "{}", all["api"]);
    // A container has no Swarm rollout at all.
    assert!(all["solo"]["rolloutState"].is_null());
}

/// Go: `TestWorkloads_ProtectLabelIsProjected`
#[tokio::test]
async fn protect_label_is_projected() {
    let db = memory().await;
    seed_agent(&db, "online").await;
    seed_node(&db, "node-1", "agent-1-host").await;
    seed_service(
        &db,
        &ServiceSeed {
            labels: r#"{"runhold.prune.protect":"true"}"#,
            ..service("svc-1", "api", "api:stable", 1, 1)
        },
    )
    .await;
    seed_task(
        &db,
        &running_task("task-1", "svc-1", "node-1", "api:stable"),
    )
    .await;
    // Only the second instance carries the label; removing the group would take it along.
    seed_container(&db, &web("ctr-web-1", "media-web-1")).await;
    seed_container(
        &db,
        &ContainerSeed {
            labels: r#"{"runhold.prune.protect":"true"}"#,
            ..web("ctr-web-2", "media-web-2")
        },
    )
    .await;
    seed_container(&db, &solo("ctr-solo", "solo", "redis:7")).await;
    let all = by_name(&list(&db, "").await);
    assert_eq!(all["api"]["protected"], true);
    assert_eq!(all["web"]["protected"], true);
    assert_eq!(all["solo"]["protected"], false);
}

/// Go: `TestWorkloads_GroupAndDescriptionAreProjected`
#[tokio::test]
async fn group_and_description_are_projected() {
    let db = memory().await;
    seed_agent(&db, "online").await;
    seed_node(&db, "node-1", "agent-1-host").await;
    seed_service(
        &db,
        &ServiceSeed {
            labels: r#"{"runhold.group":"edge","runhold.description":"Public API"}"#,
            ..service("svc-1", "api", "api:stable", 1, 1)
        },
    )
    .await;
    seed_task(
        &db,
        &running_task("task-1", "svc-1", "node-1", "api:stable"),
    )
    .await;
    seed_container(
        &db,
        &ContainerSeed {
            labels: r#"{"runhold.group":"edge","runhold.description":"Reverse proxy"}"#,
            ..web("ctr-web-1", "media-web-1")
        },
    )
    .await;
    seed_container(&db, &solo("ctr-solo", "solo", "redis:7")).await;
    let all = by_name(&list(&db, "").await);
    for (name, group, description) in [
        ("api", "edge", "Public API"),
        ("web", "edge", "Reverse proxy"),
    ] {
        assert_eq!(all[name]["group"], group, "{name}");
        assert_eq!(all[name]["description"], description, "{name}");
    }
    assert!(all["solo"].get("group").is_none());
    assert!(all["solo"].get("description").is_none());
}

/// A standalone container labelled with `group`.
fn grouped<'seed>(id: &'seed str, name: &'seed str, labels: &'seed str) -> ContainerSeed<'seed> {
    ContainerSeed {
        labels,
        ..solo(id, name, "redis:7")
    }
}

fn facet(body: &Value, facet: &str) -> Vec<(String, u64)> {
    body["facets"][facet]
        .as_array()
        .expect("a facet")
        .iter()
        .map(|entry| {
            (
                entry["value"].as_str().expect("a value").to_owned(),
                entry["count"].as_u64().expect("a count"),
            )
        })
        .collect()
}

fn strings(value: &Value) -> Vec<String> {
    value
        .as_array()
        .expect("a list")
        .iter()
        .map(|entry| entry.as_str().expect("a string").to_owned())
        .collect()
}

/// Go: `TestWorkloads_GroupFilterAndGroupList`
#[tokio::test]
async fn group_filter_and_group_list() {
    let db = memory().await;
    seed_agent(&db, "online").await;
    seed_container(
        &db,
        &grouped("ctr-a", "alpha", r#"{"runhold.group":"edge"}"#),
    )
    .await;
    seed_container(
        &db,
        &grouped("ctr-b", "bravo", r#"{"runhold.group":"core"}"#),
    )
    .await;
    seed_container(&db, &solo("ctr-c", "charlie", "redis:7")).await;
    assert_eq!(strings(&list(&db, "").await["groups"]), ["core", "edge"]);
    let filtered = list(&db, "group=edge").await;
    assert_eq!(filtered["total"], 1);
    assert_eq!(names(&filtered), ["alpha"]);
    // Still whole under a filter, or selecting a group would be a one-way trip.
    assert_eq!(strings(&filtered["groups"]), ["core", "edge"]);
    // Exact: the label is opaque to Runhold.
    assert_eq!(list(&db, "group=edg").await["total"], 0);
}

/// Go: `TestWorkloads_FacetCountsIgnoreOnlyTheirOwnFilter`
#[tokio::test]
async fn facet_counts_ignore_only_their_own_filter() {
    let db = memory().await;
    seed_agent(&db, "online").await;
    seed_container(
        &db,
        &grouped("ctr-a", "alpha", r#"{"runhold.group":"edge"}"#),
    )
    .await;
    seed_container(
        &db,
        &grouped("ctr-b", "bravo", r#"{"runhold.group":"core"}"#),
    )
    .await;
    seed_container(&db, &solo("ctr-c", "charlie", "redis:7")).await;
    seed_container(
        &db,
        &ContainerSeed {
            project: "shop",
            service: "web",
            labels: r#"{"runhold.group":"edge"}"#,
            ..solo("ctr-w", "shop-web", "nginx:1")
        },
    )
    .await;
    // A one-item page too: the counts describe the matching set.
    let body = list(&db, "group=edge&type=standalone&limit=1").await;
    let pairs = |values: &[(&str, u64)]| -> Vec<(String, u64)> {
        values
            .iter()
            .map(|(value, count)| ((*value).to_owned(), *count))
            .collect()
    };
    assert_eq!(
        facet(&body, "groups"),
        pairs(&[("core", 1), ("edge", 1)]),
        "type applied, group not"
    );
    assert_eq!(
        facet(&body, "types"),
        pairs(&[("compose", 1), ("standalone", 1)]),
        "group applied, type not"
    );
    assert!(facet(&body, "projects").is_empty());
    assert_eq!(
        facet(&list(&db, "").await, "projects"),
        pairs(&[("shop", 1)])
    );
}

/// Go: `TestWorkloads_ProjectListIsNotLimitedToThePage`
#[tokio::test]
async fn project_list_is_not_limited_to_the_page() {
    let db = memory().await;
    seed_agent(&db, "online").await;
    for (id, name, project) in [
        ("ctr-a", "alpha-web", "alpha"),
        ("ctr-z", "zulu-web", "zulu"),
    ] {
        seed_container(
            &db,
            &ContainerSeed {
                project,
                ..web(id, name)
            },
        )
        .await;
    }
    let body = list(&db, "limit=1").await;
    assert_eq!(items(&body).len(), 1);
    assert_eq!(strings(&body["projects"]), ["alpha", "zulu"]);
    // Nor to the filter already applied.
    assert_eq!(
        strings(&list(&db, "project=alpha").await["projects"]),
        ["alpha", "zulu"]
    );
}

/// Go: `TestWorkloads_UpdateStateCarriesItsExplanation`
#[tokio::test]
async fn update_state_carries_its_explanation() {
    let db = memory().await;
    seed_agent(&db, "online").await;
    seed_node(&db, "node-1", "agent-1-host").await;
    // Digest-pinned: derivable without any image check having run.
    let pinned = "api@sha256:1111111111111111111111111111111111111111111111111111111111111111";
    seed_service(&db, &service("svc-1", "api", pinned, 1, 1)).await;
    seed_task(&db, &running_task("task-1", "svc-1", "node-1", pinned)).await;
    let body = list(&db, "").await;
    let item = &items(&body)[0];
    assert_eq!(item["updateState"], "pinned");
    assert!(
        !item["updateDecision"]
            .as_str()
            .unwrap_or_default()
            .is_empty()
    );
    assert!(!item["updateReason"].as_str().unwrap_or_default().is_empty());
}

/// Go: `TestWorkloads_NodesAreHostnames`
#[tokio::test]
async fn nodes_are_hostnames() {
    let db = memory().await;
    seed_agent(&db, "online").await;
    seed_node(&db, "node-1", "worker-alpha-01").await;
    seed_service(&db, &service("svc-1", "api", "api:stable", 1, 1)).await;
    seed_task(
        &db,
        &running_task("task-1", "svc-1", "node-1", "api:stable"),
    )
    .await;
    let body = list(&db, "").await;
    assert_eq!(strings(&items(&body)[0]["nodes"]), ["worker-alpha-01"]);
}

/// Go: `TestWorkloads_FailingServiceNamesTheNodeItLastRanOn`
#[tokio::test]
async fn failing_service_names_the_node_it_last_ran_on() {
    let db = memory().await;
    seed_agent(&db, "online").await;
    seed_node(&db, "node-old", "old-host").await;
    seed_node(&db, "node-ch7", "ch7").await;
    let base: Timestamp = "2026-10-16T12:00:00Z".parse().expect("a stamp");
    let minutes = |count| Some(base + SignedDuration::from_mins(count));
    seed_service(&db, &service("svc-fail", "broken", "broken:1", 1, 0)).await;
    for (id, node_id, current, desired, created) in [
        ("task-older", "node-old", "failed", "shutdown", 0),
        ("task-newest", "node-ch7", "failed", "shutdown", 1),
        // Swarm's replacement takes the failed attempt's slot and is the newest task in it.
        ("task-waiting", "", "pending", "running", 2),
    ] {
        seed_task(
            &db,
            &TaskSeed {
                current,
                desired,
                slot: Some(1),
                created_at: minutes(created),
                ..running_task(id, "svc-fail", node_id, "broken:1")
            },
        )
        .await;
    }
    seed_service(&db, &service("svc-live", "healthy", "healthy:1", 1, 1)).await;
    seed_task(
        &db,
        &running_task("task-live", "svc-live", "node-ch7", "healthy:1"),
    )
    .await;
    seed_task(
        &db,
        &TaskSeed {
            current: "shutdown",
            desired: "shutdown",
            ..running_task("task-moved", "svc-live", "node-old", "healthy:1")
        },
    )
    .await;
    // Scaled to zero on purpose: its retained task is history, not placement.
    seed_service(&db, &service("svc-zero", "parked", "parked:1", 0, 0)).await;
    seed_task(
        &db,
        &TaskSeed {
            current: "shutdown",
            desired: "shutdown",
            slot: Some(1),
            created_at: minutes(0),
            ..running_task("task-parked", "svc-zero", "node-old", "parked:1")
        },
    )
    .await;
    let all = by_name(&list(&db, "").await);
    assert_eq!(
        strings(&all["broken"]["nodes"]),
        ["ch7"],
        "the node of its newest attempt"
    );
    assert_eq!(
        strings(&all["healthy"]["nodes"]),
        ["ch7"],
        "only the live task's node"
    );
    assert!(strings(&all["parked"]["nodes"]).is_empty());
    // The node filter agrees with the card.
    assert_eq!(
        names(&list(&db, "node=node-ch7&sort=name").await),
        ["broken", "healthy"]
    );
    assert!(names(&list(&db, "node=node-old").await).is_empty());
}

/// Go: `TestWorkloads_SameProjectOnTwoAgentsStaysSeparate`
#[tokio::test]
async fn same_project_on_two_agents_stays_separate() {
    let db = memory().await;
    seed_named_agent(&db, "agent-1", "host-1", "online").await;
    seed_named_agent(&db, "agent-2", "host-2", "online").await;
    seed_container_on(&db, "agent-1", &web("ctr-a", "media-web-a")).await;
    seed_container_on(&db, "agent-2", &web("ctr-b", "media-web-b")).await;
    let body = list(&db, "").await;
    let listed = items(&body);
    assert_eq!(listed.len(), 2, "one per agent");
    assert_ne!(listed[0]["id"], listed[1]["id"]);
    for item in listed {
        assert_eq!(item["replicasRunning"], 1, "{item}");
    }
}

/// Go: `TestWorkloads_ProjectLabelOnlyIsStandalone`
#[tokio::test]
async fn project_label_only_is_standalone() {
    let db = memory().await;
    seed_agent(&db, "online").await;
    seed_container(
        &db,
        &ContainerSeed {
            project: "media",
            ..solo("ctr-project-only", "media-orphan", "nginx:1")
        },
    )
    .await;
    seed_container(
        &db,
        &ContainerSeed {
            service: "web",
            ..solo("ctr-service-only", "service-only", "nginx:1")
        },
    )
    .await;
    let body = list(&db, "").await;
    assert_eq!(items(&body).len(), 2);
    for item in items(&body) {
        assert_eq!(item["type"], "standalone", "{item}");
        assert!(item["project"].is_null(), "{item}");
    }
}

/// Go: `TestWorkloads_ChipFilteringSurvivesPagination`
#[tokio::test]
async fn chip_filtering_survives_pagination() {
    let db = memory().await;
    seed_agent(&db, "online").await;
    for (id, name, status) in [
        ("ctr-1", "alpha", "dead"),
        ("ctr-2", "beta", "dead"),
        ("ctr-3", "gamma", "running"),
        ("ctr-4", "delta", "running"),
    ] {
        seed_container(
            &db,
            &ContainerSeed {
                status,
                ..solo(id, name, "nginx:1")
            },
        )
        .await;
    }
    let page = list(&db, "chip=needsAttention&limit=1").await;
    assert_eq!(items(&page).len(), 1);
    assert_eq!(
        items(&page)[0]["status"],
        "failed",
        "the chip filters before the page is cut"
    );
    assert_eq!(page["total"], 2);
    assert_eq!(page["counts"]["all"], 4);
    assert_eq!(page["counts"]["needsAttention"], 2);
    let second = list(&db, "chip=needsAttention&limit=1&offset=1").await;
    assert_eq!(items(&second).len(), 1);
    assert_ne!(items(&second)[0]["id"], items(&page)[0]["id"]);
}

/// Go: `TestWorkloads_SwarmStackIsTheProject`
#[tokio::test]
async fn swarm_stack_is_the_project() {
    let db = memory().await;
    seed_agent(&db, "online").await;
    seed_service(
        &db,
        &ServiceSeed {
            stack: "edge",
            ..service("svc-api", "edge_api", "api:1", 1, 1)
        },
    )
    .await;
    seed_service(&db, &service("svc-loose", "loose", "api:1", 1, 1)).await;
    seed_container(&db, &web("ctr-web", "media-web-1")).await;
    let body = list(&db, "sort=project").await;
    assert_eq!(names(&body), ["edge_api", "web", "loose"]);
    assert_eq!(strings(&body["projects"]), ["edge", "media"]);
    let projects = facet(&body, "projects");
    assert!(projects.contains(&("edge".to_owned(), 1)));
    assert!(projects.contains(&("media".to_owned(), 1)));
    assert_eq!(names(&list(&db, "project=edge").await), ["edge_api"]);
}

/// Go: `TestWorkloads_SwarmCreatedAtIsTheServices`
#[tokio::test]
async fn swarm_created_at_is_the_services() {
    let db = memory().await;
    seed_agent(&db, "online").await;
    seed_service(
        &db,
        &ServiceSeed {
            created: "2026-04-02T09:30:00Z",
            ..service("svc-known", "known", "api:1", 1, 1)
        },
    )
    .await;
    seed_service(&db, &service("svc-unknown", "unknown", "api:1", 1, 1)).await;
    let all = by_name(&list(&db, "").await);
    assert_eq!(all["known"]["createdAt"], "2026-04-02T09:30:00Z");
    assert!(all["unknown"]["createdAt"].is_null());
}

/// One audit event against a target (`recordAction`).
async fn record_action(db: &SqlitePool, target_type: &str, target_id: &str, at: Timestamp) {
    let operation_id = format!("op-{target_type}-{target_id}-{}", at.as_second());
    crate::db::repo::audit_events::insert_audit_event(
        db,
        &crate::db::repo::audit_events::NewAuditEvent {
            operation_id: &operation_id,
            run_id: None,
            trigger: "manual",
            actor: "alice",
            target_type,
            target_id,
            target_name: None,
            node_id: None,
            action: "restart",
            prev_state: None,
            result: "success",
            error_details: None,
            started_at: at,
            ended_at: None,
            outcome: None,
        },
    )
    .await
    .expect("record audit event");
}

/// Go: `TestWorkloads_SortByLastAction`
#[tokio::test]
async fn sort_by_last_action() {
    let db = memory().await;
    seed_agent(&db, "online").await;
    seed_service(&db, &service("svc-own", "own-action", "api:1", 1, 1)).await;
    seed_service(&db, &service("svc-task", "task-action", "api:1", 1, 1)).await;
    seed_task(
        &db,
        &TaskSeed {
            container: "ctr-task-1",
            ..running_task("task-1", "svc-task", "", "api:1")
        },
    )
    .await;
    seed_container(&db, &web("ctr-web", "media-web-1")).await;
    seed_container(&db, &solo("ctr-solo", "untouched", "redis:7")).await;
    let base: Timestamp = "2026-03-01T12:00:00Z".parse().expect("a stamp");
    let hours = |count| base + SignedDuration::from_hours(count);
    record_action(&db, "service", "svc-own", base).await;
    record_action(&db, "service", "svc-task", hours(-1)).await;
    record_action(&db, "container", "ctr-task-1", hours(2)).await;
    record_action(&db, "container", "ctr-web", hours(1)).await;
    let body = list(&db, "sort=lastAction").await;
    assert_eq!(
        names(&body),
        ["task-action", "web", "own-action", "untouched"]
    );
}

/// A job's completions as `docker service ls` reads them (`0/1 (1/1 completed)`), not the 0/1,
/// or 0/0 for a global job, its replica counts read alone (QA-160). The completed count is the
/// daemon's for the current run, so an earlier run's completed tasks do not count; a replicated
/// job's total is its desired count, and a global job's adds the completed to the daemon's
/// remaining nodes.
#[tokio::test]
async fn a_job_reads_its_completions() {
    type Case<'case> = (
        &'case str,
        &'case str,
        i64,
        Option<i64>,
        &'case [(&'case str, &'case str)],
        (i64, i64),
    );
    let cases: [Case<'_>; 5] = [
        (
            "finished replicated job",
            "replicated-job",
            1,
            Some(1),
            &[("node-1", "complete")],
            (1, 1),
        ),
        (
            "a re-run does not count the earlier run's tasks",
            "replicated-job",
            3,
            Some(0),
            &[
                ("node-1", "complete"),
                ("node-1", "complete"),
                ("node-1", "complete"),
                ("node-1", "running"),
            ],
            (0, 3),
        ),
        (
            "finished global job",
            "global-job",
            0,
            Some(2),
            &[("node-1", "complete"), ("node-2", "complete")],
            (2, 2),
        ),
        (
            "global job with a node left",
            "global-job",
            1,
            Some(1),
            &[("node-1", "complete"), ("node-2", "running")],
            (1, 2),
        ),
        (
            "a row collected before the count",
            "replicated-job",
            1,
            None,
            &[("node-1", "complete")],
            (0, 1),
        ),
    ];
    for (name, mode, desired, completed_tasks, tasks, (completed, total)) in cases {
        let db = memory().await;
        seed_agent(&db, "online").await;
        seed_node(&db, "node-1", "castor").await;
        seed_node(&db, "node-2", "pollux").await;
        seed_service(
            &db,
            &ServiceSeed {
                mode,
                ..service("svc-job", "backup-runner", "backup:2", desired, 0)
            },
        )
        .await;
        sqlx::query("UPDATE services SET completed_tasks = ? WHERE service_id = 'svc-job'")
            .bind(completed_tasks)
            .execute(&db)
            .await
            .expect("set the daemon's completed count");
        for (index, (node, current)) in tasks.iter().enumerate() {
            seed_task(
                &db,
                &TaskSeed {
                    current,
                    desired: "complete",
                    ..running_task(&format!("task-{index}"), "svc-job", node, "backup:2")
                },
            )
            .await;
        }
        let body = list(&db, "").await;
        let item = &items(&body)[0];
        assert_eq!(
            item["jobProgress"]["completed"], completed,
            "{name}: {item}"
        );
        assert_eq!(item["jobProgress"]["total"], total, "{name}: {item}");
    }
}

/// A service that is not a job carries no completions.
#[tokio::test]
async fn a_service_that_is_not_a_job_has_no_job_progress() {
    let db = memory().await;
    seed_agent(&db, "online").await;
    seed_service(&db, &service("svc-web", "web", "nginx:1", 2, 2)).await;
    let body = list(&db, "").await;
    assert!(items(&body)[0].get("jobProgress").is_none(), "{body}");
}
