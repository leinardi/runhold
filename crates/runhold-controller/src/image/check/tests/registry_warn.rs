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

//! The unmatched-registry-host warning (`registry_warn_test.go`): which registries a tracked
//! service or container counts with, and that every failure is a warning only.

use sqlx::SqlitePool;

use crate::auth::tests::capture_logs;
use crate::db::repo::containers::{self, UpsertContainer};
use crate::db::repo::services::{self, UpsertService};
use crate::db::testing::memory;
use crate::image::check::warn_unmatched_registry_hosts;

const UNMATCHED: &str = "configured registry host matches no tracked image";
const FAILED: &str = "check configured registry hosts against tracked images failed";

fn hosts(names: &[&str]) -> Vec<String> {
    names.iter().map(|&name| name.to_owned()).collect()
}

/// A service running `image_ref`, with `labels` and a spec-level declared image when given.
async fn insert_service(
    db: &SqlitePool,
    image_ref: &str,
    labels: Option<&str>,
    declared_image_ref: Option<&str>,
) {
    let service = UpsertService {
        service_id: "s1".to_owned(),
        name: "s1".to_owned(),
        mode: "replicated".to_owned(),
        image_ref: image_ref.to_owned(),
        labels: labels.map(str::to_owned),
        declared_image_ref: declared_image_ref.map(str::to_owned),
        collected_at: "2026-11-18T10:00:00Z".to_owned(),
        ..UpsertService::default()
    };
    services::upsert_service_rows(db, &service)
        .await
        .expect("upsert the service");
}

/// The warnings `hosts` produce against `db`.
async fn warnings(db: &SqlitePool, configured: &[&str]) -> String {
    let (logs, _guard) = capture_logs();
    warn_unmatched_registry_hosts(db, &hosts(configured)).await;
    logs.text()
}

/// Go: `TestWarnUnmatchedRegistryHosts_WarnsOnUnmatchedHost`
///
/// A configured host no tracked image uses (a typo) is warned about.
#[tokio::test]
async fn warn_unmatched_registry_hosts_warns_on_unmatched_host() {
    let db = memory().await;
    insert_service(&db, "nginx:latest", None, None).await;

    let logs = warnings(&db, &["ghrc.io"]).await;

    assert!(logs.contains(UNMATCHED), "logs = {logs}");
    assert!(
        logs.contains("ghrc.io"),
        "the warning names the host: {logs}"
    );
}

/// Go: `TestWarnUnmatchedRegistryHosts_NoWarningWhenMatched`
///
/// A host a tracked service uses is not warned about.
#[tokio::test]
async fn warn_unmatched_registry_hosts_no_warning_when_matched() {
    let db = memory().await;
    insert_service(&db, "ghcr.io/acme/app:latest", None, None).await;

    let logs = warnings(&db, &["ghcr.io"]).await;

    assert!(!logs.contains(UNMATCHED), "logs = {logs}");
}

/// Go: `TestWarnUnmatchedRegistryHosts_DockerHubAliasMatches`
///
/// A Docker Hub alias matches a bare reference, which resolves to Docker Hub.
#[tokio::test]
async fn warn_unmatched_registry_hosts_docker_hub_alias_matches() {
    let db = memory().await;
    insert_service(&db, "nginx:latest", None, None).await;

    let logs = warnings(&db, &["index.docker.io"]).await;

    assert!(!logs.contains(UNMATCHED), "logs = {logs}");
}

/// Go: `TestWarnUnmatchedRegistryHosts_NoServicesTrackedYet_WarnsAnyway`
///
/// With nothing tracked yet, every configured host is reported unmatched.
#[tokio::test]
async fn warn_unmatched_registry_hosts_no_services_tracked_yet_warns_anyway() {
    let db = memory().await;

    let logs = warnings(&db, &["ghrc.io"]).await;

    assert!(logs.contains(UNMATCHED), "logs = {logs}");
}

