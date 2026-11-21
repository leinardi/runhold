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

//! The registry's digest beside the running one (`remote_digest_test.go`).

use super::*;
use crate::db::testing::memory;

/// One successful check of `image_ref` on `linux/amd64` (`seedCheck`).
async fn seed_check(db: &SqlitePool, image_ref: &str, remote_digest: &str, index_digest: &str) {
    let now = now().as_second();
    sqlx::query(
        "INSERT INTO image_checks (image_ref, platform, remote_digest, index_digest, \
         last_check_at, last_success_at) VALUES (?, 'linux/amd64', ?, ?, ?, ?)",
    )
    .bind(image_ref)
    .bind((!remote_digest.is_empty()).then_some(remote_digest))
    .bind((!index_digest.is_empty()).then_some(index_digest))
    .bind(now)
    .bind(now)
    .execute(db)
    .await
    .unwrap_or_else(|error| panic!("seed image check {image_ref}: {error}"));
}

/// Go: `TestWorkloads_RemoteDigestComesFromTheCheck`
#[tokio::test]
async fn remote_digest_comes_from_the_check() {
    let db = memory().await;
    seed_agent(&db, "online").await;
    seed_service(
        &db,
        &ServiceSeed {
            id: "svc-1",
            name: "api",
            image: "api:1.2.3",
            desired: 1,
            running: 1,
            ..ServiceSeed::default()
        },
    )
    .await;
    let running = |id, name, image| ContainerSeed {
        id,
        name,
        image,
        status: "running",
        ..ContainerSeed::default()
    };
    seed_container(
        &db,
        &ContainerSeed {
            project: "media",
            service: "web",
            ..running("ctr-web-1", "media-web-1", "nginx:1")
        },
    )
    .await;
    seed_container(&db, &running("ctr-solo", "solo", "redis:7")).await;
    seed_check(&db, "api:1.2.3", "sha256:aaaa", "").await;
    seed_check(&db, "nginx:1", "sha256:bbbb", "").await;

    let body = list(&db, "").await;
    let want = HashMap::from([("api", "sha256:aaaa"), ("web", "sha256:bbbb"), ("solo", "")]);
    assert_eq!(items(&body).len(), want.len(), "{:?}", names(&body));
    for item in items(&body) {
        let name = item["name"].as_str().expect("a name");
        assert_eq!(
            item["remoteDigest"].as_str().unwrap_or_default(),
            want[name],
            "{name}"
        );
    }
}

/// Go: `TestWorkloads_RepoDigestOnTheIndexReadsCurrentAndUniform`
#[tokio::test]
async fn repo_digest_on_the_index_reads_current_and_uniform() {
    const PLATFORM_DIGEST: &str =
        "sha256:1111111111111111111111111111111111111111111111111111111111111111";
    const INDEX_DIGEST: &str =
        "sha256:2222222222222222222222222222222222222222222222222222222222222222";
    let db = memory().await;
    seed_agent(&db, "online").await;
    let on_index = format!("nginx@{INDEX_DIGEST}");
    let on_mirror = format!("mirror.example/nginx@{INDEX_DIGEST}");
    for (id, name, digest) in [
        ("ctr-web-1", "media-web-1", &on_index),
        ("ctr-web-2", "media-web-2", &on_mirror),
    ] {
        seed_container(
            &db,
            &ContainerSeed {
                id,
                name,
                project: "media",
                service: "web",
                image: "nginx:1",
                status: "running",
                image_digest: digest,
                ..ContainerSeed::default()
            },
        )
        .await;
    }
    seed_check(&db, "nginx:1", PLATFORM_DIGEST, INDEX_DIGEST).await;

    let body = list(&db, "").await;
    assert_eq!(items(&body).len(), 1, "{:?}", names(&body));
    let workload = &items(&body)[0];
    assert_eq!(workload["imageState"], "uniform");
    assert_eq!(workload["imageDigest"], INDEX_DIGEST, "the bare digest");
    assert_eq!(workload["updateState"], "current");
}
