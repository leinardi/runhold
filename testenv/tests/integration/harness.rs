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
 * Adapted from swarm-scheduler-exporter/testenv/tests/integration/harness.rs at 2b6846a0f521, originally MIT, Copyright (c) 2026 Roberto Leinardi.
 */

//! The harness's own checks: nothing of a run is left after `down`, and the sweep keeps what a
//! failed run kept.

use std::collections::HashMap;
use std::sync::{Arc, Mutex, PoisonError};

use bollard::models::NetworkCreateRequest;
use bollard::query_parameters::{ListContainersOptions, ListNetworksOptions};
use jiff::{SignedDuration, Timestamp};
use testenv::Cluster;
use testenv::config::{ENV_IDS, KEEP_LABEL, KEEP_VALUE, LABELS};
use testenv_core::context::Context;
use testenv_core::redact::Logger;
use testenv_core::sweep_rules::{Owner, current_owner};

use crate::swarm::{op, teardown_ctx};
use crate::testing::{OrFatal as _, TestHandle, TestResult, cluster};

/// After `down`, the host has no container or network of the run left.
pub async fn assert_nothing_left(ctx: &Context, cluster: &Cluster) -> Result<(), String> {
    let (containers, networks) = count_env(ctx, &cluster.spec.env_id).await?;
    if containers == 0 && networks == 0 {
        return Ok(());
    }
    Err(format!(
        "{containers} containers and {networks} networks still carry the envid"
    ))
}

/// The containers and networks on the host that carry `env_id`.
async fn count_env(ctx: &Context, env_id: &str) -> Result<(usize, usize), String> {
    let filters = HashMap::from([("label".to_owned(), vec![ENV_IDS.label_filter(env_id)])]);
    let host = cluster().host_client();
    let containers = op(
        ctx,
        host.list_containers(Some(ListContainersOptions {
            all: true,
            filters: Some(filters.clone()),
            ..ListContainersOptions::default()
        })),
    )
    .await
    .map_err(|error| format!("list containers: {error}"))?;
    let networks = op(
        ctx,
        host.list_networks(Some(ListNetworksOptions {
            filters: Some(filters),
        })),
    )
    .await
    .map_err(|error| format!("list networks: {error}"))?;
    Ok((containers.len(), networks.len()))
}

/// The keep control for the sweep (docs/rust-port.md, decision 8): two abandoned environments,
/// each one host network started two hours ago by a process of this host that has exited, one
/// of them kept by a failed run. The sweep removes the other and keeps it, saying why; then the
/// test removes it.
pub async fn sweep_keeps_retained(test: TestHandle) -> TestResult {
    let ctx = test.ctx().clone();
    let owner = dead_owner().or_fatal(&test)?;
    let started = Timestamp::now()
        .checked_sub(SignedDuration::from_secs(2 * 3600))
        .or_fatal(&test)?;
    let kept = ENV_IDS.generate().or_fatal(&test)?;
    let swept = ENV_IDS.generate().or_fatal(&test)?;
    for env_id in [kept.clone(), swept.clone()] {
        let cleanup_t = test.clone();
        test.cleanup(move || async move {
            if let Err(error) = testenv::cleanup(&teardown_ctx(), &env_id).await {
                cleanup_t.error(format!("cleanup {env_id}: {error}"));
            }
        });
    }
    for (env_id, keep) in [(&kept, true), (&swept, false)] {
        let mut labels = LABELS.run_labels(env_id, &owner, started);
        if keep {
            labels.insert(KEEP_LABEL.to_owned(), KEEP_VALUE.to_owned());
        }
        let name = ENV_IDS.resource_name(env_id, "net");
        op(
            &ctx,
            cluster()
                .host_client()
                .create_network(NetworkCreateRequest {
                    name: name.clone(),
                    driver: Some("bridge".to_owned()),
                    labels: Some(labels),
                    ..NetworkCreateRequest::default()
                }),
        )
        .await
        .map_err(|error| test.fatal(format!("create network {name}: {error}")))?;
    }

    let lines = Arc::new(Mutex::new(Vec::new()));
    let logger = {
        let lines = Arc::clone(&lines);
        Logger::new(move |line| {
            lines
                .lock()
                .unwrap_or_else(PoisonError::into_inner)
                .push(line.to_owned());
        })
    };
    testenv::sweep(&ctx, &cluster().spec.env_id, &logger)
        .await
        .or_fatal(&test)?;

    let (_, kept_networks) = count_env(&ctx, &kept).await.or_fatal(&test)?;
    let (_, swept_networks) = count_env(&ctx, &swept).await.or_fatal(&test)?;
    if kept_networks != 1 || swept_networks != 0 {
        return Err(test.fatal(format!(
            "after the sweep: the kept environment has {kept_networks} networks (want 1), the \
             abandoned one {swept_networks} (want 0)"
        )));
    }
    let transcript = lines
        .lock()
        .unwrap_or_else(PoisonError::into_inner)
        .join("\n");
    let said_kept = transcript.lines().any(|line| {
        line.contains(&format!("other_envid={kept}")) && line.contains("kept after a failure")
    });
    if !said_kept {
        return Err(test.fatal(format!(
            "the sweep did not log why it kept {kept}:\n{transcript}"
        )));
    }

    testenv::cleanup(&ctx, &kept).await.or_fatal(&test)?;
    let (_, left) = count_env(&ctx, &kept).await.or_fatal(&test)?;
    if left != 0 {
        return Err(test.fatal(format!(
            "the kept environment still has {left} networks after its cleanup"
        )));
    }
    Ok(())
}

/// This host and PID namespace, with the PID of a process that has exited.
fn dead_owner() -> Result<Owner, String> {
    let mut child = std::process::Command::new("true")
        .spawn()
        .map_err(|error| format!("start a short-lived process: {error}"))?;
    let pid = child.id();
    child
        .wait()
        .map_err(|error| format!("wait for the short-lived process: {error}"))?;
    let owner = current_owner().map_err(|error| error.to_string())?;
    Ok(Owner {
        pid: i64::from(pid),
        ..owner
    })
}
