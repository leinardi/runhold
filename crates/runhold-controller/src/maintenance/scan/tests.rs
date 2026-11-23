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

//! The Compose grouping and the scan's workload list. Go tests them only through the runner
//! (`TestRunner_ComposeTargets`, whose cases dispatch and arrive with M5 phase 10, and
//! `TestRunner_Run_ScanJob_ChecksEveryWorkload`, in `runner/tests.rs`); these pin the fold
//! those runs read.

use super::*;

fn container(id: &str, agent: &str, compose: Option<(&str, &str)>, image: &str) -> Container {
    Container {
        container_id: id.to_owned(),
        agent_id: Some(agent.to_owned()),
        name: id.to_owned(),
        image_ref: image.to_owned(),
        image_digest: Some(format!(
            "{}@sha256:{id}",
            image.split(':').next().unwrap_or(image)
        )),
        status: STATUS_RUNNING.to_owned(),
        compose_project: compose.map(|(project, _)| project.to_owned()),
        compose_service: compose.map(|(_, service)| service.to_owned()),
        platform_os: Some("linux".to_owned()),
        platform_arch: Some("amd64".to_owned()),
        ..Container::default()
    }
}

/// Two hosts each running a project called "media" run two projects, ordered by workload ID.
#[test]
fn compose_services_are_grouped_per_agent() {
    let mut first = container("a-1", "agent-b", Some(("media", "web")), "nginx:1");
    let mut second = container("a-2", "agent-b", Some(("media", "web")), "nginx:1");
    second.image_digest.clone_from(&first.image_digest);
    first.node_id = Some("node-b".to_owned());
    let rows = [
        first,
        second,
        container("b-1", "agent-a", Some(("media", "web")), "nginx:1"),
    ];
    let targets = compose_targets(&rows);
    let ids: Vec<&str> = targets.iter().map(|target| target.id.as_str()).collect();
    assert_eq!(
        ids,
        [
            workload_id::compose("agent-a", "media", "web"),
            workload_id::compose("agent-b", "media", "web"),
        ]
    );
    let grouped = &targets[1];
    assert_eq!((grouped.instances.len(), grouped.backing.len()), (2, 2));
    assert!(!grouped.mixed);
    assert_eq!(grouped.platform, "linux/amd64");
    assert_eq!(grouped.node(), "node-b");
    assert_eq!(grouped.target_ref().name, "media/web");
}

/// A stopped container backs the service without being an instance, and a disagreement about
/// the image or the platform is what the fold reports.
#[test]
fn the_fold_reads_every_backing_container() {
    let mut stopped = container("web-2", "agent-1", Some(("media", "web")), "nginx:2");
    stopped.status = "exited".to_owned();
    stopped.platform_arch = Some("arm64".to_owned());
    stopped.node_id = Some("node-2".to_owned());
    let rows = [
        container("web-1", "agent-1", Some(("media", "web")), "nginx:1"),
        stopped,
    ];
    let targets = compose_targets(&rows);
    let target = &targets[0];
    assert_eq!(target.stopped, 1);
    assert_eq!(target.instances.len(), 1);
    assert!(target.mixed);
    assert_eq!(target.platform, "");
    assert_eq!(
        target.image_ref, "nginx:1",
        "the first container seeds the fold"
    );
    assert_eq!(target.node(), "", "the running instance has no node");
    assert_eq!(
        target.backing_node(),
        "",
        "the first backing container is asked, as Go asks it"
    );

    let mut only_stopped = rows[1].clone();
    only_stopped.container_id = "web-3".to_owned();
    let targets = compose_targets(std::slice::from_ref(&only_stopped));
    assert!(targets[0].instances.is_empty());
    assert_eq!(
        targets[0].backing_node(),
        "node-2",
        "a stopped service still has its node"
    );
}

/// The scan's workloads: one per Compose service, then every standalone container, a container
/// with only one of the two Compose labels counted as standalone.
#[test]
fn the_scan_lists_compose_services_then_standalone_containers() {
    let mut half = container("half", "agent-1", None, "redis:7");
    half.compose_project = Some("media".to_owned());
    let rows = [
        container("solo", "agent-1", None, "redis:7"),
        container("web-1", "agent-1", Some(("media", "web")), "nginx:1"),
        container("web-2", "agent-1", Some(("media", "web")), "nginx:1"),
        half,
    ];
    let workloads = scan_workloads(&rows);
    let names: Vec<&str> = workloads
        .iter()
        .map(|workload| workload.target.name.as_str())
        .collect();
    assert_eq!(names, ["media/web", "solo", "half"]);
    assert_eq!(
        workloads[0].skip, SCAN_SKIP_MIXED,
        "the two instances run different digests"
    );
    assert_eq!(workloads[1].digest, "sha256:solo");
}
