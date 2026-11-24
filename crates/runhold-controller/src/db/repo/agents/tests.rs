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

use std::sync::Arc;
use std::sync::atomic::{AtomicUsize, Ordering};

use jiff::Timestamp;
use sqlx::SqlitePool;
use tokio::sync::Barrier;

use super::*;
use crate::auth::agent_token;
use crate::db::testing::memory;

fn at(text: &str) -> Timestamp {
    text.parse().expect("a test timestamp")
}

/// An agent row with Go's test fields.
fn agent<'a>(agent_id: &'a str, hostname: &'a str, enrolled_at: Timestamp) -> InsertAgent<'a> {
    InsertAgent {
        agent_id,
        token_hash: "hashvalue",
        hostname,
        display_name: "",
        os: "linux",
        arch: "amd64",
        engine_version: "27.0.0",
        swarm_role: "worker",
        enrolled_at,
    }
}

async fn get(pool: &SqlitePool, agent_id: &str) -> Agent {
    get_agent_by_id(pool, agent_id)
        .await
        .expect("the agent reads")
        .expect("the agent exists")
}

/// Go: `TestInsertAndGetAgent`
#[tokio::test]
async fn insert_and_get_agent() {
    let pool = memory().await;
    let now = at("2026-11-18T10:00:00Z");
    insert_agent(&pool, &agent("agent-001", "worker-01", now))
        .await
        .unwrap();

    let got = get(&pool, "agent-001").await;
    assert_eq!(got.agent_id, "agent-001");
    assert_eq!(got.hostname, "worker-01");
    assert_eq!(got.os, "linux");
    assert_eq!(got.enrolled_at, now);
    assert_eq!(got.last_seen_at, None, "NULL before the first heartbeat");
    assert_eq!(got.status, "offline");
    assert!(get_agent_by_id(&pool, "agent-404").await.unwrap().is_none());
}

/// Go: `TestUpdateAgentLastSeen`
#[tokio::test]
async fn update_agent_last_seen_sets_the_stamp() {
    let pool = memory().await;
    let now = at("2026-11-18T10:00:00Z");
    let later = at("2026-11-18T10:01:00Z");
    insert_agent(&pool, &agent("agent-002", "manager-01", now))
        .await
        .unwrap();

    update_agent_last_seen(&pool, "agent-002", later)
        .await
        .unwrap();

    assert_eq!(get(&pool, "agent-002").await.last_seen_at, Some(later));
}

/// Go: `TestListAgents`
#[tokio::test]
async fn list_agents_lists_every_agent() {
    let pool = memory().await;
    let now = at("2026-11-18T10:00:00Z");
    for (agent_id, hostname) in [
        ("a1", "a1.example.com"),
        ("a2", "a2.example.com"),
        ("a3", "a3.example.com"),
    ] {
        insert_agent(&pool, &agent(agent_id, hostname, now))
            .await
            .unwrap();
    }

    assert_eq!(list_agents(&pool).await.unwrap().len(), 3);
}

/// Go: `TestReconcileAgentLiveness`
#[tokio::test]
async fn reconcile_agent_liveness_marks_leftovers_offline() {
    let pool = memory().await;
    let enrolled = at("2026-11-18T10:00:00Z");
    let now = at("2026-11-18T12:00:00Z");
    for agent_id in [
        "agent-live-online",
        "agent-live-offline-stamped",
        "agent-live-offline-unstamped",
    ] {
        insert_agent(&pool, &agent(agent_id, agent_id, enrolled))
            .await
            .unwrap();
    }
    update_agent_status(&pool, "agent-live-online", "online", "", enrolled)
        .await
        .unwrap();
    update_agent_status(&pool, "agent-live-offline-stamped", "offline", "", enrolled)
        .await
        .unwrap();
    // A genuinely observed earlier offline time, which reconciliation must preserve.
    let observed = at("2026-11-18T08:00:00Z");
    set_agent_offline_since(&pool, "agent-live-offline-stamped", observed)
        .await
        .unwrap();

    // The online agent, plus the offline one with no offline_since (InsertAgent's row shape).
    assert_eq!(reconcile_agent_liveness(&pool, now).await.unwrap(), 2);

    let online = get(&pool, "agent-live-online").await;
    assert_eq!(online.status, "offline");
    assert_eq!(online.offline_since, Some(now));
    assert_eq!(
        get(&pool, "agent-live-offline-stamped").await.offline_since,
        Some(observed),
        "an observed offline_since is kept"
    );
    assert_eq!(
        get(&pool, "agent-live-offline-unstamped")
            .await
            .offline_since,
        Some(now)
    );

    // Idempotent: a second run has nothing left to correct.
    assert_eq!(reconcile_agent_liveness(&pool, now).await.unwrap(), 0);
}

