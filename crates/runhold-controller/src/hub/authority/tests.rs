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

//! Ported from `internal/transport/hub/authority_test.go`.

use std::time::Duration;

use runhold_protocol::go_json::GoTime;
use runhold_protocol::wire::{
    ConfigRecord, ContainerRecord, Envelope, InventoryKind, InventorySnapshotPayload, MessageType,
    SecretRecord, ServiceRecord, TaskRecord,
};
use serde_json::value::RawValue;

use crate::db::repo::configs::{self, UpsertSwarmObject};
use crate::db::repo::{containers, secrets};
use crate::hub::inventory::test_support::{
    AGENT_B, dial_second_agent, get_service, row_exists, seed_service, send_service_snapshot_at,
    service, snapshot, task_refs, tombstoned, wait_for_service, write_snapshot,
};
use crate::hub::testing::{
    Client, Fixture, Options, closed_within, setup, sync_session, wait_session_gone, write,
};

mod readiness;
mod tasks;

/// How long a force-close may take to reach the client (`assertConnDead`'s 2s).
const CLOSE_WAIT: Duration = Duration::from_secs(2);

/// Fails unless the hub closed `client` (`assertConnDead`): the client sees the close, where Go
/// saw its next write fail.
async fn assert_closed(client: &mut Client) {
    assert!(
        closed_within(client, CLOSE_WAIT).await,
        "the connection was never force-closed"
    );
}

/// A service record with `version`.
fn versioned(service_id: &str, version: i64, collected_at: &str) -> ServiceRecord {
    let mut record = service(service_id, service_id, collected_at);
    record.version = version;
    record
}

/// A leader-claiming service-only snapshot listing `services`.
fn services_snapshot(collected_at: &str, services: Vec<ServiceRecord>) -> InventorySnapshotPayload {
    let mut payload = snapshot(&[InventoryKind::Service], collected_at, true);
    payload.services = Some(services);
    payload
}

/// Sends `services_snapshot` and waits until it was handled.
async fn send_services(
    fixture: &Fixture,
    client: &mut Client,
    collected_at: &str,
    services: Vec<ServiceRecord>,
    id: &str,
) {
    write_snapshot(client, &services_snapshot(collected_at, services), id).await;
    sync_session(&fixture.hub, client).await;
}

/// Sends a one-service claim from `client` and waits for its `collected_at` to land.
async fn claim(fixture: &Fixture, client: &mut Client, service_id: &str, collected_at: &str) {
    send_service_snapshot_at(client, service_id, "", collected_at).await;
    sync_session(&fixture.hub, client).await;
    wait_for_service(&fixture.db, service_id, "the claim to land", |svc| {
        svc.collected_at == collected_at
    })
    .await;
}

/// Seeds a config or secret row directly (`queries.UpsertConfig`, `queries.UpsertSecret`).
fn swarm_object(id: &str) -> UpsertSwarmObject {
    UpsertSwarmObject {
        id: id.to_owned(),
        name: id.to_owned(),
        collected_at: "2026-01-01T00:00:00Z".to_owned(),
        version: 1,
        ..UpsertSwarmObject::default()
    }
}

/// Go: `TestServiceSnapshot_NonLeaderSnapshotIgnoredForClusterWideKinds`
#[tokio::test]
async fn service_snapshot_non_leader_snapshot_ignored_for_cluster_wide_kinds() {
    let fixture = setup(Options::default()).await;
    let mut client = fixture.dial(fixture.agent_id).await;
    let mut payload = snapshot(&[InventoryKind::Service], "2026-01-01T00:00:00Z", false);
    payload.services = Some(vec![versioned("svc-non-leader", 1, "2026-01-01T00:00:00Z")]);
    write_snapshot(&mut client, &payload, "snapshot-non-leader").await;
    sync_session(&fixture.hub, &mut client).await;
    assert!(
        get_service(&fixture.db, "svc-non-leader").await.is_none(),
        "a non-leader's cluster-wide snapshot must not upsert"
    );
}

