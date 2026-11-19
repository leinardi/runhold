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

//! Enrollment and the agents list (`internal/api/agents`' `enroll_test.go` and
//! `handler_test.go`), and enrollment against every body of `json-bodies.json`.

use std::collections::BTreeMap;
use std::sync::Arc;

use http_body_util::BodyExt as _;
use serde_json::Value;
use sqlx::SqlitePool;

use super::*;
use crate::db::testing::memory;
use crate::http::router::tests::fixture;

pub(super) const TEST_BOOTSTRAP: &str = "bootstrap-secret";

pub(super) const VALID_ENROLL_BODY: &str = r#"{"hostname":"castor","os":"linux","arch":"amd64","engineVersion":"27.4.0","swarmRole":"worker"}"#;

/// An [`EnrollGate`] that never throttles (`allowAll`).
#[derive(Debug)]
pub(crate) struct AllowAll;

impl EnrollGate for AllowAll {
    fn allow_enroll(&self, _peer: Option<SocketAddr>, _headers: &HeaderMap) -> bool {
        true
    }

    fn retry_after(&self) -> Duration {
        Duration::from_secs(60)
    }
}

/// An [`EnrollGate`] that always throttles (`denyAll`), telling the client to wait 30 s.
#[derive(Debug)]
struct DenyAll;

impl EnrollGate for DenyAll {
    fn allow_enroll(&self, _peer: Option<SocketAddr>, _headers: &HeaderMap) -> bool {
        false
    }

    fn retry_after(&self) -> Duration {
        Duration::from_secs(30)
    }
}

pub(super) fn handler(db: &SqlitePool, bootstrap: &str, limiter: Arc<dyn EnrollGate>) -> Handler {
    Handler::new(
        db.clone(),
        crate::hub::testing::test_clock(),
        Secret::from(bootstrap.to_owned()),
        limiter,
        body::DEADLINE,
    )
}

/// What an enrollment answered (`enrollResult`).
#[derive(Debug, Default, Clone)]
pub(super) struct Enrolled {
    pub(super) status: u16,
    code: String,
    message: String,
    pub(super) agent_id: String,
    pub(super) agent_token: String,
    retry_after: String,
}

pub(super) async fn post_enroll(handler: &Handler, bearer: &str, body: &str) -> Enrolled {
    let authorization = if bearer.is_empty() {
        String::new()
    } else {
        format!("Bearer {bearer}")
    };
    post_authorization(handler, &authorization, body.as_bytes().to_vec()).await
}

async fn post_authorization(handler: &Handler, authorization: &str, body: Vec<u8>) -> Enrolled {
    let mut request = Request::builder().method("POST").uri("/api/agents/enroll");
    if !authorization.is_empty() {
        request = request.header("authorization", authorization);
    }
    let response = handler
        .enroll(request.body(Body::from(body)).expect("a request"))
        .await;
    let status = response.status().as_u16();
    let retry_after = response
        .headers()
        .get(RETRY_AFTER)
        .and_then(|value| value.to_str().ok())
        .unwrap_or_default()
        .to_owned();
    let bytes = response
        .into_body()
        .collect()
        .await
        .expect("a body")
        .to_bytes();
    let decoded: Value = serde_json::from_slice(&bytes).unwrap_or_default();
    let text = |key: &str| decoded[key].as_str().unwrap_or_default().to_owned();
    Enrolled {
        status,
        code: text("code"),
        message: text("message"),
        agent_id: text("agentId"),
        agent_token: text("agentToken"),
        retry_after,
    }
}

async fn agent(db: &SqlitePool, agent_id: &str) -> Agent {
    agents::get_agent_by_id(db, agent_id)
        .await
        .expect("a query")
        .expect("the agent")
}

async fn revoke(db: &SqlitePool, agent_id: &str) {
    sqlx::query(
        "UPDATE agents SET revoked_at = '2026-11-18T10:00:00Z', token_hash = '!revoked' \
         WHERE agent_id = ? AND revoked_at IS NULL",
    )
    .bind(agent_id)
    .execute(db)
    .await
    .expect("revoke");
}

/// Go: `TestEnroll_IssuesAToken`
#[tokio::test]
async fn enroll_issues_a_token() {
    let db = memory().await;
    let handler = handler(&db, TEST_BOOTSTRAP, Arc::new(AllowAll));
    let got = post_enroll(&handler, TEST_BOOTSTRAP, VALID_ENROLL_BODY).await;
    assert!(
        got.status == 201 && !got.agent_id.is_empty() && !got.agent_token.is_empty(),
        "{got:?}"
    );
    let stored = agent(&db, &got.agent_id).await;
    assert!(agent_token::verify(&got.agent_token, &stored.token_hash));
    assert_eq!(stored.swarm_role, "worker");
    assert_eq!(stored.display_name, "castor");
    assert_eq!(stored.enrolled_at.to_string(), "2026-11-18T10:00:00Z");
}