/// Go: `TestSetAgentDisplayNameIfEmpty`
#[tokio::test]
async fn set_agent_display_name_if_empty_fills_only_a_blank() {
    // (seeded, from the hub, wanted): a name the console already had is kept.
    for (seeded, from_hub, want) in [
        ("", "castor", "castor"),
        ("castor", "castor-renamed", "castor"),
    ] {
        let pool = memory().await;
        let mut row = agent("agent-1", "castor", at("2026-11-18T10:00:00Z"));
        row.display_name = seeded;
        insert_agent(&pool, &row).await.unwrap();

        set_agent_display_name_if_empty(&pool, "agent-1", from_hub)
            .await
            .unwrap();

        assert_eq!(
            get(&pool, "agent-1").await.display_name,
            want,
            "seeded {seeded:?}"
        );
    }
}

/// Go: `TestAgentVersionReachesEveryReadPath`
#[tokio::test]
async fn agent_version_reaches_every_read_path() {
    let pool = memory().await;
    insert_agent(
        &pool,
        &agent("agent-1", "castor", at("2026-11-18T10:00:00Z")),
    )
    .await
    .unwrap();

    set_agent_version(&pool, "agent-1", "v0.9.0").await.unwrap();

    assert_eq!(get(&pool, "agent-1").await.agent_version, "v0.9.0");
    let listed = list_agents(&pool).await.unwrap();
    assert_eq!(listed.len(), 1);
    assert_eq!(listed[0].agent_version, "v0.9.0");

    // An empty version clears the stored one.
    set_agent_version(&pool, "agent-1", "").await.unwrap();
    assert_eq!(get(&pool, "agent-1").await.agent_version, "");
}

/// The agent `castor` (`agent-1`), enrolled with `token_hash`.
async fn insert_revocation_agent(pool: &SqlitePool, token_hash: &str) {
    let mut row = agent("agent-1", "castor", at("2026-01-01T00:00:00Z"));
    row.token_hash = token_hash;
    row.display_name = "castor";
    insert_agent(pool, &row).await.unwrap();
}

/// Revokes `agent-1`.
async fn revoke(pool: &SqlitePool) {
    assert!(
        revoke_agent(pool, "agent-1", at("2026-01-15T00:00:00Z"))
            .await
            .unwrap()
    );
}

fn reenroll<'a>(hostname: &'a str, token_hash: &'a str) -> ReenrollAgent<'a> {
    ReenrollAgent {
        hostname,
        token_hash,
        os: "linux",
        arch: "arm64",
        engine_version: "28.0.0",
        swarm_role: "manager",
        enrolled_at: at("2026-02-01T00:00:00Z"),
    }
}

/// Go: `TestReenrollRevokedAgent_ReusesTheAgentID`
#[tokio::test]
async fn reenroll_revoked_agent_reuses_the_agent_id() {
    let pool = memory().await;
    insert_revocation_agent(&pool, "old-hash").await;
    revoke(&pool).await;
    let (raw, hash) = agent_token::generate().unwrap();

    let agent_id = reenroll_revoked_agent(&pool, &reenroll("castor", &hash))
        .await
        .unwrap();

    assert_eq!(agent_id.as_deref(), Some("agent-1"));
    let row = get(&pool, "agent-1").await;
    assert_eq!(row.revoked_at, None);
    assert!(agent_token::verify(&raw, &row.token_hash));
    assert_eq!(row.arch, "arm64");
    assert_eq!(row.status, "offline");
    assert_eq!(row.enrolled_at, at("2026-02-01T00:00:00Z"));
}

