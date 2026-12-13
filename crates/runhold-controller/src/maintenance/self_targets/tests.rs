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

use std::collections::BTreeMap;

use runhold_protocol::selfid::SelfIdentity;

use super::{AgentService, ControllerTarget, SelfAgent, SelfTargets, assemble, resolve};
use crate::db::repo::agents::{AgentSelfIdentity, set_agent_self_identity};
use crate::db::repo::containers::Container;
use crate::db::testing::memory;
use crate::inventory::consumers::SessionSource;
use crate::maintenance::testing::{Seeded, seed_agent, seed_container};

const AGENT_A: &str = "aaaa000000000000000000000000000000000000000000000000000000000001";
const AGENT_B: &str = "aaaa000000000000000000000000000000000000000000000000000000000002";
const COMPOSE_AGENT: &str = "cccc000000000000000000000000000000000000000000000000000000000003";
const CONTROLLER: &str = "dddd000000000000000000000000000000000000000000000000000000000004";

fn agent(agent_id: &str, identity: Option<&str>) -> AgentSelfIdentity {
    AgentSelfIdentity {
        agent_id: agent_id.to_owned(),
        status: "online".to_owned(),
        self_identity: identity.map(str::to_owned),
    }
}

/// A container row as `reporter` listed it.
fn row(container_id: &str, reporter: &str, service: Option<&str>) -> (String, Container) {
    (
        container_id.to_owned(),
        Container {
            container_id: container_id.to_owned(),
            agent_id: Some(reporter.to_owned()),
            swarm_service_id: service.map(str::to_owned),
            ..Container::default()
        },
    )
}

fn container(id: &str) -> SelfIdentity {
    SelfIdentity::Container { id: id.to_owned() }
}

#[test]
fn a_swarm_deployment_resolves_the_controller_and_each_agent_service() {
    let agents = [
        agent("agent-a", Some(&format!("container:{AGENT_A}"))),
        agent("agent-b", Some(&format!("container:{AGENT_B}"))),
    ];
    let rows = BTreeMap::from([
        row(AGENT_A, "agent-a", Some("svc-agent")),
        row(AGENT_B, "agent-b", Some("svc-agent")),
        row(CONTROLLER, "agent-b", Some("svc-controller")),
    ]);
    let targets = assemble(&agents, &container(CONTROLLER), &rows);
    assert_eq!(
        targets,
        SelfTargets {
            controller: Some(ControllerTarget::Service("svc-controller".to_owned())),
            agent_services: vec![AgentService {
                service_id: "svc-agent".to_owned(),
                agents: vec![
                    SelfAgent {
                        agent_id: "agent-a".to_owned(),
                        container_id: AGENT_A.to_owned(),
                    },
                    SelfAgent {
                        agent_id: "agent-b".to_owned(),
                        container_id: AGENT_B.to_owned(),
                    },
                ],
            }],
            known_agents: ["agent-a", "agent-b"]
                .into_iter()
                .map(str::to_owned)
                .collect(),
            complete: true,
            ..SelfTargets::default()
        }
    );
    assert!(targets.is_swarm_self("svc-agent"));
    assert!(targets.is_swarm_self("svc-controller"));
    assert!(!targets.is_swarm_self("svc-app"));
}

#[test]
fn containers_outside_swarm_are_compose_self_and_native_processes_are_nothing() {
    let agents = [
        agent("agent-c", Some(&format!("container:{COMPOSE_AGENT}"))),
        agent("agent-n", Some("native")),
    ];
    let rows = BTreeMap::from([
        row(COMPOSE_AGENT, "agent-c", None),
        row(CONTROLLER, "agent-c", None),
    ]);
    let targets = assemble(&agents, &container(CONTROLLER), &rows);
    assert_eq!(
        targets.controller,
        Some(ControllerTarget::Container(CONTROLLER.to_owned()))
    );
    assert!(targets.agent_services.is_empty());
    assert!(targets.complete, "{:?}", targets.notes);
    assert!(targets.holds_compose_self([COMPOSE_AGENT].into_iter()));
    assert!(targets.holds_compose_self(["other", CONTROLLER].into_iter()));
    assert!(!targets.holds_compose_self(["other"].into_iter()));

    let native = assemble(&[], &SelfIdentity::Native, &BTreeMap::new());
    assert_eq!(
        native,
        SelfTargets {
            complete: true,
            ..SelfTargets::default()
        }
    );
}