/// Go: `TestEnroll_BootstrapTokenIsTheBearerToken`
#[tokio::test]
async fn enroll_bootstrap_token_is_the_bearer_token() {
    for (name, configured, bearer, body, want) in [
        ("no_bearer", TEST_BOOTSTRAP, "", VALID_ENROLL_BODY, 401),
        (
            "wrong_bearer",
            TEST_BOOTSTRAP,
            "guess",
            VALID_ENROLL_BODY,
            401,
        ),
        ("enrollment_closed", "", "", VALID_ENROLL_BODY, 401),
        ("closed_empty_bearer", "", " ", VALID_ENROLL_BODY, 401),
        (
            "token_in_body_only",
            TEST_BOOTSTRAP,
            "",
            r#"{"bootstrapToken":"bootstrap-secret","hostname":"castor"}"#,
            401,
        ),
        (
            "token_in_body_extra",
            TEST_BOOTSTRAP,
            TEST_BOOTSTRAP,
            r#"{"bootstrapToken":"x","hostname":"castor","os":"","arch":"","engineVersion":""}"#,
            400,
        ),
    ] {
        let db = memory().await;
        let handler = handler(&db, configured, Arc::new(AllowAll));
        let got = post_enroll(&handler, bearer, body).await;
        assert_eq!(got.status, want, "{name}");
    }
}

/// Go: `TestEnroll_BearerSchemeIsCaseInsensitive`
#[tokio::test]
async fn enroll_bearer_scheme_is_case_insensitive() {
    for (name, authorization, want) in [
        ("canonical", format!("Bearer {TEST_BOOTSTRAP}"), 201),
        ("lower_case", format!("bearer {TEST_BOOTSTRAP}"), 201),
        ("upper_case", format!("BEARER {TEST_BOOTSTRAP}"), 201),
        ("padded", format!("Bearer   {TEST_BOOTSTRAP}  "), 201),
        ("other_scheme", format!("Basic {TEST_BOOTSTRAP}"), 401),
        ("no_separator", format!("Bearer{TEST_BOOTSTRAP}"), 401),
    ] {
        let db = memory().await;
        let handler = handler(&db, TEST_BOOTSTRAP, Arc::new(AllowAll));
        let got = post_authorization(&handler, &authorization, VALID_ENROLL_BODY.into()).await;
        assert_eq!(got.status, want, "{name}");
    }
}

