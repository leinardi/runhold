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

use sqlx::SqlitePool;

use super::*;
use crate::config::Maintenance;
use crate::db::testing::memory;
use crate::maintenance::jobs::{JobDefinition, jobs_from_config};
use crate::maintenance::model::{JOB_NAME_DIGEST_REFRESH, JOB_NAME_IMAGE_SCAN, JOB_NAME_PRUNE};
use crate::maintenance::testing::{
    Seeded, runner, seed_agent, seed_container, seed_node, seed_service, seed_task,
};

fn jobs(configure: impl FnOnce(&mut Maintenance)) -> Vec<JobDefinition> {
    let mut config = Maintenance::default();
    configure(&mut config);
    jobs_from_config(&config).expect("the test jobs")
}

/// `newTestJobs`: the digest refresh on Swarm services and the image scan.
fn test_jobs() -> Vec<JobDefinition> {
    jobs(|config| {
        config.digest_refresh.enabled = true;
        config.digest_refresh.schedule = "0 4 * * *".to_owned();
        config.digest_refresh.concurrency = 4;
        config.digest_refresh.targets.swarm_services.enabled = true;
        config.image_scan.enabled = true;
        config.image_scan.schedule = "30 8 * * *".to_owned();
    })
}

fn prune_jobs(include: Option<(&str, &str)>) -> Vec<JobDefinition> {
    jobs(|config| {
        config.prune.enabled = true;
        config.prune.schedule = "30 4 * * 0".to_owned();
        config.prune.targets.nodes = vec!["all".to_owned()];
        if let Some((key, value)) = include {
            config.prune.targets.include_labels =
                BTreeMap::from([(key.to_owned(), value.to_owned())]);
        }
        config.prune.policy.containers = true;
    })
}

async fn resolve(db: &SqlitePool, jobs: Vec<JobDefinition>, job: &str) -> JobTargets {
    let mut targets = runner(db, jobs)
        .resolve_job_targets()
        .await
        .expect("the targets");
    targets.remove(job).expect("an entry for the job")
}

/// One running Compose instance of media/web on `agent` (`upsertComposeContainer`).
async fn seed_compose(db: &SqlitePool, agent: &str) {
    let spec = Seeded {
        agent,
        project: "media",
        service: "web",
        image: "nginx:1",
        ..Seeded::default()
    };
    seed_container(db, &format!("cont-{agent}"), spec).await;
}

/// The identity a target carries: a node ID, or a plain host's agent ID.
fn identity(node: &JobTargetNode) -> &str {
    if node.node_id.is_empty() {
        &node.agent_id
    } else {
        &node.node_id
    }
}

/// Go: `TestResolveJobTargets_Scan_EveryWorkload`
#[tokio::test]
async fn a_scan_reaches_every_workload() {
    let db = memory().await;
    seed_node(&db, "node-1", Some(("agent-1", "online")), None).await;
    seed_node(&db, "node-2", None, None).await;
    seed_node(&db, "node-3", None, None).await;
    seed_service(&db, "svc-1", Some("agent-1"), None).await;
    seed_task(&db, "task-1", "svc-1", "node-2", "running").await;
    seed_task(&db, "task-old", "svc-1", "node-3", "shutdown").await;
    seed_node(&db, "node-4", None, None).await;
    seed_service(&db, "job-1", Some("agent-1"), None).await;
    seed_task(&db, "task-job", "job-1", "node-4", "complete").await;
    seed_agent(&db, "agent-standalone", "online").await;
    seed_compose(&db, "agent-standalone").await;
    let solo = Seeded {
        agent: "agent-standalone",
        image: "redis:latest",
        ..Seeded::default()
    };
    seed_container(&db, "solo-1", solo).await;

    let targets = resolve(&db, test_jobs(), JOB_NAME_IMAGE_SCAN).await;
    assert_eq!(
        targets.workload_count,
        Some(4),
        "two services, a Compose service, a container"
    );
    let mut got: Vec<(&str, &str)> = targets
        .nodes
        .iter()
        .map(|node| (identity(node), node.agent_state.as_str()))
        .collect();
    got.sort_unstable();
    assert_eq!(
        got,
        [
            ("agent-standalone", "online"),
            ("node-2", AGENT_STATE_NONE),
            ("node-4", AGENT_STATE_NONE)
        ]
    );
}

