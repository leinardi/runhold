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

//! The argv of the one mutating Compose command (Go's `composecli.RefreshArgs` and its
//! `projectArgs` prefix).
//!
//! Shared because the operator is shown the exact command before authorizing it: the controller
//! renders it from the invocation a node reported, the agent starts the child with it, and the two
//! agree only if both come from here.

use crate::go_path;

/// The project half of an invocation, as the agent's configuration or its capability report holds
/// it (Go's `config.ComposeProjectConfig`).
#[derive(Clone, Copy, Debug, Default, PartialEq, Eq)]
pub struct Project<'project> {
    /// The Compose project name.
    pub project_name: &'project str,
    /// The absolute directory Compose runs in.
    pub working_dir: &'project str,
    /// The project's Compose files, relative to `working_dir`.
    pub config_files: &'project [String],
    /// The project's env files, relative to `working_dir`.
    pub env_files: &'project [String],
    /// The Compose profiles to activate.
    pub profiles: &'project [String],
}

/// Why no refresh argv can be built (the three refusals of Go's `RefreshArgs`).
#[derive(Clone, Copy, Debug, PartialEq, Eq, thiserror::Error)]
pub enum ArgvError {
    /// The service is blank.
    #[error("the invocation names no Compose service")]
    NoService,
    /// The service is not a Compose service name; a value starting with `-` would land as a flag.
    #[error("the service is not a Compose service name")]
    NotServiceName,
    /// No frozen instance count.
    #[error("the invocation carries no frozen instance count")]
    NoScale,
}

/// The argv prefix every invocation shares (`projectArgs`), followed by `tail`.
///
/// Every file path is made absolute. The configuration stores them relative to `working_dir`, but
/// Compose resolves `--file` and `--env-file` against the process's working directory
/// (`--project-directory` only rebases the paths inside the model), and the agent's own is not the
/// project's: a relative `--file compose.yaml` would read `/compose.yaml`.
#[must_use]
pub fn project_args(project: &Project<'_>, tail: &[&str]) -> Vec<String> {
    let mut argv = vec![
        "--project-name".to_owned(),
        project.project_name.to_owned(),
        "--project-directory".to_owned(),
        project.working_dir.to_owned(),
    ];
    for file in project.config_files {
        argv.push("--file".to_owned());
        argv.push(go_path::join(project.working_dir, file));
    }
    for env_file in project.env_files {
        argv.push("--env-file".to_owned());
        argv.push(go_path::join(project.working_dir, env_file));
    }
    for profile in project.profiles {
        argv.push("--profile".to_owned());
        argv.push(profile.clone());
    }
    argv.extend(tail.iter().map(|word| (*word).to_owned()));
    argv
}

/// The argv of a Compose digest refresh, without the plugin itself (`RefreshArgs`).
///
/// Every flag is load-bearing: `--pull always` is the operation, `--no-deps` keeps it to this
/// service, `--no-build` refuses to build, `--scale <service>=<frozen count>` pins the count
/// Compose's own hash ignores, and `--detach` makes it return.
///
/// # Errors
///
/// [`ArgvError`] for a blank service, one that is not a Compose service name, or no frozen count.
pub fn refresh_args(
    project: &Project<'_>,
    service: &str,
    scale: usize,
) -> Result<Vec<String>, ArgvError> {
    if service.trim().is_empty() {
        return Err(ArgvError::NoService);
    }
    if !is_service_name(service) {
        return Err(ArgvError::NotServiceName);
    }
    if scale < 1 {
        return Err(ArgvError::NoScale);
    }
    let scale = format!("{service}={scale}");
    Ok(project_args(
        project,
        &[
            "up",
            "--detach",
            "--pull",
            "always",
            "--no-deps",
            "--no-build",
            "--scale",
            &scale,
            service,
        ],
    ))
}

/// Whether `service` has Compose's own name shape, `^[a-zA-Z0-9][a-zA-Z0-9._-]*$`
/// (`serviceNamePattern`).
fn is_service_name(service: &str) -> bool {
    let mut bytes = service.bytes();
    bytes
        .next()
        .is_some_and(|first| first.is_ascii_alphanumeric())
        && bytes.all(|byte| byte.is_ascii_alphanumeric() || matches!(byte, b'.' | b'_' | b'-'))
}