/// Go: `TestServiceSnapshot_NewCandidateLeaderCanUpsertButNotYetPrune`
#[tokio::test]
async fn service_snapshot_new_candidate_leader_can_upsert_but_not_yet_prune() {
    let fixture = setup(Options::default()).await;
    // svc-b as if written by a departed leader.
    seed_service(&fixture.db, "svc-b", 1, "2026-01-01T00:00:00Z").await;
    let mut client = fixture.dial(fixture.agent_id).await;

    let first = vec![versioned("svc-a", 1, "2026-01-01T00:01:00Z")];
    send_services(
        &fixture,
        &mut client,
        "2026-01-01T00:01:00Z",
        first,
        "snapshot-candidate",
    )
    .await;
    wait_for_service(&fixture.db, "svc-a", "the candidate's write", |svc| {
        svc.version == 1
    })
    .await;
    assert!(
        get_service(&fixture.db, "svc-b").await.is_some(),
        "svc-b must survive an unconfirmed candidate's first absence report"
    );

    let second = vec![versioned("svc-a", 2, "2026-01-01T00:02:00Z")];
    send_services(
        &fixture,
        &mut client,
        "2026-01-01T00:02:00Z",
        second,
        "snapshot-confirmed",
    )
    .await;
    wait_for_service(&fixture.db, "svc-a", "the confirming write", |svc| {
        svc.version == 2
    })
    .await;
    assert!(
        get_service(&fixture.db, "svc-b").await.is_none(),
        "svc-b should now be pruned by the confirmed leader's absence report"
    );
}

/// Go: `TestServiceSnapshot_CompetingLeaderClaimRevokesOldAuthority`
#[tokio::test]
async fn service_snapshot_competing_leader_claim_revokes_old_authority() {
    let fixture = setup(Options::default()).await;
    let (mut client_a, mut client_b) = dial_second_agent(&fixture).await;
    claim(&fixture, &mut client_a, "svc-old", "2020-01-01T00:00:00Z").await;
    claim(&fixture, &mut client_a, "svc-old", "2020-01-01T00:00:01Z").await;

    // B claims once with a service A never saw: A is displaced, fenced and closed.
    send_service_snapshot_at(&mut client_b, "svc-new-from-b", "", "2021-01-01T00:00:00Z").await;
    sync_session(&fixture.hub, &mut client_b).await;
    wait_for_service(
        &fixture.db,
        "svc-new-from-b",
        "agent B's new service",
        |_| true,
    )
    .await;
    assert_closed(&mut client_a).await;

    let old = get_service(&fixture.db, "svc-old")
        .await
        .expect("svc-old must still exist");
    assert_eq!(old.version, 0, "svc-old.version unchanged");
    assert!(get_service(&fixture.db, "svc-new-from-b").await.is_some());
    assert!(
        !tombstoned(&fixture.db, "service", "svc-new-from-b").await,
        "svc-new-from-b must not be tombstoned"
    );
}

/// Go: `TestClusterWideAuthority_FencedSessionMustReconnectToRegainAuthority`
#[tokio::test]
async fn cluster_wide_authority_fenced_session_must_reconnect_to_regain_authority() {
    let fixture = setup(Options::default()).await;
    let (mut client_a, mut client_b) = dial_second_agent(&fixture).await;
    seed_service(&fixture.db, "svc-b", 1, "2026-01-01T00:00:00Z").await;

    claim(&fixture, &mut client_a, "svc-a", "2026-01-01T00:01:00Z").await;
    // B claims once, displacing, fencing and closing A.
    send_service_snapshot_at(
        &mut client_b,
        "svc-b-owner-check",
        "",
        "2026-01-01T00:02:00Z",
    )
    .await;
    sync_session(&fixture.hub, &mut client_b).await;
    wait_for_service(
        &fixture.db,
        "svc-b-owner-check",
        "B's interleaving snapshot",
        |_| true,
    )
    .await;
    assert_closed(&mut client_a).await;

    // A reconnects: a new, unfenced session that still needs two fresh claims.
    let mut client_a2 = fixture.dial(fixture.agent_id).await;
    claim(&fixture, &mut client_a2, "svc-a", "2026-01-01T00:06:00Z").await;
    assert!(
        get_service(&fixture.db, "svc-b").await.is_some(),
        "svc-b must survive reconnected A's first (unconfirmed) claim"
    );
    claim(&fixture, &mut client_a2, "svc-a", "2026-01-01T00:07:00Z").await;
    assert!(
        get_service(&fixture.db, "svc-b").await.is_none(),
        "svc-b should now be pruned by reconnected A's fresh confirmation"
    );
}

