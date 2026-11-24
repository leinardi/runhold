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

//! The service reads (`internal/api/services`: `handler_test.go`, `release_test.go`, and the
//! timeline below), and every body of a Go run over the same rows, byte for byte.

mod actions;
mod bodies;
mod mutations;
mod refresh;
mod timeline;

use runhold_protocol::labels::Defaults;
use serde_json::Value;
use sqlx::SqlitePool;

use super::Handler;
use crate::api::testing::{Read, read};
use crate::db::repo::service_update_transitions::{
    InsertServiceUpdateTransition, insert_service_update_transition,
};
use crate::db::testing::memory;

/// The handlers over `db` with the built-in label defaults (`services.New` with no checker).
pub(super) fn handler(db: &SqlitePool) -> Handler {
    Handler::new(
        db.clone(),
        Defaults::default(),
        crate::api::testing::idle_reader(db),
        crate::hub::testing::test_clock(),
    )
}

/// Runs `statement` on `db`.
pub(super) async fn exec(db: &SqlitePool, statement: &str) {
    sqlx::query(sqlx::AssertSqlSafe(statement.to_owned()))
        .execute(db)
        .await
        .unwrap_or_else(|error| panic!("seed: {error}\n{statement}"));
}

/// A service row (`apitest.SeedService`): `columns` and `values` add to the ID, name and
/// reference.
pub(super) async fn seed_service(
    db: &SqlitePool,
    service_id: &str,
    name: &str,
    image_ref: &str,
    extra: &[(&str, &str)],
) {
    let mut columns = String::from("service_id, name, mode, image_ref, collected_at");
    let mut values =
        format!("'{service_id}', '{name}', 'replicated', '{image_ref}', '2026-01-02T15:00:00Z'");
    for (column, value) in extra {
        columns.push_str(", ");
        columns.push_str(column);
        values.push_str(", ");
        values.push_str(value);
    }
    exec(
        db,
        &format!("INSERT INTO services ({columns}) VALUES ({values})"),
    )
    .await;
}

/// A node row (`apitest.SeedNode`).
pub(super) async fn seed_node(db: &SqlitePool, node_id: &str, hostname: &str) {
    exec(
        db,
        &format!(
            "INSERT INTO nodes (node_id, hostname, role, availability, status, engine_version, os, \
             arch) VALUES ('{node_id}', '{hostname}', 'worker', 'active', 'ready', '27.4.0', \
             'linux', 'x86_64')"
        ),
    )
    .await;
}

/// One image check row (`UpsertImageCheck`); `failure` is the class and its detail.
pub(super) async fn seed_check(
    db: &SqlitePool,
    image_ref: &str,
    platform: &str,
    remote_digest: Option<&str>,
    failure: Option<(&str, &str)>,
) {
    sqlx::query(
        "INSERT INTO image_checks (image_ref, platform, remote_digest, failure_class, \
         failure_detail, last_check_at, last_success_at) VALUES (?, ?, ?, ?, ?, 1, ?)",
    )
    .bind(image_ref)
    .bind(platform)
    .bind(remote_digest)
    .bind(failure.map(|(class, _)| class))
    .bind(failure.map(|(_, detail)| detail))
    .bind(failure.is_none().then_some(1_i64))
    .execute(db)
    .await
    .expect("seed image check");
}

/// One rollout transition at `2026-01-02T15:00:00Z` plus `minutes`.
pub(super) async fn seed_transition(
    db: &SqlitePool,
    service_id: &str,
    state: &str,
    previous: &str,
    message: &str,
    minutes: i64,
) {
    let base: jiff::Timestamp = "2026-01-02T15:00:00Z".parse().expect("a stamp");
    insert_service_update_transition(
        db,
        &InsertServiceUpdateTransition {
            service_id: service_id.to_owned(),
            state: state.to_owned(),
            previous_state: previous.to_owned(),
            message: message.to_owned(),
            occurred_at: base + jiff::SignedDuration::from_mins(minutes),
        },
    )
    .await
    .expect("seed transition");
}

/// `GET /api/services` with `query`, answered 200.
pub(super) async fn list(handler: &Handler, query: Option<&str>) -> Value {
    let answer = read(handler.list(query).await).await;
    assert_eq!(answer.status, 200, "{}", answer.body);
    answer.json()
}

/// `GET /api/services/{id}`.
pub(super) async fn get(handler: &Handler, service_id: &str) -> Read {
    read(handler.get(service_id).await).await
}

/// The listed items by service name.
fn by_name(body: &Value) -> std::collections::HashMap<String, Value> {
    body["items"]
        .as_array()
        .expect("items")
        .iter()
        .map(|item| {
            (
                item["name"].as_str().expect("a name").to_owned(),
                item.clone(),
            )
        })
        .collect()
}

