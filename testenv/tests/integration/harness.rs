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

//! The harness's own checks: nothing of a run is left after `down`, the sweep keeps what a
//! failed run kept, and the fake agent speaks the protocol the controller under test expects.

use std::collections::HashMap;
use std::sync::{Arc, Mutex, PoisonError};
use std::time::Duration;

use jiff::{SignedDuration, Timestamp};
use testenv::Cluster;
use testenv::api::{AgentStatus, EnrollRequest};
use testenv::config::{ENV_IDS, KEEP_LABEL, KEEP_VALUE, LABELS};
use testenv::fake_agent::FakeAgent;
use testenv::launcher::Ping;
use testenv_core::bollard::models::NetworkCreateRequest;
use testenv_core::bollard::query_parameters::{ListContainersOptions, ListNetworksOptions};
use testenv_core::context::Context;
use testenv_core::redact::Logger;
use testenv_core::sweep_rules::{Owner, current_owner};

use crate::processes::{
    ControllerOpts, INVENTORY_WAIT, bootstrap_token, eventually, start_controller,
};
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

/// The keep control for the sweep (docs/internal/history/rust-port.md, decision 8): two abandoned
/// environments, each one host network started two hours ago by a process of this host that has
/// exited, one of them kept by a failed run. The sweep removes the other and keeps it, saying why;
/// then the test removes it.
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

/// A hello at another protocol version is refused (M7 decision 1): the controller closes the
/// socket with 1008 and the reason, never lists the agent online, and once the socket has
/// closed writes the reason to the agent's `lastError`. Rust-only: Go accepted any version.
pub async fn fake_agent_refused_hello(test: TestHandle) -> TestResult {
    const HOSTNAME: &str = "fake-agent-refused";
    const REASON: &str = "protocol version 5 not supported; controller speaks 1";
    let api = start_controller(&test, &ControllerOpts::default()).await?;
    let request = EnrollRequest {
        hostname: HOSTNAME.to_owned(),
        os: "linux".to_owned(),
        arch: "amd64".to_owned(),
        engine_version: "27.5.1".to_owned(),
        swarm_role: "none".to_owned(),
    };
    let agent = FakeAgent::enroll_and_connect(test.ctx(), &api, &bootstrap_token(), &request)
        .await
        .or_fatal(&test)?;
    agent.hello_at(HOSTNAME, 5).await.or_fatal(&test)?;
    eventually(
        &test,
        INVENTORY_WAIT,
        "the refused socket closes",
        async || match agent.close_frame() {
            Some(frame) if agent.is_closed() => {
                if frame.code == 1008 && frame.reason == REASON {
                    Ok(())
                } else {
                    Err(format!("closed with {frame:?}"))
                }
            }
            frame => Err(format!("not closed yet ({frame:?})")),
        },
    )
    .await?;
    eventually(
        &test,
        INVENTORY_WAIT,
        "the refusal is recorded",
        async || {
            let agents = api.agents(test.ctx()).await?;
            let listed = agents
                .iter()
                .find(|listed| listed.hostname == HOSTNAME)
                .ok_or_else(|| format!("{HOSTNAME} not listed in {agents:?}"))?;
            if listed.status == AgentStatus::Online {
                return Err(format!("a refused agent is listed online: {listed:?}"));
            }
            if listed.last_error.as_deref() == Some(REASON) {
                Ok(())
            } else {
                Err(format!("lastError is {:?}", listed.last_error))
            }
        },
    )
    .await?;
    agent.close().await;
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

/// The fake agent against the controller under test: it enrolls, connects and says hello, and
/// is listed online under its hostname; it answers the controller's pings: the controller closes
/// a session after two unanswered ones (`maxMissedPongs`), so a third ping proves the pongs
/// count, and the agent is still online after it, with a heartbeat sent in between. Its close
/// with 1000 is answered with 1000 (finding 249).
pub async fn fake_agent_hello(test: TestHandle) -> TestResult {
    const HOSTNAME: &str = "fake-agent-hello";
    let ping = Ping {
        interval: Duration::from_secs(5),
        timeout: Duration::from_secs(2),
    };
    let api = start_controller(
        &test,
        &ControllerOpts {
            ping: Some(ping),
            ..ControllerOpts::default()
        },
    )
    .await?;
    let request = EnrollRequest {
        hostname: HOSTNAME.to_owned(),
        os: "linux".to_owned(),
        arch: "amd64".to_owned(),
        engine_version: "27.5.1".to_owned(),
        swarm_role: "none".to_owned(),
    };
    let agent = FakeAgent::enroll_and_connect(test.ctx(), &api, &bootstrap_token(), &request)
        .await
        .or_fatal(&test)?;
    agent.hello(HOSTNAME).await.or_fatal(&test)?;
    let online = async || {
        let agents = api.agents(test.ctx()).await?;
        if agents
            .iter()
            .any(|listed| listed.hostname == HOSTNAME && listed.status == AgentStatus::Online)
        {
            Ok(())
        } else {
            Err(format!("{HOSTNAME} not online in {agents:?}"))
        }
    };
    eventually(&test, INVENTORY_WAIT, "the fake agent is online", online).await?;
    agent.heartbeat().await.or_fatal(&test)?;

    let pings = |agent: &FakeAgent| {
        agent
            .received()
            .iter()
            .filter(|envelope| envelope["type"] == "ping")
            .count()
    };
    eventually(
        &test,
        ping.interval * 4,
        "three pings received",
        async || {
            let seen = pings(&agent);
            if seen >= 3 {
                Ok(())
            } else {
                Err(format!("{seen} pings so far"))
            }
        },
    )
    .await?;
    eventually(&test, INVENTORY_WAIT, "the fake agent stays online", online).await?;
    // The close handshake completes: the controller answers the agent's 1000 with 1000.
    let answer = agent.close_normally(INVENTORY_WAIT).await.or_fatal(&test)?;
    if answer.code != 1000 {
        return Err(test.fatal(format!("the close was answered with {answer:?}")));
    }
    Ok(())
}