/// How B leaves in [`fence_survives_displacing_claimant_departure`].
enum Departure {
    Demotes,
    Disconnects,
}

/// The body of `TestClusterWideAuthority_FenceSurvivesDisplacingClaimantDeparture`, per case.
async fn fence_survives_displacing_claimant_departure(departure: Departure) {
    let fixture = setup(Options::default()).await;
    let (mut client_a, mut client_b) = dial_second_agent(&fixture).await;
    claim(&fixture, &mut client_a, "svc-a", "2026-01-01T00:00:00Z").await;
    claim(&fixture, &mut client_a, "svc-a", "2026-01-01T00:00:01Z").await;
    seed_service(&fixture.db, "svc-old", 1, "2026-01-01T00:00:02Z").await;

    // B's claim displaces, fences and closes A.
    send_service_snapshot_at(&mut client_b, "svc-b", "", "2026-01-01T00:01:00Z").await;
    sync_session(&fixture.hub, &mut client_b).await;
    wait_for_service(&fixture.db, "svc-b", "agent B's snapshot", |_| true).await;
    assert_closed(&mut client_a).await;

    match departure {
        Departure::Demotes => {
            let mut demoted = snapshot(&[InventoryKind::Service], "2026-01-01T00:01:01Z", false);
            demoted.services = Some(Vec::new());
            write_snapshot(&mut client_b, &demoted, "snapshot-b-demoted").await;
            sync_session(&fixture.hub, &mut client_b).await;
        }
        Departure::Disconnects => {
            drop(client_b);
            wait_session_gone(&fixture.hub, AGENT_B).await;
        }
    }

    let old = get_service(&fixture.db, "svc-old")
        .await
        .expect("svc-old must survive B's departure");
    assert_eq!(old.version, 1, "svc-old.version unchanged");
    assert!(
        get_service(&fixture.db, "svc-b").await.is_some(),
        "svc-b must survive B's own departure"
    );

    // A's only way back is a reconnect, needing two fresh claims.
    let mut client_a2 = fixture.dial(fixture.agent_id).await;
    claim(&fixture, &mut client_a2, "svc-a", "2026-01-01T00:02:00Z").await;
    assert!(
        get_service(&fixture.db, "svc-old").await.is_some(),
        "svc-old must survive reconnected A's first (unconfirmed) claim"
    );
    claim(&fixture, &mut client_a2, "svc-a", "2026-01-01T00:03:00Z").await;
    assert!(
        get_service(&fixture.db, "svc-old").await.is_none(),
        "svc-old should now be pruned by reconnected A's fresh confirmation"
    );
}

/// Go: `TestClusterWideAuthority_FenceSurvivesDisplacingClaimantDeparture` (`demotes`)
#[tokio::test]
async fn cluster_wide_authority_fence_survives_displacing_claimant_departure_demotes() {
    fence_survives_displacing_claimant_departure(Departure::Demotes).await;
}

/// Go: `TestClusterWideAuthority_FenceSurvivesDisplacingClaimantDeparture` (`disconnects`)
#[tokio::test]
async fn cluster_wide_authority_fence_survives_displacing_claimant_departure_disconnects() {
    fence_survives_displacing_claimant_departure(Departure::Disconnects).await;
}