/// Go: `TestReenrollRevokedAgent_OnlyMatchesARevokedRow`
#[tokio::test]
async fn reenroll_revoked_agent_only_matches_a_revoked_row() {
    let pool = memory().await;
    insert_revocation_agent(&pool, "live-hash").await;

    for hostname in ["castor", "unknown-host"] {
        let got = reenroll_revoked_agent(&pool, &reenroll(hostname, "new-hash"))
            .await
            .unwrap();
        assert_eq!(got, None, "{hostname}");
    }
    assert_eq!(get(&pool, "agent-1").await.token_hash, "live-hash");
}

/// Go: `TestReenrollRevokedAgent_ConcurrentReclaimsExactlyOneWins`
#[tokio::test(flavor = "multi_thread", worker_threads = 4)]
async fn reenroll_revoked_agent_concurrent_reclaims_exactly_one_wins() {
    const ATTEMPTS: usize = 16;
    let pool = memory().await;
    insert_revocation_agent(&pool, "old-hash").await;
    revoke(&pool).await;
    let start = Arc::new(Barrier::new(ATTEMPTS));
    let wins = Arc::new(AtomicUsize::new(0));

    let attempts: Vec<_> = (0..ATTEMPTS)
        .map(|_| {
            let (pool, start, wins) = (pool.clone(), Arc::clone(&start), Arc::clone(&wins));
            tokio::spawn(async move {
                start.wait().await;
                let got = reenroll_revoked_agent(&pool, &reenroll("castor", "new-hash"))
                    .await
                    .unwrap();
                if got.is_some() {
                    wins.fetch_add(1, Ordering::SeqCst);
                }
            })
        })
        .collect();
    for attempt in attempts {
        attempt.await.unwrap();
    }

    assert_eq!(wins.load(Ordering::SeqCst), 1);
}

/// Go: `TestInsertAgent_DuplicateHostnameIsRefused`
#[tokio::test]
async fn insert_agent_duplicate_hostname_is_refused() {
    let pool = memory().await;
    insert_revocation_agent(&pool, "hash").await;

    let mut second = agent("agent-2", "castor", at("2026-11-18T10:00:00Z"));
    second.display_name = "castor";
    let refused = insert_agent(&pool, &second).await.unwrap_err();

    assert!(
        matches!(&refused, InsertAgentError::HostnameTaken { hostname, .. } if hostname == "castor"),
        "{refused}"
    );
    assert!(
        refused
            .to_string()
            .starts_with("insert agent \"castor\": agent hostname already enrolled: "),
        "{refused}"
    );
}

