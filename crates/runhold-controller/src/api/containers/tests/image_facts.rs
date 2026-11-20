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

//! The image facts (`image_facts_test.go`): both keys always sent, a damaged stored value never
//! echoed back, half a platform no platform.

use serde_json::Value;
use sqlx::SqlitePool;

use super::{get, handler, list, seed_container};
use crate::db::repo::containers::UpsertContainer;
use crate::db::testing::memory;

/// What a damaged `repo_digests_json` could hold; its marker must never reach a body.
const MALFORMED_DIGESTS: &str = r#"{"damaged-marker": ["#;

/// One seeded container and the two fields it must serialize to (`imageFactsCase`).
struct Case {
    name: &'static str,
    container: UpsertContainer,
    want_repo_digests: &'static str,
    want_platform: &'static str,
}

fn cases() -> Vec<Case> {
    let container =
        |id: &str, digests: Option<&str>, os: Option<&str>, arch: Option<&str>| UpsertContainer {
            container_id: id.to_owned(),
            image_ref: "nginx:1.27".to_owned(),
            status: "running".to_owned(),
            repo_digests_json: digests.map(str::to_owned),
            platform_os: os.map(str::to_owned),
            platform_arch: arch.map(str::to_owned),
            ..UpsertContainer::default()
        };
    vec![
        Case {
            name: "populated",
            container: container(
                "ctr-populated",
                Some(r#"["nginx@sha256:aaa","mirror.example/nginx@sha256:aaa"]"#),
                Some("linux"),
                Some("arm64"),
            ),
            want_repo_digests: r#"["nginx@sha256:aaa","mirror.example/nginx@sha256:aaa"]"#,
            want_platform: r#""linux/arm64""#,
        },
        Case {
            name: "null columns",
            container: container("ctr-null", None, None, None),
            want_repo_digests: "null",
            want_platform: "null",
        },
        Case {
            name: "malformed stored digests",
            container: container(
                "ctr-malformed",
                Some(MALFORMED_DIGESTS),
                Some("linux"),
                Some("amd64"),
            ),
            want_repo_digests: "null",
            want_platform: r#""linux/amd64""#,
        },
        Case {
            name: "os without arch",
            container: container("ctr-half-platform", None, Some("linux"), Some("")),
            want_repo_digests: "null",
            want_platform: "null",
        },
        Case {
            name: "os with a NULL arch",
            container: container("ctr-null-arch", None, Some("linux"), None),
            want_repo_digests: "null",
            want_platform: "null",
        },
    ]
}

async fn seed_image_facts() -> SqlitePool {
    let db = memory().await;
    for case in cases() {
        seed_container(&db, case.container).await;
    }
    db
}

/// One serialized container: both fields present, with the values wanted (`requireImageFacts`).
fn require_image_facts(raw: &Value, case: &Case) {
    assert!(
        !raw.to_string().contains("damaged-marker"),
        "{}: the malformed stored value was echoed back: {raw}",
        case.name
    );
    let digests = raw.get("repoDigests").expect("repoDigests is present");
    assert_eq!(digests.to_string(), case.want_repo_digests, "{}", case.name);
    let platform = raw.get("platform").expect("platform is present");
    assert_eq!(platform.to_string(), case.want_platform, "{}", case.name);
}

/// Go: `TestContainersList_ImageFacts`
#[tokio::test]
async fn containers_list_image_facts() {
    let db = seed_image_facts().await;
    let body = list(&handler(&db, None), None).await;
    let items = body["items"].as_array().expect("items");
    for case in &cases() {
        let raw = items
            .iter()
            .find(|item| item["containerId"] == case.container.container_id.as_str())
            .unwrap_or_else(|| panic!("{}: missing from the list", case.name));
        require_image_facts(raw, case);
    }
}

/// Go: `TestContainersGet_ImageFacts`
#[tokio::test]
async fn containers_get_image_facts() {
    let db = seed_image_facts().await;
    let handler = handler(&db, None);
    for case in &cases() {
        let answer = get(&handler, &case.container.container_id).await;
        assert_eq!(answer.status, 200, "{}", case.name);
        require_image_facts(&answer.json(), case);
    }
}

/// The row keeps the repo digest the agent picked, and the API serves its bare form.
/// Go: `TestContainersList_ImageDigestIsBare`
#[tokio::test]
async fn containers_list_image_digest_is_bare() {
    const DIGEST: &str = "sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef";
    let db = memory().await;
    seed_container(
        &db,
        UpsertContainer {
            container_id: "ctr-local-registry".to_owned(),
            image_ref: "localhost:5000/team/app:latest".to_owned(),
            image_digest: Some(format!("localhost:5000/team/app@{DIGEST}")),
            status: "running".to_owned(),
            ..UpsertContainer::default()
        },
    )
    .await;
    let body = list(&handler(&db, None), None).await;
    let items = body["items"].as_array().expect("items");
    assert_eq!(items.len(), 1);
    assert_eq!(items[0]["imageDigest"], DIGEST);
}