/// Go: `TestClusterWideAuthority_ReconnectDoesNotResumeOldStreak`
#[tokio::test]
async fn cluster_wide_authority_reconnect_does_not_resume_old_streak() {
    let fixture = setup(Options::default()).await;
    let mut first = fixture.dial(fixture.agent_id).await;
    // The first session's own confirmation lists svc-old throughout.
    let svc_old = versioned("svc-old", 1, "2026-01-01T00:00:00Z");
    let listing = |version: i64, collected_at: &str| {
        vec![svc_old.clone(), versioned("svc-x", version, collected_at)]
    };
    send_services(
        &fixture,
        &mut first,
        "2026-01-01T00:01:00Z",
        listing(1, "2026-01-01T00:01:00Z"),
        "snapshot-first-1",
    )
    .await;
    send_services(
        &fixture,
        &mut first,
        "2026-01-01T00:02:00Z",
        listing(2, "2026-01-01T00:02:00Z"),
        "snapshot-first-2",
    )
    .await;
    wait_for_service(
        &fixture.db,
        "svc-x",
        "the first session's confirmation",
        |svc| svc.version == 2,
    )
    .await;
    assert!(get_service(&fixture.db, "svc-old").await.is_some());

    drop(first);
    // The authority revoke happens with the unregister.
    wait_session_gone(&fixture.hub, fixture.agent_id).await;
    let mut second = fixture.dial(fixture.agent_id).await;

    send_services(
        &fixture,
        &mut second,
        "2026-01-01T00:03:00Z",
        vec![versioned("svc-x", 2, "2026-01-01T00:03:00Z")],
        "snapshot-reconnect-1",
    )
    .await;
    assert!(
        get_service(&fixture.db, "svc-old").await.is_some(),
        "svc-old must survive the reconnected session's first (unconfirmed) report"
    );
    send_services(
        &fixture,
        &mut second,
        "2026-01-01T00:04:00Z",
        vec![versioned("svc-x", 3, "2026-01-01T00:04:00Z")],
        "snapshot-reconnect-2",
    )
    .await;
    wait_for_service(
        &fixture.db,
        "svc-x",
        "the reconnected confirmation",
        |svc| svc.version == 3,
    )
    .await;
    assert!(
        get_service(&fixture.db, "svc-old").await.is_none(),
        "svc-old should now be pruned by the reconnected session's own confirmation"
    );
}

/// Go: `TestFullSnapshot_OneEnvelopeConfirmsAtMostOnce`
#[tokio::test]
async fn full_snapshot_one_envelope_confirms_at_most_once() {
    let fixture = setup(Options::default()).await;
    configs::upsert_config(&fixture.db, &swarm_object("cfg-old"))
        .await
        .unwrap();
    secrets::upsert_secret(&fixture.db, &swarm_object("sec-old"))
        .await
        .unwrap();
    let mut client = fixture.dial(fixture.agent_id).await;
    let full = |collected_at: &str| {
        let mut payload = snapshot(
            &[
                InventoryKind::Service,
                InventoryKind::Config,
                InventoryKind::Secret,
            ],
            collected_at,
            true,
        );
        // Explicit empty arrays: every one of them removed, unlike an omitted or null one.
        payload.services = Some(Vec::new());
        payload.configs = Some(Vec::<ConfigRecord>::new());
        payload.secrets = Some(Vec::<SecretRecord>::new());
        payload
    };
    write_snapshot(&mut client, &full("2026-01-01T00:01:00Z"), "snapshot-1").await;
    sync_session(&fixture.hub, &mut client).await;
    assert!(row_exists(&fixture.db, "configs", "config_id", "cfg-old").await);
    assert!(row_exists(&fixture.db, "secrets", "secret_id", "sec-old").await);

    write_snapshot(&mut client, &full("2026-01-01T00:02:00Z"), "snapshot-2").await;
    sync_session(&fixture.hub, &mut client).await;
    assert!(!row_exists(&fixture.db, "configs", "config_id", "cfg-old").await);
    assert!(!row_exists(&fixture.db, "secrets", "secret_id", "sec-old").await);
}