/// The capability report and its clear, which the hub runs on every connect and disconnect.
#[tokio::test]
async fn compose_capability_is_written_and_cleared() {
    let pool = memory().await;
    insert_agent(
        &pool,
        &agent("agent-1", "castor", at("2026-11-18T10:00:00Z")),
    )
    .await
    .unwrap();
    let reported_at = at("2026-11-18T10:05:00Z");

    update_agent_compose_capability(
        &pool,
        &ComposeCapabilityReport {
            agent_id: "agent-1",
            session_id: "session-a",
            capability_json: r#"{"version":1}"#,
            cli_version: "2.30.0",
            reported_at,
        },
    )
    .await
    .unwrap();
    let reported = get(&pool, "agent-1").await;
    assert_eq!(
        reported.compose_capability.as_deref(),
        Some(r#"{"version":1}"#)
    );
    assert_eq!(
        reported.compose_capability_session.as_deref(),
        Some("session-a")
    );
    assert_eq!(reported.compose_cli_version.as_deref(), Some("2.30.0"));
    assert_eq!(reported.compose_capability_at, Some(reported_at));

    clear_agent_compose_capability(&pool, "agent-1")
        .await
        .unwrap();
    let cleared = get(&pool, "agent-1").await;
    assert_eq!(cleared.compose_capability, None);
    assert_eq!(cleared.compose_capability_session, None);
    assert_eq!(cleared.compose_cli_version, None);
    assert_eq!(cleared.compose_capability_at, None);
}

/// `offline_since` follows the status: stamped once on `offline`, cleared otherwise; an empty
/// error clears `last_error`.
#[tokio::test]
async fn update_agent_status_keeps_offline_since_in_step() {
    let pool = memory().await;
    insert_agent(
        &pool,
        &agent("agent-1", "castor", at("2026-11-18T10:00:00Z")),
    )
    .await
    .unwrap();
    let first = at("2026-11-18T10:01:00Z");

    update_agent_status(&pool, "agent-1", "offline", "boom", first)
        .await
        .unwrap();
    update_agent_status(
        &pool,
        "agent-1",
        "offline",
        "boom",
        at("2026-11-18T10:02:00Z"),
    )
    .await
    .unwrap();
    let offline = get(&pool, "agent-1").await;
    assert_eq!(
        offline.offline_since,
        Some(first),
        "a second offline keeps the first stamp"
    );
    assert_eq!(offline.last_error.as_deref(), Some("boom"));

    update_agent_status(&pool, "agent-1", "degraded", "", at("2026-11-18T10:03:00Z"))
        .await
        .unwrap();
    let degraded = get(&pool, "agent-1").await;
    assert_eq!(degraded.offline_since, None);
    assert_eq!(degraded.last_error, None);
}

/// Go: `TestRevokeAgent_TokenCanNeverVerifyAgain`
#[tokio::test]
async fn revoke_agent_token_can_never_verify_again() {
    let pool = memory().await;
    let (raw_token, hash) = agent_token::generate().unwrap();
    insert_revocation_agent(&pool, &hash).await;
    let revoked_at = at("2026-01-15T00:00:00Z");

    assert!(revoke_agent(&pool, "agent-1", revoked_at).await.unwrap());
    assert!(
        !revoke_agent(&pool, "agent-1", at("2026-01-15T01:00:00Z"))
            .await
            .unwrap(),
        "a second revoke changes nothing"
    );
    assert!(
        !revoke_agent(&pool, "no-such-agent", revoked_at)
            .await
            .unwrap(),
        "an unknown agent changes nothing"
    );

    let by_id = get(&pool, "agent-1").await;
    assert_eq!(
        by_id.revoked_at,
        Some(revoked_at),
        "the first revoke's time"
    );
    assert!(
        !agent_token::verify(&raw_token, &by_id.token_hash),
        "the old token still verifies against the revoked row"
    );
    // Every read path reports the revocation. Go's `GetAgentByHostname` has no production caller,
    // so it is not ported.
    let listed = list_agents(&pool).await.unwrap();
    assert_eq!(listed.len(), 1);
    assert_eq!(listed[0].revoked_at, Some(revoked_at));
}

/// Go: `TestRevoke_CountsExcludeRevoked` (`internal/api/agents/revoke_test.go`): the status
/// counts stop including an agent once its credential is withdrawn, and the revoked count picks
/// it up.
#[tokio::test]
async fn revoke_counts_exclude_revoked() {
    let pool = memory().await;
    insert_revocation_agent(&pool, "hashvalue").await;

    let counts = count_agents_by_status(&pool).await.unwrap();
    assert_eq!(counts.get("offline"), Some(&1), "{counts:?}");
    assert_eq!(count_revoked_agents(&pool).await.unwrap(), 0);

    revoke(&pool).await;

    let counts = count_agents_by_status(&pool).await.unwrap();
    assert_eq!(
        counts.get("offline"),
        None,
        "a revoked agent is not an offline one"
    );
    assert_eq!(count_revoked_agents(&pool).await.unwrap(), 1);
}

/// Each live status is counted on its own key.
#[tokio::test]
async fn agents_are_counted_by_status() {
    let pool = memory().await;
    for (agent_id, hostname) in [("agent-1", "a"), ("agent-2", "b"), ("agent-3", "c")] {
        insert_agent(
            &pool,
            &agent(agent_id, hostname, at("2026-01-01T00:00:00Z")),
        )
        .await
        .unwrap();
    }
    for agent_id in ["agent-1", "agent-2"] {
        update_agent_status(&pool, agent_id, "online", "", at("2026-01-01T00:01:00Z"))
            .await
            .unwrap();
    }
    let counts = count_agents_by_status(&pool).await.unwrap();
    assert_eq!(
        counts,
        BTreeMap::from([("offline".to_owned(), 1), ("online".to_owned(), 2)])
    );
}
