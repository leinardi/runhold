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

//! The controller's probes and agent enrollment (`test/integration/enrollment_test.go`).

use testenv::api::{Agent, EnrollRequest};
use testenv_core::redact::Secret;

use crate::processes::{ControllerOpts, bootstrap_token, start_controller};
use crate::testing::{OrFatal as _, TestHandle, TestResult};

fn enroll_body(hostname: &str, swarm_role: &str) -> EnrollRequest {
    EnrollRequest {
        hostname: hostname.to_owned(),
        os: "linux".to_owned(),
        arch: "amd64".to_owned(),
        engine_version: "27.0.0".to_owned(),
        swarm_role: swarm_role.to_owned(),
    }
}

/// Go: `TestController_Healthz`.
pub async fn controller_healthz(test: TestHandle) -> TestResult {
    let api = start_controller(
        &test,
        &ControllerOpts {
            debug_endpoints: true,
            ..ControllerOpts::default()
        },
    )
    .await?;
    for path in ["/healthz", "/readyz"] {
        let status = api.get_status(test.ctx(), path).await.or_fatal(&test)?;
        if status != 200 {
            test.error(format!("GET {path}: {status}, want 200"));
        }
    }
    Ok(())
}

/// Go: `TestAgent_Enrollment`.
pub async fn agent_enrollment(test: TestHandle) -> TestResult {
    let api = start_controller(
        &test,
        &ControllerOpts {
            debug_endpoints: true,
            ..ControllerOpts::default()
        },
    )
    .await?;

    test.run("valid_enroll_succeeds", async |sub| {
        let enrolled = api
            .enroll(
                sub.ctx(),
                &bootstrap_token(),
                &enroll_body("node-enroll-1", "worker"),
            )
            .await
            .or_fatal(&sub)?;
        if enrolled.agent_id.is_empty() || enrolled.agent_token.expose().is_empty() {
            sub.error(format!("empty agent id or token: {enrolled:?}"));
        }
        Ok(())
    })
    .await;

    test.run("wrong_token_rejected", async |sub| {
        let status = api
            .enroll_status(
                sub.ctx(),
                &Secret::new("wrong"),
                &enroll_body("bad-node", "worker"),
            )
            .await
            .or_fatal(&sub)?;
        if status != 401 {
            sub.error(format!("enroll with a wrong token: {status}, want 401"));
        }
        Ok(())
    })
    .await;

    // A hostname is enrolled once: a second enrollment is a conflict until an admin revokes the
    // first agent, and the first agent's token keeps working meanwhile.
    test.run("duplicate_hostname_conflicts", async |sub| {
        let first = api
            .enroll(
                sub.ctx(),
                &bootstrap_token(),
                &enroll_body("dup-node", "worker"),
            )
            .await
            .or_fatal(&sub)?;
        let status = api
            .enroll_status(
                sub.ctx(),
                &bootstrap_token(),
                &enroll_body("dup-node", "manager"),
            )
            .await
            .or_fatal(&sub)?;
        if status != 409 {
            return Err(sub.fatal(format!("second enrollment of dup-node: {status}, want 409")));
        }
        let agents: Vec<Agent> = api.agents(sub.ctx()).await.or_fatal(&sub)?;
        let matching: Vec<&str> = agents
            .iter()
            .filter(|agent| agent.hostname == "dup-node")
            .map(|agent| agent.agent_id.as_str())
            .collect();
        if matching != [first.agent_id.as_str()] {
            sub.error(format!(
                "agents on dup-node: {matching:?}, want only {}",
                first.agent_id
            ));
        }
        Ok(())
    })
    .await;
    Ok(())
}
