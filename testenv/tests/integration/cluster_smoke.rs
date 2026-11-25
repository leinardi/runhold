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

//! The cluster the suite runs on: every node Ready, and a replicated and a global service run.

use testenv_core::bollard::models::NodeState;
use testenv_core::bollard::query_parameters::ListNodesOptions;

use crate::swarm::{Mode, deploy_nginx, op};
use crate::testing::{TestHandle, TestResult, cluster, swarm};

/// Go: `TestCluster_SwarmSmoke`.
pub async fn swarm_smoke(test: TestHandle) -> TestResult {
    test.run("all_nodes_ready", async |sub| {
        // Go's checkNodesReady: exactly the managers and workers, every one Ready.
        let listed = op(sub.ctx(), swarm().list_nodes(None::<ListNodesOptions>))
            .await
            .map_err(|error| sub.fatal(format!("list swarm nodes: {error}")))?;
        let want = cluster().nodes.len();
        if listed.len() != want {
            sub.error(format!("expected {want} nodes, got {}", listed.len()));
        }
        for node in &listed {
            let state = node.status.as_ref().and_then(|status| status.state);
            if state != Some(NodeState::READY) {
                let hostname = node
                    .description
                    .as_ref()
                    .and_then(|description| description.hostname.clone())
                    .unwrap_or_default();
                sub.error(format!("node {hostname} should be Ready, is {state:?}"));
            }
        }
        Ok(())
    })
    .await;

    test.run("replicated_service", async |sub| {
        deploy_nginx(&sub, "nginx-replicated", Mode::Replicated, 3)
            .await
            .map(|_| ())
    })
    .await;

    test.run("global_service", async |sub| {
        let total = cluster().nodes.len();
        deploy_nginx(&sub, "nginx-global", Mode::Global, total)
            .await
            .map(|_| ())
    })
    .await;
    Ok(())
}
