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

//! Roles and API tokens (`test/integration/auth_test.go`).

use reqwest::Method;
use testenv::launcher::{ApiToken, Auth};
use testenv_core::redact::Secret;

use crate::processes::{ControllerOpts, start_controller};
use crate::testing::{OrFatal as _, TestHandle, TestResult};

/// Go: `TestAuth_RolesAndTokens`.
pub async fn roles_and_tokens(test: TestHandle) -> TestResult {
    // The controller reads the token files once, at startup.
    let dir = tempfile::tempdir().or_fatal(&test)?;
    let mut tokens = Vec::new();
    for (name, value) in [("viewer", "viewer-tok"), ("admin", "admin-tok")] {
        let token_file = dir.path().join(format!("{name}.token"));
        std::fs::write(&token_file, value).or_fatal(&test)?;
        tokens.push(ApiToken {
            name: name.to_owned(),
            role: name.to_owned(),
            token_file,
        });
    }
    let api = start_controller(
        &test,
        &ControllerOpts {
            auth: Auth::ApiTokens(tokens),
            ..ControllerOpts::default()
        },
    )
    .await?;
    let viewer = api.clone().with_token(Secret::new("viewer-tok"));
    let admin = api.clone().with_token(Secret::new("admin-tok"));

    for (name, client, method, path, want) in [
        (
            "viewer_can_list_agents",
            &viewer,
            Method::GET,
            "/api/agents",
            200,
        ),
        (
            "viewer_cannot_restart_service",
            &viewer,
            Method::POST,
            "/api/services/fake-svc/restart",
            403,
        ),
        (
            "admin_restart_unknown_returns_404",
            &admin,
            Method::POST,
            "/api/services/fake-svc/restart",
            404,
        ),
        (
            "no_token_returns_401",
            &api,
            Method::GET,
            "/api/agents",
            401,
        ),
    ] {
        test.run(name, async |sub| {
            let (status, body) = client
                .call(sub.ctx(), method, path, None)
                .await
                .or_fatal(&sub)?;
            if status != want {
                sub.error(format!("{path}: {status}, want {want}: {body}"));
            }
            Ok(())
        })
        .await;
    }
    Ok(())
}