/// Go: `TestResolveJobTargets_Prune_LabelFiltered`
#[tokio::test]
async fn a_prune_reaches_the_labelled_nodes() {
    let db = memory().await;
    let edge = Some(r#"{"runhold.scope":"edge"}"#);
    seed_node(&db, "edge-1", Some(("agent-edge", "online")), edge).await;
    let core = Some(r#"{"runhold.scope":"core"}"#);
    seed_node(&db, "core-1", Some(("agent-core", "offline")), core).await;
    let targets = resolve(
        &db,
        prune_jobs(Some(("runhold.scope", "edge"))),
        JOB_NAME_PRUNE,
    )
    .await;
    assert_eq!(targets.nodes.len(), 1, "{:?}", targets.nodes);
    assert_eq!(targets.nodes[0].node_id, "edge-1");
    assert_eq!(targets.nodes[0].agent_state, "online");
    assert_eq!(targets.workload_count, None);
}

/// Go: `TestResolveJobTargets_Prune_NoAgentEnrolled_IsAgentStateNone`
#[tokio::test]
async fn a_node_without_an_agent_has_no_agent_state() {
    let db = memory().await;
    seed_node(&db, "orphan-1", None, None).await;
    let targets = resolve(&db, prune_jobs(None), JOB_NAME_PRUNE).await;
    assert_eq!(targets.nodes.len(), 1, "{:?}", targets.nodes);
    assert_eq!(targets.nodes[0].agent_state, AGENT_STATE_NONE);
}

/// Go: `TestResolveJobTargets_DigestRefresh_NodesHostingFilteredServices`
#[tokio::test]
async fn a_refresh_reaches_the_nodes_of_its_services() {
    let db = memory().await;
    seed_node(
        &db,
        "node-included",
        Some(("agent-included", "online")),
        None,
    )
    .await;
    seed_node(
        &db,
        "node-excluded",
        Some(("agent-excluded", "online")),
        None,
    )
    .await;
    let core = Some(r#"{"runhold.scope":"core"}"#);
    seed_service(&db, "svc-included", Some("agent-included"), core).await;
    let other = Some(r#"{"runhold.scope":"other"}"#);
    seed_service(&db, "svc-excluded", Some("agent-excluded"), other).await;
    let jobs = jobs(|config| {
        config.digest_refresh.enabled = true;
        config.digest_refresh.schedule = "0 4 * * *".to_owned();
        config.digest_refresh.concurrency = 4;
        let swarm = &mut config.digest_refresh.targets.swarm_services;
        swarm.enabled = true;
        swarm.include_labels = BTreeMap::from([("runhold.scope".to_owned(), "core".to_owned())]);
    });
    let targets = resolve(&db, jobs, JOB_NAME_DIGEST_REFRESH).await;
    assert_eq!(targets.nodes.len(), 1, "{:?}", targets.nodes);
    assert_eq!(targets.nodes[0].node_id, "node-included");
    assert_eq!(
        targets.workload_count,
        Some(1),
        "the filter drops the workload from the count"
    );
}

/// Go: `TestResolveJobTargets_DigestRefresh_ByTargetKind`
#[tokio::test]
async fn a_refresh_reaches_what_its_kinds_resolve_to() {
    for (name, swarm, compose, want, workloads) in [
        ("swarm only", true, false, vec!["node-swarm"], 1),
        ("compose only", false, true, vec!["agent-standalone"], 1),
        (
            "both kinds",
            true,
            true,
            vec!["agent-standalone", "node-swarm"],
            2,
        ),
    ] {
        let db = memory().await;
        seed_node(&db, "node-swarm", Some(("agent-swarm", "online")), None).await;
        seed_service(&db, "svc-1", Some("agent-swarm"), None).await;
        seed_agent(&db, "agent-standalone", "online").await;
        seed_compose(&db, "agent-standalone").await;
        let jobs = jobs(|config| {
            config.digest_refresh.enabled = true;
            config.digest_refresh.schedule = "0 4 * * *".to_owned();
            config.digest_refresh.concurrency = 1;
            config.digest_refresh.targets.swarm_services.enabled = swarm;
            config.digest_refresh.targets.compose_containers.enabled = compose;
        });
        let targets = resolve(&db, jobs, JOB_NAME_DIGEST_REFRESH).await;
        let mut seen: Vec<&str> = targets.nodes.iter().map(identity).collect();
        seen.sort_unstable();
        assert_eq!(seen, want, "{name}");
        assert_eq!(targets.workload_count, Some(workloads), "{name}");
    }
}