/// The only listed item.
fn only_item(body: &Value) -> &Value {
    let items = body["items"].as_array().expect("items");
    assert_eq!(items.len(), 1, "{body}");
    &items[0]
}

/// Go: `TestServicesList_Empty`
#[tokio::test]
async fn services_list_empty() {
    let db = memory().await;
    let body = list(&handler(&db), None).await;
    assert_eq!(body["total"], 0);
}

/// Go: `TestServicesGet_NotFound`
#[tokio::test]
async fn services_get_not_found() {
    let db = memory().await;
    assert_eq!(get(&handler(&db), "nonexistent").await.status, 404);
}

/// Go: `TestServicesList_WithData`
#[tokio::test]
async fn services_list_with_data() {
    let db = memory().await;
    seed_service(&db, "svc-1", "web", "nginx:latest", &[]).await;
    seed_check(
        &db,
        "nginx:latest",
        "linux/amd64",
        Some("sha256:remote"),
        None,
    )
    .await;
    let body = list(&handler(&db), None).await;
    assert_eq!(body["total"], 1);
    assert_eq!(body["items"][0]["serviceId"], "svc-1");
    assert_eq!(body["items"][0]["remoteDigest"], "sha256:remote");
}

/// Go: `TestServicesList_MixedPlatformFailure_WorstStateWins`
#[tokio::test]
async fn services_list_mixed_platform_failure_worst_state_wins() {
    let db = memory().await;
    seed_service(
        &db,
        "svc-mixed-platform",
        "app",
        "ghcr.io/org/app:latest",
        &[],
    )
    .await;
    seed_check(
        &db,
        "ghcr.io/org/app:latest",
        "linux/amd64",
        Some("sha256:amd64success0000000000000000000000000000"),
        None,
    )
    .await;
    seed_check(
        &db,
        "ghcr.io/org/app:latest",
        "linux/arm64",
        None,
        Some(("no_credential", r#"no credential configured for "ghcr.io""#)),
    )
    .await;
    let body = list(&handler(&db), None).await;
    assert_eq!(
        only_item(&body)["updateState"],
        "no-credential",
        "arm64's failure must win over amd64's same-scan success"
    );
}

/// Go: `TestServicesList_SemverPinnedState`
#[tokio::test]
async fn services_list_semver_pinned_state() {
    let db = memory().await;
    seed_service(&db, "svc-semver", "app", "nginx:1.27.3", &[]).await;
    let body = list(&handler(&db), None).await;
    assert_eq!(body["total"], 1);
    assert_eq!(body["items"][0]["updateState"], "semver-pinned");
    assert_eq!(body["items"][0]["policySource"], "inferred");
}

/// Go: `TestServicesList_GroupAndDescriptionAreLifted`
#[tokio::test]
async fn services_list_group_and_description_are_lifted() {
    let db = memory().await;
    seed_service(
        &db,
        "svc-grouped",
        "proxy",
        "traefik:3",
        &[(
            "labels",
            r#"'{"runhold.group":"edge","runhold.description":"Internal reverse proxy"}'"#,
        )],
    )
    .await;
    seed_service(&db, "svc-plain", "worker", "worker:1", &[]).await;
    let items = by_name(&list(&handler(&db), None).await);
    assert_eq!(items["proxy"]["group"], "edge");
    assert_eq!(items["proxy"]["description"], "Internal reverse proxy");
    // Omitted rather than null or empty: a service with no group is not in a group named "".
    assert!(items["worker"].get("group").is_none());
    assert!(items["worker"].get("description").is_none());
}

/// Go: `TestServicesList_CreatedAtIsSwarmsOwnOrNull`
#[tokio::test]
async fn services_list_created_at_is_swarms_own_or_null() {
    let db = memory().await;
    seed_service(
        &db,
        "svc-known",
        "proxy",
        "traefik:3",
        &[("created_at", "'2026-04-02T09:30:00Z'")],
    )
    .await;
    seed_service(&db, "svc-unknown", "worker", "worker:1", &[]).await;
    let handler = handler(&db);
    let items = by_name(&list(&handler, None).await);
    assert_eq!(items["proxy"]["createdAt"], "2026-04-02T09:30:00Z");
    // Present and null: unknown is not the collection time.
    assert_eq!(items["worker"].get("createdAt"), Some(&Value::Null));
    let detail = get(&handler, "svc-known").await;
    assert_eq!(detail.status, 200);
    assert_eq!(detail.json()["createdAt"], "2026-04-02T09:30:00Z");
}

/// Go: `TestServicesList_PinnedBaseWithFloatingOverride_ChecksOverride`
#[tokio::test]
async fn services_list_pinned_base_with_floating_override_checks_override() {
    let db = memory().await;
    seed_service(
        &db,
        "svc-pinned-override",
        "app",
        "nginx@sha256:aaaa1111aaaa1111aaaa1111aaaa1111aaaa1111aaaa1111aaaa1111aaaa1111",
        &[(
            "labels",
            r#"'{"runhold.declared-image":"ghcr.io/org/app:latest"}'"#,
        )],
    )
    .await;
    seed_check(
        &db,
        "ghcr.io/org/app:latest",
        "linux/amd64",
        None,
        Some(("no_credential", r#"no credential configured for "ghcr.io""#)),
    )
    .await;
    let body = list(&handler(&db), None).await;
    assert_eq!(only_item(&body)["updateState"], "no-credential");
}

/// Go: `TestServicesList_FloatingBaseWithPinnedOverride_ClassifiesPinned`
#[tokio::test]
async fn services_list_floating_base_with_pinned_override_classifies_pinned() {
    let db = memory().await;
    let override_ref =
        "ghcr.io/org/app@sha256:bbbb2222bbbb2222bbbb2222bbbb2222bbbb2222bbbb2222bbbb2222bbbb2222";
    seed_service(
        &db,
        "svc-floating-pinned-override",
        "app",
        "nginx:latest",
        &[(
            "labels",
            &format!(r#"'{{"runhold.declared-image":"{override_ref}"}}'"#),
        )],
    )
    .await;
    let body = list(&handler(&db), None).await;
    assert_eq!(only_item(&body)["updateState"], "pinned");
}

/// Go: `TestServicesList_MonitorOnlyWithFailure_SurfacesFailureNotMonitor`
#[tokio::test]
async fn services_list_monitor_only_with_failure_surfaces_failure_not_monitor() {
    let db = memory().await;
    seed_service(
        &db,
        "svc-monitor-fail",
        "app",
        "ghcr.io/org/app:latest",
        &[("labels", r#"'{"runhold.update":"monitor-only"}'"#)],
    )
    .await;
    seed_check(
        &db,
        "ghcr.io/org/app:latest",
        "linux/amd64",
        None,
        Some(("no_credential", r#"no credential configured for "ghcr.io""#)),
    )
    .await;
    let body = list(&handler(&db), None).await;
    assert_eq!(
        only_item(&body)["updateState"],
        "no-credential",
        "monitor-only must not mask a recorded failure"
    );
}

/// Go: `TestServicesList_DeclaredImageLabelOverride_ReasonNamesOverrideHost`
#[tokio::test]
async fn services_list_declared_image_label_override_reason_names_override_host() {
    let db = memory().await;
    seed_service(
        &db,
        "svc-declared-override",
        "app",
        "nginx:latest",
        &[(
            "labels",
            r#"'{"runhold.declared-image":"ghcr.io/org/app:stable"}'"#,
        )],
    )
    .await;
    seed_check(
        &db,
        "ghcr.io/org/app:stable",
        "linux/amd64",
        None,
        Some(("no_credential", r#"no credential configured for "ghcr.io""#)),
    )
    .await;
    let body = list(&handler(&db), None).await;
    let reason = only_item(&body)["reason"]
        .as_str()
        .unwrap_or_default()
        .to_owned();
    assert!(reason.contains("ghcr.io"), "{reason}");
    assert!(!reason.contains(r#""docker.io""#), "{reason}");
}

/// Go: `TestServicesGet_ForensicsRollbackAndFailures`
#[tokio::test]
async fn services_get_forensics_rollback_and_failures() {
    let db = memory().await;
    seed_node(&db, "node-1", "pollux").await;
    seed_service(
        &db,
        "svc-rollback",
        "web",
        "nginx:1.27",
        &[
            ("update_state", "'rollback_started'"),
            ("update_msg", "'update failed: task rejected'"),
            ("update_started_at", "'2026-01-02T15:04:05Z'"),
            ("previous_image", "'nginx:1.26'"),
        ],
    )
    .await;
    exec(
        &db,
        "INSERT INTO tasks (task_id, service_id, node_id, image_ref, current_state, desired_state, \
         error, collected_at) VALUES ('task-1', 'svc-rollback', 'node-1', 'nginx:1.27', \
         'rejected', 'running', 'task rejected: healthcheck failed', '2026-01-02T15:04:10Z')",
    )
    .await;
    let answer = get(&handler(&db), "svc-rollback").await;
    assert_eq!(answer.status, 200);
    let forensics = &answer.json()["forensics"];
    assert_eq!(forensics["rollback"], true);
    assert_eq!(forensics["rollbackPhase"], "started");
    assert_eq!(forensics["updateState"], "rollback_started");
    assert_eq!(forensics["previousImage"], "nginx:1.26");
    let failures = forensics["failures"].as_array().expect("failures");
    assert_eq!(failures.len(), 1);
    assert_eq!(failures[0]["node"], "pollux", "hostname, not raw node ID");
    assert_eq!(failures[0]["task"], "task-1");
}

/// Go: `TestServicesGet_ForensicsTransitions`
#[tokio::test]
async fn services_get_forensics_transitions() {
    let db = memory().await;
    seed_service(
        &db,
        "svc-transitions",
        "web",
        "nginx:1.27",
        &[("update_state", "'rollback_completed'")],
    )
    .await;
    let steps = [
        ("updating", "", ""),
        ("paused", "updating", "update paused due to failure"),
        ("rollback_started", "paused", ""),
        ("rollback_completed", "rollback_started", ""),
    ];
    for (minutes, (state, previous, message)) in (0..).zip(steps) {
        seed_transition(&db, "svc-transitions", state, previous, message, minutes).await;
    }
    let answer = get(&handler(&db), "svc-transitions").await;
    assert_eq!(answer.status, 200);
    let body = answer.json();
    let transitions = body["forensics"]["transitions"]
        .as_array()
        .expect("transitions");
    assert_eq!(transitions.len(), steps.len());
    // Newest first: what just happened, then what led to it.
    assert_eq!(transitions[0]["state"], "rollback_completed");
    assert_eq!(transitions[0]["previousState"], "rollback_started");
    assert_eq!(transitions[2]["state"], "paused");
    assert_eq!(transitions[2]["message"], "update paused due to failure");
    // The first state ever seen has nothing before it.
    assert!(transitions[3].get("previousState").is_none());
}

/// Go: `TestServicesGet_ForensicsTransitionsCapped`
#[tokio::test]
async fn services_get_forensics_transitions_capped() {
    let db = memory().await;
    seed_service(
        &db,
        "svc-many",
        "web",
        "nginx:1.27",
        &[("update_state", "'completed'")],
    )
    .await;
    for index in 0..12 {
        seed_transition(&db, "svc-many", &format!("state-{index:02}"), "", "", index).await;
    }
    // Docker reporting no update status: not a step, and not rendered.
    seed_transition(&db, "svc-many", "", "", "", 20).await;
    let body = get(&handler(&db), "svc-many").await.json();
    let transitions = body["forensics"]["transitions"]
        .as_array()
        .expect("transitions");
    assert_eq!(transitions.len(), 9, "10 read, the stateless one dropped");
    assert_eq!(transitions[0]["state"], "state-11");
    assert_eq!(transitions[8]["state"], "state-03", "the tenth-newest row");
}

/// Go: `TestServicesList_OmitsTransitions`
#[tokio::test]
async fn services_list_omits_transitions() {
    let db = memory().await;
    seed_service(
        &db,
        "svc-transitions",
        "web",
        "nginx:1.27",
        &[("update_state", "'completed'")],
    )
    .await;
    seed_transition(&db, "svc-transitions", "completed", "", "", 0).await;
    let body = list(&handler(&db), None).await;
    assert!(only_item(&body)["forensics"].get("transitions").is_none());
}

/// Go: `TestServicesList_ReleasePerTargetPolicy`
#[tokio::test]
async fn services_list_release_per_target_policy() {
    let db = memory().await;
    let seeds = [
        ("svc-off", r#"'{"runhold.release-check":"off"}'"#),
        ("svc-labeled", r#"'{"runhold.release-check":"semver"}'"#),
        ("svc-default", "NULL"),
    ];
    for (service_id, labels) in seeds {
        seed_service(
            &db,
            service_id,
            service_id,
            "nginx:1.2.3",
            &[("labels", labels)],
        )
        .await;
    }
    exec(
        &db,
        r#"INSERT INTO image_release_checks (image_ref, repository, running_tag, status,
           latest_major, candidates_json, checked_at, last_success_at) VALUES ('nginx:1.2.3',
           'index.docker.io/library/nginx', '1.2.3', 'major-available', '2.0.0',
           '[{"tag":"2.0.0","kind":"major"}]', 1763460000, 1763460000)"#,
    )
    .await;
    let items = by_name(&list(&handler(&db), None).await);
    for (service_id, status, source) in [
        ("svc-off", "disabled", "label"),
        ("svc-labeled", "major-available", "label"),
        ("svc-default", "major-available", "default"),
    ] {
        let release = &items[service_id]["release"];
        assert_eq!(release["status"], status, "{service_id}");
        assert_eq!(release["policySource"], source, "{service_id}");
    }
    // The overlay follows the same policy.
    assert_ne!(items["svc-off"]["updateState"], "major-available");
}
