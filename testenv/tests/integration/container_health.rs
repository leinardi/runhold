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

//! QA-133: a container's last healthcheck probes, read through `GET /api/containers/{id}/health`.

use std::time::Duration;

use serde::Deserialize;
use testenv::config::ENV_IDS;
use testenv_core::bollard::models::{ContainerCreateBody, HealthConfig};

use crate::actions::controller_with_manager_agent;
use crate::docker::{ALPINE_IMAGE, create_container, pull_image, wait_controller_has_container};
use crate::processes::eventually;
use crate::testing::{Fatal, TestHandle, TestResult, cluster, swarm};

/// How often the daemon probes the container: fast enough to fill its five-entry log quickly.
const PROBE_INTERVAL: Duration = Duration::from_secs(1);
/// Long enough for more probes than Docker keeps, with room for a slow engine.
const PROBES_WAIT: Duration = Duration::from_secs(60);
/// The credential each probe prints; it must never reach the API answer.
const SECRET: &str = "hunter2-qa133";
/// The most probes and output bytes the controller answers.
const MAX_PROBES: usize = 5;
const OUTPUT_MAX_BYTES: usize = 4099;

#[derive(Debug, Deserialize)]
#[serde(rename_all = "camelCase")]
struct Health {
    status: Option<String>,
    failing_streak: Option<i64>,
    probes: Vec<Probe>,
}

#[derive(Debug, Deserialize)]
#[serde(rename_all = "camelCase")]
struct Probe {
    exit_code: Option<i64>,
    output: String,
    truncated: bool,
}

/// A container whose every probe fails after printing a URL with a password in it, and more
/// output than the controller answers.
async fn start_failing_probe_container(test: &TestHandle) -> Result<String, Fatal> {
    pull_image(test, swarm(), ALPINE_IMAGE).await?;
    let interval = i64::try_from(PROBE_INTERVAL.as_nanos()).unwrap_or(i64::MAX);
    let probe = format!(
        "echo \"probe failed: postgres://admin:{SECRET}@db:5432/app\"; head -c 6000 /dev/zero | tr '\\0' x; exit 1"
    );
    create_container(
        test,
        swarm(),
        &ENV_IDS.resource_name(&cluster().spec.env_id, "qa133-health"),
        ContainerCreateBody {
            image: Some(ALPINE_IMAGE.to_owned()),
            cmd: Some(vec!["sleep".to_owned(), "3600".to_owned()]),
            healthcheck: Some(HealthConfig {
                test: Some(vec!["CMD-SHELL".to_owned(), probe]),
                interval: Some(interval),
                timeout: Some(interval),
                retries: Some(1),
                ..HealthConfig::default()
            }),
            ..ContainerCreateBody::default()
        },
        true,
    )
    .await
}

/// The answer holds at most Docker's five probes, each output redacted and within the tail cap.
/// The wait runs past the sixth failure, so the cap is proved on a log Docker has already rolled.
pub async fn answers_redacted_capped_probes(test: TestHandle) -> TestResult {
    let api = controller_with_manager_agent(&test).await?;
    let container_id = start_failing_probe_container(&test).await?;
    wait_controller_has_container(&test, &api, &container_id).await?;

    let path = format!("/api/containers/{container_id}/health");
    let mut health = None;
    eventually(
        &test,
        PROBES_WAIT,
        "more failed probes than Docker keeps",
        async || {
            let answer: Health = api.get_json(test.ctx(), &path).await?;
            if answer.failing_streak.unwrap_or_default()
                > i64::try_from(MAX_PROBES).unwrap_or(i64::MAX)
            {
                health = Some(answer);
                Ok(())
            } else {
                Err(format!("failing streak {:?}", answer.failing_streak))
            }
        },
    )
    .await?;
    let Some(health) = health else {
        return Err(test.fatal("the wait ended with no answer kept"));
    };

    if health.status.as_deref() != Some("unhealthy") {
        test.error(format!("status {:?}, want unhealthy", health.status));
    }
    if health.probes.is_empty() || health.probes.len() > MAX_PROBES {
        test.error(format!(
            "{} probes, want 1 to {MAX_PROBES}",
            health.probes.len()
        ));
    }
    for probe in &health.probes {
        if probe.exit_code != Some(1) {
            test.error(format!("exit code {:?}, want 1", probe.exit_code));
        }
        if probe.output.contains(SECRET) {
            test.error(format!(
                "the probe output carries the password: {}",
                &probe.output[..80.min(probe.output.len())]
            ));
        }
        // The start is kept, the URL's userinfo masked.
        if !probe
            .output
            .starts_with("probe failed: postgres://***@db:5432/app")
        {
            test.error(format!(
                "the probe output lost its context: {}",
                &probe.output[..80.min(probe.output.len())]
            ));
        }
        if probe.output.len() > OUTPUT_MAX_BYTES {
            test.error(format!(
                "{} output bytes, want at most {OUTPUT_MAX_BYTES}",
                probe.output.len()
            ));
        }
        // Docker kept 4096 of the probe's 6000-odd bytes, so the answer says its end is gone.
        if !probe.truncated {
            test.error("the probe output is not marked cut");
        }
    }
    Ok(())
}