/// Go: `TestSnapshot_StaleFollowerServiceDoesNotBreakTaskFKScrub`
#[tokio::test]
async fn snapshot_stale_follower_service_does_not_break_task_fk_scrub() {
    let fixture = setup(Options::default()).await;
    let mut client = fixture.dial(fixture.agent_id).await;
    let at = "2026-01-01T00:00:00Z";
    let mut payload = snapshot(
        &[
            InventoryKind::Service,
            InventoryKind::Task,
            InventoryKind::Node,
            InventoryKind::Container,
        ],
        at,
        false,
    );
    payload.services = Some(vec![versioned("svc-stale", 1, at)]);
    payload.tasks = Some(vec![TaskRecord {
        task_id: "task-stale-follower".to_owned(),
        service_id: "svc-stale".to_owned(),
        current_state: "running".to_owned(),
        desired_state: "running".to_owned(),
        image_ref: "nginx:latest".to_owned(),
        collected_at: at.to_owned(),
        ..TaskRecord::default()
    }]);
    payload.containers = Some(vec![ContainerRecord {
        container_id: "container-after-tasks-step".to_owned(),
        name: "container-after-tasks-step".to_owned(),
        image_ref: "nginx:latest".to_owned(),
        status: "running".to_owned(),
        collected_at: at.to_owned(),
        ..ContainerRecord::default()
    }]);
    write_snapshot(&mut client, &payload, "snapshot-stale-follower").await;
    sync_session(&fixture.hub, &mut client).await;

    assert!(
        get_service(&fixture.db, "svc-stale").await.is_none(),
        "svc-stale must never be persisted (non-leader report)"
    );
    let (service_id, _) = task_refs(&fixture.db, "task-stale-follower")
        .await
        .expect("the task is recorded with its dangling reference scrubbed");
    assert_eq!(service_id, None, "svc-stale was never persisted");
    assert!(
        containers::get_container_by_id(&fixture.db, "container-after-tasks-step")
            .await
            .unwrap()
            .is_some(),
        "the snapshot must not abort at the tasks step"
    );
}

/// Go: `TestSnapshot_UndeclaredKindsCannotBypassClusterWideAuthority`
#[tokio::test]
async fn snapshot_undeclared_kinds_cannot_bypass_cluster_wide_authority() {
    let fixture = setup(Options::default()).await;
    let mut client = fixture.dial(fixture.agent_id).await;
    let at = "2026-01-01T00:00:00Z";
    let mut payload = snapshot(&[InventoryKind::Task], at, false);
    payload.services = Some(vec![versioned("svc-smuggled", 1, at)]);
    payload.configs = Some(vec![ConfigRecord {
        config_id: "cfg-smuggled".to_owned(),
        name: "cfg-smuggled".to_owned(),
        collected_at: at.to_owned(),
        version: 1,
        ..ConfigRecord::default()
    }]);
    payload.secrets = Some(vec![SecretRecord {
        secret_id: "sec-smuggled".to_owned(),
        name: "sec-smuggled".to_owned(),
        collected_at: at.to_owned(),
        version: 1,
        ..SecretRecord::default()
    }]);
    write_snapshot(&mut client, &payload, "snapshot-undeclared-kinds").await;
    sync_session(&fixture.hub, &mut client).await;
    assert!(get_service(&fixture.db, "svc-smuggled").await.is_none());
    assert!(!row_exists(&fixture.db, "configs", "config_id", "cfg-smuggled").await);
    assert!(!row_exists(&fixture.db, "secrets", "secret_id", "sec-smuggled").await);
}

/// Seeds svc-seeded, sends the malformed envelope, then proves it did not count toward the
/// streak: the first valid envelope after it must not prune, the second must
/// (`assertMalformedSnapshotDoesNotCountTowardAuthority`).
async fn assert_malformed_snapshot_does_not_count_toward_authority(
    fixture: &Fixture,
    client: &mut Client,
    malformed: Envelope,
) {
    const SERVICE_ID: &str = "svc-seeded";
    seed_service(&fixture.db, SERVICE_ID, 1, "2026-01-01T00:00:00Z").await;
    write(client, &malformed).await;

    send_services(
        fixture,
        client,
        "2026-01-01T00:01:00Z",
        Vec::new(),
        "snapshot-valid-1",
    )
    .await;
    let survivor = get_service(&fixture.db, SERVICE_ID)
        .await
        .expect("the malformed envelope must not have counted toward the confirm streak");
    assert_eq!(
        survivor.version, 1,
        "the malformed envelope must not have upserted anything"
    );

    send_services(
        fixture,
        client,
        "2026-01-01T00:02:00Z",
        Vec::new(),
        "snapshot-valid-2",
    )
    .await;
    assert!(
        get_service(&fixture.db, SERVICE_ID).await.is_none(),
        "the second valid envelope's confirmation must prune"
    );
}