/// Go: `TestEnroll_RejectsMalformedBodies`
#[tokio::test]
async fn enroll_rejects_malformed_bodies() {
    let too_large = format!(r#"{{"hostname":"castor","os":"{}"}}"#, "x".repeat(8 << 10));
    let trailing = format!("{VALID_ENROLL_BODY}{{}}");
    let long_hostname = format!(
        r#"{{"hostname":"{}","os":"linux","arch":"amd64","engineVersion":"1"}}"#,
        "a".repeat(254)
    );
    let long_os = format!(
        r#"{{"hostname":"castor","os":"{}","arch":"amd64","engineVersion":"1"}}"#,
        "x".repeat(129)
    );
    for (name, body, want, code) in [
        ("too_large", too_large.as_str(), 413, "body_too_large"),
        ("not_json", "hostname=castor", 400, "invalid_body"),
        (
            "unknown_field",
            r#"{"hostname":"castor","os":"","arch":"","engineVersion":"","extra":1}"#,
            400,
            "invalid_body",
        ),
        ("trailing_data", trailing.as_str(), 400, "invalid_body"),
        (
            "empty_hostname",
            r#"{"hostname":"","os":"linux","arch":"amd64","engineVersion":"1"}"#,
            400,
            "invalid_field",
        ),
        (
            "revoked_suffix",
            r#"{"hostname":"castor~revoked-x","os":"linux","arch":"amd64","engineVersion":"1"}"#,
            400,
            "invalid_field",
        ),
        (
            "hostname_space",
            r#"{"hostname":"cas tor","os":"linux","arch":"amd64","engineVersion":"1"}"#,
            400,
            "invalid_field",
        ),
        (
            "hostname_too_long",
            long_hostname.as_str(),
            400,
            "invalid_field",
        ),
        (
            "control_in_os",
            r#"{"hostname":"castor","os":"lin\nux","arch":"amd64","engineVersion":"1"}"#,
            400,
            "invalid_field",
        ),
        ("os_too_long", long_os.as_str(), 400, "invalid_field"),
        (
            "bad_swarm_role",
            r#"{"hostname":"castor","os":"linux","arch":"amd64","engineVersion":"1","swarmRole":"boss"}"#,
            400,
            "invalid_field",
        ),
    ] {
        let db = memory().await;
        let handler = handler(&db, TEST_BOOTSTRAP, Arc::new(AllowAll));
        let got = post_enroll(&handler, TEST_BOOTSTRAP, body).await;
        assert_eq!((got.status, got.code.as_str()), (want, code), "{name}");
        let listed = agents::list_agents(&db).await.expect("a list");
        assert!(
            listed.is_empty(),
            "{name}: agents after a rejected enrollment"
        );
    }
}

/// Go: `TestEnroll_MissingSwarmRoleMeansNone`
#[tokio::test]
async fn enroll_missing_swarm_role_means_none() {
    let db = memory().await;
    let handler = handler(&db, TEST_BOOTSTRAP, Arc::new(AllowAll));
    let got = post_enroll(
        &handler,
        TEST_BOOTSTRAP,
        r#"{"hostname":"castor","os":"linux","arch":"amd64","engineVersion":"1"}"#,
    )
    .await;
    assert_eq!(got.status, 201);
    assert_eq!(agent(&db, &got.agent_id).await.swarm_role, "none");
}

/// Go: `TestEnroll_RateLimitedBeforeAuthentication`
#[tokio::test]
async fn enroll_rate_limited_before_authentication() {
    let db = memory().await;
    let handler = handler(&db, TEST_BOOTSTRAP, Arc::new(DenyAll));
    let got = post_enroll(&handler, TEST_BOOTSTRAP, VALID_ENROLL_BODY).await;
    assert_eq!((got.status, got.code.as_str()), (429, "rate_limited"));
    assert_eq!(got.message, "too many enrollment attempts; retry later");
    assert_eq!(got.retry_after, "30");
}

/// Go: `TestEnroll_DuplicateHostnameConflictsUntilRevoked`
#[tokio::test]
async fn enroll_duplicate_hostname_conflicts_until_revoked() {
    let db = memory().await;
    let handler = handler(&db, TEST_BOOTSTRAP, Arc::new(AllowAll));
    let first = post_enroll(&handler, TEST_BOOTSTRAP, VALID_ENROLL_BODY).await;
    assert_eq!(first.status, 201);
    let second = post_enroll(&handler, TEST_BOOTSTRAP, VALID_ENROLL_BODY).await;
    assert_eq!(
        (second.status, second.code.as_str()),
        (409, "hostname_enrolled")
    );
    let stored = agent(&db, &first.agent_id).await;
    assert!(
        agent_token::verify(&first.agent_token, &stored.token_hash),
        "the first agent's token still verifies after a refused enrollment"
    );
    revoke(&db, &first.agent_id).await;
    let third = post_enroll(&handler, TEST_BOOTSTRAP, VALID_ENROLL_BODY).await;
    assert_eq!(third.status, 201);
    assert_eq!(third.agent_id, first.agent_id);
    assert_ne!(
        third.agent_token, first.agent_token,
        "re-enrollment returned the old token"
    );
}

/// Go: `TestEnroll_ConcurrentSameHostnameExactlyOneWins`
#[tokio::test(flavor = "multi_thread", worker_threads = 4)]
async fn enroll_concurrent_same_hostname_exactly_one_wins() {
    const ATTEMPTS: usize = 16;
    for revoked_first in [false, true] {
        let db = memory().await;
        let handler = handler(&db, TEST_BOOTSTRAP, Arc::new(AllowAll));
        if revoked_first {
            let seeded = post_enroll(&handler, TEST_BOOTSTRAP, VALID_ENROLL_BODY).await;
            revoke(&db, &seeded.agent_id).await;
        }
        let start = Arc::new(tokio::sync::Barrier::new(ATTEMPTS));
        let attempts: Vec<_> = (0..ATTEMPTS)
            .map(|_| {
                let handler = handler.clone();
                let start = Arc::clone(&start);
                tokio::spawn(async move {
                    start.wait().await;
                    post_enroll(&handler, TEST_BOOTSTRAP, VALID_ENROLL_BODY)
                        .await
                        .status
                })
            })
            .collect();
        let mut statuses: BTreeMap<u16, usize> = BTreeMap::new();
        for attempt in attempts {
            *statuses
                .entry(attempt.await.expect("an attempt"))
                .or_default() += 1;
        }
        assert_eq!(
            statuses,
            BTreeMap::from([(201, 1), (409, ATTEMPTS - 1)]),
            "revoked first {revoked_first}"
        );
        let listed = agents::list_agents(&db).await.expect("a list");
        assert_eq!(listed.len(), 1, "revoked first {revoked_first}");
    }
}

/// Go: `TestListReportsTheAgentBuild`
#[tokio::test]
async fn list_reports_the_agent_build() {
    let db = memory().await;
    crate::hub::testing::enroll(&db, "agent-versioned", "castor").await;
    crate::hub::testing::enroll(&db, "agent-silent", "pollux").await;
    agents::set_agent_version(&db, "agent-versioned", "v0.9.0")
        .await
        .expect("set agent version");
    let response = handler(&db, "", Arc::new(AllowAll)).list().await;
    assert_eq!(response.status(), StatusCode::OK);
    let bytes = response
        .into_body()
        .collect()
        .await
        .expect("a body")
        .to_bytes();
    let listed: Vec<Value> = serde_json::from_slice(&bytes).expect("an array");
    let versions: BTreeMap<&str, &Value> = listed
        .iter()
        .map(|agent| (agent["agentId"].as_str().expect("an ID"), &agent["version"]))
        .collect();
    assert_eq!(versions["agent-versioned"], "v0.9.0");
    assert!(
        versions["agent-silent"].is_null(),
        "an agent that reported no build"
    );
}

/// `agentJSON` exactly, the bytes a Go run of `List` wrote for the same row: Go's field order,
/// `null` for what is unset, the stamps in whole-second RFC 3339 and the hostname standing in
/// for an empty display name; an empty list is `[]`.
#[tokio::test]
async fn list_writes_go_s_agent_json() {
    let db = memory().await;
    let response = handler(&db, "", Arc::new(AllowAll)).list().await;
    let bytes = response
        .into_body()
        .collect()
        .await
        .expect("a body")
        .to_bytes();
    assert_eq!(&bytes[..], b"[]\n");
    sqlx::query(
        "INSERT INTO agents (agent_id, token_hash, hostname, display_name, os, arch, \
         engine_version, swarm_role, enrolled_at, status, last_seen_at, last_error, \
         revoked_at) VALUES ('a1', 'x', 'castor', '', 'linux', 'amd64', '27.0.0', 'worker', \
         '2026-11-18T09:00:00.5Z', 'online', '2026-11-18T09:30:00Z', 'boom <&>', \
         '2026-11-18T10:00:00Z')",
    )
    .execute(&db)
    .await
    .expect("an agent");
    let response = handler(&db, "", Arc::new(AllowAll)).list().await;
    let bytes = response
        .into_body()
        .collect()
        .await
        .expect("a body")
        .to_bytes();
    assert_eq!(
        std::str::from_utf8(&bytes).expect("text"),
        "[{\"agentId\":\"a1\",\"hostname\":\"castor\",\"displayName\":\"castor\",\"os\":\"linux\",\
         \"arch\":\"amd64\",\"engineVersion\":\"27.0.0\",\"swarmRole\":\"worker\",\
         \"status\":\"online\",\"revokedAt\":\"2026-11-18T10:00:00Z\",\
         \"enrolledAt\":\"2026-11-18T09:00:00Z\",\"lastSeenAt\":\"2026-11-18T09:30:00Z\",\
         \"lastError\":\"boom \\u003c\\u0026\\u003e\",\"nodeId\":null,\"version\":null}]\n"
    );
}

/// Enrollment answers each body of `json-bodies.json` with Go's status and code, the invalid
/// field's message included (finding 119).
#[tokio::test]
async fn enroll_answers_every_body_as_go_does() {
    let fixture = fixture("json-bodies.json");
    for row in fixture["rows"].as_array().expect("rows") {
        let body = crate::http::body::json::tests::body_of(row);
        let label = String::from_utf8_lossy(&body[..body.len().min(60)]).into_owned();
        let db = memory().await;
        let handler = handler(&db, TEST_BOOTSTRAP, Arc::new(AllowAll));
        let got = post_authorization(&handler, &format!("Bearer {TEST_BOOTSTRAP}"), body).await;
        let want_status =
            u16::try_from(row["status"].as_u64().expect("a status")).expect("a status");
        assert_eq!(got.status, want_status, "{label}");
        let want = row["code"].as_str().expect("a code");
        let code = if got.code == "invalid_field" {
            format!("{}: {}", got.code, got.message)
        } else {
            got.code.clone()
        };
        assert_eq!(code, want, "{label}");
    }
}
