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
//! Swarm presence and leader evidence (`authority_test.go`).

use super::*;
use crate::inventory::consumers::Safety;

/// A plain Compose host has no leader and needs none.
/// Go: `TestProject_SwarmAbsentCoversLeaderEvidenceVacuously`
#[tokio::test]
async fn swarm_absent_covers_leader_evidence_vacuously() {
    let world = fully_covered_single_host().await;
    world.add_network("net-compose", "idle", AGENT_A).await;
    world.sessions.set_authority("");
    let got = world.network("net-compose").await;
    assert_eq!(got.safe_to_remove, Safety::Safe, "{}", got.unknown_reason);
}

/// Go: `TestProject_SwarmPresentWithNoAuthorityYieldsUnknown`
#[tokio::test]
async fn swarm_present_with_no_authority_yields_unknown() {
    let world = fully_covered_single_host().await;
    world.add_network("net-no-leader", "idle", AGENT_A).await;
    world.add_node("node-a", "manager", "ready").await;
    world.bind(AGENT_A, "node-a").await;
    world.apply_membership(&["node-a"]).await;
    world.sessions.set_authority("");
    assert_eq!(
        world.network("net-no-leader").await.safe_to_remove,
        Safety::Unknown
    );
}

/// Retained node rows of a departed Swarm do not demand a leader forever.
/// Go: `TestProject_DepartedSwarmDoesNotRequireLeaderForever`
#[tokio::test]
async fn departed_swarm_does_not_require_leader_forever() {
    let world = fully_covered_single_host().await;
    world
        .add_scoped_network("net-post-swarm", "bridge", AGENT_A, "local")
        .await;
    world
        .add_network("net-post-swarm-overlay", "overlay", AGENT_A)
        .await;
    world.add_node("node-departed", "manager", "down").await;
    world.apply_membership(&[]).await;
    world.sessions.set_authority("");
    let projection = world.project().await;
    for network_id in ["net-post-swarm", "net-post-swarm-overlay"] {
        let got = network(&projection, network_id);
        assert_eq!(
            got.safe_to_remove,
            Safety::Safe,
            "{network_id}: {}",
            got.unknown_reason
        );
    }
}

/// A config can only exist in a Swarm.
/// Go: `TestProject_ConfigRowAloneEstablishesSwarm`
#[tokio::test]
async fn config_row_alone_establishes_swarm() {
    let world = World::new().await;
    world.add_agent(AGENT_A, "online", SESS_A).await;
    world.cover(AGENT_A, SESS_A, &ALL_REPORTED[..3]).await;
    world.add_config("cfg-swarm-proof", "conf").await;
    world
        .add_network("net-swarm-proof", "overlay", AGENT_A)
        .await;
    world.sessions.set_authority("");
    let projection = world.project().await;
    assert_eq!(
        projection.configs["cfg-swarm-proof"].safe_to_remove,
        Safety::Unknown
    );
    assert_eq!(
        network(&projection, "net-swarm-proof").safe_to_remove,
        Safety::Unknown
    );
}

/// Silence is not a report: no binding is not "no Swarm".
/// Go: `TestProject_UnreportedSwarmStateIsUnknownNotAbsent`
#[tokio::test]
async fn unreported_swarm_state_is_unknown_not_absent() {
    let world = World::new().await;
    world.add_agent(AGENT_A, "online", SESS_A).await;
    world.cover(AGENT_A, SESS_A, ALL_REPORTED).await;
    world
        .add_network("net-unreported", "overlay", AGENT_A)
        .await;
    world.sessions.set_authority("");
    let got = world.network("net-unreported").await;
    assert_eq!(got.safe_to_remove, Safety::Unknown);
    assert!(
        !got.unknown_reason.is_empty(),
        "unknown must carry a reason"
    );
}

/// Only a binding on the agent's current session is current evidence.
/// Go: `TestProject_StaleBindingIsNotCurrentSwarmEvidence`
#[tokio::test]
async fn stale_binding_is_not_current_swarm_evidence() {
    let world = World::new().await;
    world.add_agent(AGENT_A, "online", SESS_A).await;
    world.cover(AGENT_A, SESS_A, ALL_REPORTED).await;
    world
        .add_scoped_network("net-stale-binding", "bridge", AGENT_A, "local")
        .await;
    world
        .apply_binding(AGENT_A, STATE_SWARM_NODE, "node-old", "sess-superseded")
        .await;
    world.sessions.set_authority("");
    let got = world.network("net-stale-binding").await;
    assert_eq!(got.safe_to_remove, Safety::Safe, "{}", got.unknown_reason);

    world.bind_non_swarm(AGENT_A).await;
    world
        .add_network("net-after-report", "overlay", AGENT_A)
        .await;
    let got = world.network("net-after-report").await;
    assert_eq!(got.safe_to_remove, Safety::Safe, "{}", got.unknown_reason);
}