/// A snapshot envelope carrying `raw` as its payload, exactly.
fn raw_snapshot(id: &str, raw: &str) -> Envelope {
    Envelope {
        message_type: MessageType::InventorySnapshot,
        id: id.to_owned(),
        ts: GoTime::default(),
        payload: Some(RawValue::from_string(raw.to_owned()).unwrap()),
    }
}

/// A leader-claiming empty service snapshot collected at `collected_at`, as JSON.
fn empty_services_at(collected_at: &str) -> String {
    let mut payload = services_snapshot(collected_at, Vec::new());
    payload.completeness.clear();
    runhold_protocol::go_json::to_string(&payload).unwrap()
}

/// Go: `TestSnapshot_MissingCollectedAtRejectedWithoutPruning`
#[tokio::test]
async fn snapshot_missing_collected_at_rejected_without_pruning() {
    let fixture = setup(Options::default()).await;
    let mut client = fixture.dial(fixture.agent_id).await;
    let malformed = raw_snapshot("snapshot-missing-collected-at", &empty_services_at(""));
    assert_malformed_snapshot_does_not_count_toward_authority(&fixture, &mut client, malformed)
        .await;
}

/// Go: `TestSnapshot_InvalidCollectedAtRejectedWithoutPruning`
#[tokio::test]
async fn snapshot_invalid_collected_at_rejected_without_pruning() {
    let fixture = setup(Options::default()).await;
    let mut client = fixture.dial(fixture.agent_id).await;
    let malformed = raw_snapshot(
        "snapshot-invalid-collected-at",
        &empty_services_at("not-a-real-timestamp"),
    );
    assert_malformed_snapshot_does_not_count_toward_authority(&fixture, &mut client, malformed)
        .await;
}

/// Go: `TestSnapshot_NullClusterWideArrayRejectedWithoutPruning`
#[tokio::test]
async fn snapshot_null_cluster_wide_array_rejected_without_pruning() {
    let fixture = setup(Options::default()).await;
    let mut client = fixture.dial(fixture.agent_id).await;
    // Services left as none, which the encoder writes as an explicit null.
    let payload = snapshot(&[InventoryKind::Service], "2026-01-01T00:00:30Z", true);
    let raw = runhold_protocol::go_json::to_string(&payload).unwrap();
    assert!(
        raw.contains(r#""services":null"#),
        "precondition: the payload carries \"services\":null, got {raw}"
    );
    let malformed = raw_snapshot("snapshot-null-services", &raw);
    assert_malformed_snapshot_does_not_count_toward_authority(&fixture, &mut client, malformed)
        .await;
}

/// Go: `TestSnapshot_OmittedClusterWideArrayRejectedWithoutPruning`
#[tokio::test]
async fn snapshot_omitted_cluster_wide_array_rejected_without_pruning() {
    let fixture = setup(Options::default()).await;
    let mut client = fixture.dial(fixture.agent_id).await;
    let malformed = raw_snapshot(
        "snapshot-omitted-services",
        r#"{"collectedAt":"2026-01-01T00:00:30Z","isLeader":true,"kinds":["service"]}"#,
    );
    assert_malformed_snapshot_does_not_count_toward_authority(&fixture, &mut client, malformed)
        .await;
}

/// A non-leader claim lifts the claimant's own fence, and the decision is one per envelope:
/// the claim state machine alone, without a socket.
#[test]
fn decide_fences_the_displaced_holder_until_it_demotes() {
    use crate::hub::authority::Claim;
    use crate::hub::session::Session;

    let (first, _first_queue) = Session::new("a".to_owned(), "sa".to_owned(), String::new());
    let (second, _second_queue) = Session::new("b".to_owned(), "sb".to_owned(), String::new());
    let mut claim = Claim::default();
    assert!(!claim.decide(&first, true).prune);
    assert!(claim.decide(&first, true).prune);
    // B displaces A: A is fenced and closed.
    assert!(!claim.decide(&second, true).prune);
    assert!(first.closing().is_cancelled());
    assert!(
        !claim.decide(&first, true).upsert,
        "a fenced session is denied"
    );
    // A's own demotion lifts its fence; B's departure never would.
    assert!(!claim.decide(&first, false).upsert);
    assert!(claim.decide(&first, true).upsert);
}