#[test]
fn an_unproven_process_leaves_the_resolution_incomplete_and_says_why() {
    let agents = [
        agent("agent-old", None),
        agent("agent-undetermined", Some("undetermined")),
        agent("agent-missing", Some(&format!("container:{AGENT_A}"))),
        agent("agent-garbled", Some("container:nothex")),
        agent("agent-newer", Some("unrecognized")),
    ];
    let targets = assemble(&agents, &SelfIdentity::Undetermined, &BTreeMap::new());
    assert!(!targets.complete);
    assert_eq!(
        targets.unknown_agents.iter().collect::<Vec<_>>(),
        ["agent-garbled", "agent-old"]
    );
    // A container not yet in inventory is still never refreshed by Compose.
    assert!(targets.compose_self.contains(AGENT_A));
    assert!(targets.controller_unidentified);
    assert!(
        !assemble(&[], &SelfIdentity::Native, &BTreeMap::new()).controller_unidentified,
        "a native controller is identified"
    );
    assert_eq!(
        targets.notes,
        [
            "agent agent-old did not say what it runs as",
            "agent agent-undetermined runs in a container it could not identify",
            "agent agent-missing runs in a container its own inventory does not list yet",
            "agent agent-garbled did not say what it runs as",
            "agent agent-newer runs as something this controller cannot read",
            "the controller runs in a container it could not identify",
        ]
    );
}

#[test]
fn an_agent_cannot_claim_a_container_another_agent_reported() {
    // agent-x claims the controller's container, which agent-y lists: believing it would turn
    // the controller's service into an agent service whose gate never passes.
    let agents = [
        agent("agent-x", Some(&format!("container:{CONTROLLER}"))),
        agent("agent-y", Some("native")),
    ];
    let rows = BTreeMap::from([row(CONTROLLER, "agent-y", Some("svc-controller"))]);
    let targets = assemble(&agents, &container(CONTROLLER), &rows);
    assert!(targets.agent_services.is_empty(), "{targets:?}");
    assert_eq!(
        targets.controller,
        Some(ControllerTarget::Service("svc-controller".to_owned()))
    );
    assert!(!targets.complete);
    assert_eq!(
        targets.notes,
        ["agent agent-x runs in a container its own inventory does not list yet"]
    );
}

/// The live sessions, as the hub answers: only the agents named have one.
struct Live(&'static [&'static str]);

impl SessionSource for Live {
    fn current_session_id(&self, agent_id: &str) -> Option<String> {
        self.0
            .contains(&agent_id)
            .then(|| format!("session-{agent_id}"))
    }

    fn cluster_authority_agent_id(&self) -> Option<String> {
        None
    }
}

#[tokio::test]
async fn resolve_counts_only_agents_with_a_live_session() {
    let db = memory().await;
    // Its status still says online, but the hub has no session for it: what it said it runs as
    // describes a process that may be gone.
    seed_agent(&db, "agent-stale", "online").await;
    seed_agent(&db, "agent-live", "online").await;
    set_agent_self_identity(&db, "agent-stale", None)
        .await
        .expect("set");
    set_agent_self_identity(&db, "agent-live", Some("native"))
        .await
        .expect("set");
    let targets = resolve(&db, Some(&Live(&["agent-live"])), &SelfIdentity::Native)
        .await
        .expect("resolve");
    assert!(targets.complete, "{:?}", targets.notes);
    assert!(targets.unknown_agents.is_empty());

    let both = resolve(
        &db,
        Some(&Live(&["agent-live", "agent-stale"])),
        &SelfIdentity::Native,
    )
    .await
    .expect("resolve");
    assert_eq!(
        both.unknown_agents.iter().collect::<Vec<_>>(),
        ["agent-stale"]
    );
}

#[tokio::test]
async fn resolve_reads_connected_agents_and_their_containers() {
    let db = memory().await;
    seed_agent(&db, "agent-a", "online").await;
    seed_agent(&db, "agent-off", "offline").await;
    set_agent_self_identity(&db, "agent-a", Some(&format!("container:{AGENT_A}")))
        .await
        .expect("set");
    // An offline agent proves nothing either way and is left out.
    set_agent_self_identity(&db, "agent-off", None)
        .await
        .expect("set");
    seed_container(
        &db,
        AGENT_A,
        Seeded {
            image: "runhold-agent:latest",
            agent: "agent-a",
            swarm_service: "svc-agent",
            ..Seeded::default()
        },
    )
    .await;
    seed_container(
        &db,
        CONTROLLER,
        Seeded {
            image: "runhold-controller:latest",
            agent: "agent-a",
            swarm_service: "svc-controller",
            ..Seeded::default()
        },
    )
    .await;
    let targets = resolve(&db, None, &container(CONTROLLER))
        .await
        .expect("resolve");
    assert!(targets.complete, "{:?}", targets.notes);
    assert_eq!(
        targets.controller,
        Some(ControllerTarget::Service("svc-controller".to_owned()))
    );
    assert_eq!(targets.agent_services.len(), 1);
    assert_eq!(targets.agent_services[0].service_id, "svc-agent");
}
/// Only an agent that said what it runs as may receive a Compose refresh: one that said nothing
/// is not known, and one the resolution never saw is not in the set at all.
#[test]
fn only_agents_that_named_their_identity_are_known() {
    let agents = [
        agent("agent-native", Some("native")),
        agent("agent-odd", Some("undetermined")),
        agent("agent-old", None),
    ];
    let targets = assemble(&agents, &SelfIdentity::Native, &BTreeMap::new());
    assert_eq!(
        targets.known_agents,
        ["agent-native", "agent-odd"]
            .into_iter()
            .map(str::to_owned)
            .collect()
    );
    assert!(!targets.known_agents.contains("agent-later"));
}