/// Go: `TestWarnUnmatchedRegistryHosts_DeclaredImageLabelOverridesRegistry`
///
/// A service counts with both its raw registry and the one its `runhold.declared-image` label
/// points the check at; neither replaces the other.
#[tokio::test]
async fn warn_unmatched_registry_hosts_declared_image_label_overrides_registry() {
    let db = memory().await;
    insert_service(
        &db,
        "nginx:latest",
        Some(r#"{"runhold.declared-image":"ghcr.io/acme/app:latest"}"#),
        None,
    )
    .await;

    let logs = warnings(&db, &["ghcr.io", "docker.io"]).await;

    assert!(!logs.contains(UNMATCHED), "logs = {logs}");
}

/// Go: `TestWarnUnmatchedRegistryHosts_DeclaredImageLabelOverride_UnrelatedHostStillWarns`
///
/// A host that is neither the raw nor the override registry still warns.
#[tokio::test]
async fn warn_unmatched_registry_hosts_declared_image_label_override_unrelated_host_still_warns() {
    let db = memory().await;
    insert_service(
        &db,
        "nginx:latest",
        Some(r#"{"runhold.declared-image":"ghcr.io/acme/app:latest"}"#),
        None,
    )
    .await;

    let logs = warnings(&db, &["quay.io"]).await;

    assert!(logs.contains(UNMATCHED), "logs = {logs}");
}

/// Go: `TestWarnUnmatchedRegistryHosts_DeclaredImageRefSpecOverridesRegistry`
///
/// The spec-level declared image counts the same as the label.
#[tokio::test]
async fn warn_unmatched_registry_hosts_declared_image_ref_spec_overrides_registry() {
    let db = memory().await;
    insert_service(&db, "nginx:latest", None, Some("ghcr.io/acme/app:latest")).await;

    let logs = warnings(&db, &["ghcr.io"]).await;

    assert!(!logs.contains(UNMATCHED), "logs = {logs}");
}

/// Go: `TestWarnUnmatchedRegistryHosts_ContainerOnlyRegistryMatches`
///
/// A registry only a standalone or Compose container uses is a match.
#[tokio::test]
async fn warn_unmatched_registry_hosts_container_only_registry_matches() {
    let db = memory().await;
    let container = UpsertContainer {
        container_id: "c1".to_owned(),
        name: "c1".to_owned(),
        image_ref: "ghcr.io/acme/app:latest".to_owned(),
        status: "running".to_owned(),
        collected_at: "2026-11-18T10:00:00Z".to_owned(),
        ..UpsertContainer::default()
    };
    containers::upsert_container(&db, &container)
        .await
        .expect("upsert the container");

    let logs = warnings(&db, &["ghcr.io"]).await;

    assert!(!logs.contains(UNMATCHED), "logs = {logs}");
}

/// Go: `TestWarnUnmatchedRegistryHosts_ListServicesError`
///
/// A failing service read is a warning, never a refusal.
#[tokio::test]
async fn warn_unmatched_registry_hosts_list_services_error() {
    let db = memory().await;
    sqlx::query("DROP TABLE services")
        .execute(&db)
        .await
        .expect("drop the services so listing them fails");

    let logs = warnings(&db, &["ghrc.io"]).await;

    assert!(logs.contains(FAILED), "logs = {logs}");
}

/// Go: `TestWarnUnmatchedRegistryHosts_ListContainersError`
///
/// A failing container read is a warning, never a refusal.
#[tokio::test]
async fn warn_unmatched_registry_hosts_list_containers_error() {
    let db = memory().await;
    sqlx::query("DROP TABLE containers")
        .execute(&db)
        .await
        .expect("drop the containers so listing them fails");

    let logs = warnings(&db, &["ghrc.io"]).await;

    assert!(logs.contains(FAILED), "logs = {logs}");
}

/// Go: `TestWarnUnmatchedRegistryHosts_NoHostsConfigured`
///
/// With no configured host nothing is logged at all.
#[tokio::test]
async fn warn_unmatched_registry_hosts_no_hosts_configured() {
    let db = memory().await;
    insert_service(&db, "nginx:latest", None, None).await;

    let logs = warnings(&db, &[]).await;

    assert!(logs.is_empty(), "logs = {logs}");
}
