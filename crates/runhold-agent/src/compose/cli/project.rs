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

//! Checks 1, 2, 3, 6a, 6 and 7 (Go's `checks.go`, its middle): the CLI and the credential, the
//! project's own files, and what the project declares about the service now.

use runhold_docker::{CallContext, ContextError};

use super::instances::Observed;
use super::invoke::{NameList, config_hash, list_names, working_dir};
use super::preflight::{Binding, Options, Target};
use super::refusal::{Error, Reason, quoted, refuse};
use crate::compose::auth::Resolution;
use crate::compose::probe;
use crate::compose::scan::{self, Findings, gofs};

/// Check 1 (`requireCLI`): the pinned plugin is installed and usable, and a credential exists
/// for the registry the pull will contact. Answers the plugin's absolute path.
///
/// The plugin is required at its pinned path rather than resolved through a search an
/// operator's Docker config can redirect: a refresh must run the binary Runhold shipped.
pub(super) async fn require_cli(
    cx: &CallContext,
    opts: &Options,
    binding: &Binding,
) -> Result<String, Error> {
    let plugin = probe::require_plugin(&opts.plugin_path).map_err(|_| {
        refuse(
            Reason::CliUnavailable,
            "the pinned Compose plugin is not usable",
        )
    })?;
    if let Err(error) = probe::probe_cli(cx, opts.runner.as_ref(), &opts.plugin_path).await {
        // Only a refusal is a verdict: the probe answers a caller-context cancellation as
        // something else, and reporting that as "the plugin is unusable" would record an agent
        // shutting down as a permanent fact about the operator's node.
        if !error.is_refused() {
            return Err(Error::Failed(format!("probe the Compose CLI: {error}")));
        }
        return Err(refuse(
            Reason::CliUnavailable,
            "the Compose plugin did not report a usable version",
        )
        .into());
    }
    // No config is a real state (none mounted, or one this agent refused to hand to the CLI):
    // the only image that can still be pulled is one the controller resolved with no credential.
    let Some(config) = &opts.docker_config else {
        if binding.anonymously_resolved {
            return Ok(plugin);
        }
        return Err(refuse(
            Reason::NoCredential,
            format!(
                "no usable Docker config on this node, and {} was not resolved anonymously",
                binding.registry_host
            ),
        )
        .into());
    };
    let resolution = Resolution::from_anonymously_resolved(binding.anonymously_resolved);
    if config.permit(&binding.registry_host, resolution).is_err() {
        return Err(refuse(
            Reason::NoCredential,
            format!(
                "no usable credential for {} on this node",
                binding.registry_host
            ),
        )
        .into());
    }
    Ok(plugin)
}

/// Checks 2, 3 and 6a (`checkProjectFiles`): the project is a shape this refresh can account
/// for, its files are readable, they mean the same file to the daemon, and the target service
/// resolves to exactly one image.
///
/// The scan is re-run here rather than reused from the capability report: a file edited in
/// between is precisely what the re-check exists to catch.
pub(super) async fn check_project_files(
    cx: &CallContext,
    opts: &Options,
    target: &Target,
) -> Result<Findings, Error> {
    let findings = scan_project(cx, opts).await?;
    // The working directory is checked alongside the files, canonicalized the same way: Compose
    // resolves every relative path against it, so one the agent cannot open, or one resolving
    // through a symlink to somewhere the daemon does not see, breaks every path beneath it.
    let Ok(working_dir) = gofs::eval_symlinks(&working_dir(&opts.project)) else {
        return Err(refuse(
            Reason::FilesUnreadable,
            "the project's working directory cannot be resolved",
        )
        .into());
    };
    let mut paths = Vec::with_capacity(findings.paths.len() + 1);
    paths.push(working_dir);
    paths.extend(findings.paths.iter().cloned());
    if probe::probe_readable(&paths).is_err() {
        return Err(refuse(
            Reason::FilesUnreadable,
            "a file this project depends on cannot be read",
        )
        .into());
    }
    if probe::prove_path_identity(&opts.environment, &paths).is_err() {
        return Err(refuse(
            Reason::PathIdentityUnproven,
            "the agent cannot prove it reads the same project files the daemon reads",
        )
        .into());
    }
    // 6a. The scan refuses every secondary image source it knows of, so a service that came
    // through it with an image named has exactly one; one with none names nothing `--pull
    // always` could act on.
    if findings
        .images
        .get(&target.service)
        .is_none_or(String::is_empty)
    {
        return Err(refuse(
            Reason::ProjectUnsupported,
            format!(
                "service {} does not resolve to exactly one image",
                quoted(&target.service)
            ),
        )
        .into());
    }
    Ok(findings)
}

/// Reads the project's own files (`scanProject`), separating a verdict about them from a
/// failure to reach one. The scan blocks, so it runs on the blocking pool.
pub(super) async fn scan_project(cx: &CallContext, opts: &Options) -> Result<Findings, Error> {
    let project = scan::Project {
        working_dir: working_dir(&opts.project),
        config_files: opts.project.config_files.clone(),
        env_files: opts.project.env_files.clone(),
    };
    let limits = opts.limits;
    let scan_cx = cx.clone();
    let scanned =
        match tokio::task::spawn_blocking(move || scan::scan(&scan_cx, &project, &limits)).await {
            Ok(scanned) => scanned,
            Err(joined) if joined.is_panic() => std::panic::resume_unwind(joined.into_panic()),
            // Only a runtime shutting down cancels a blocking task before it runs: the scan was
            // interrupted, as a cancelled context would have interrupted it.
            Err(_) => Err(scan::Error::Interrupted(ContextError::Canceled)),
        };
    match scanned {
        Ok(findings) => Ok(findings),
        // A refusal is permanent, a cancelled caller context something else entirely: flattening
        // both into "unsupported project shape" would blame the operator's Compose file for an
        // agent shutting down.
        Err(error) if !error.is_refused() => {
            Err(Error::Failed(format!("scan the Compose project: {error}")))
        }
        Err(_) => Err(refuse(
            Reason::ProjectUnsupported,
            "the project's files are a shape this refresh cannot account for",
        )
        .into()),
    }
}

/// The rest of check 6 and check 7 (`checkDeclaration`): the project still declares the service,
/// and its declaration is the one the running instances were created from.
pub(super) async fn check_declaration(
    cx: &CallContext,
    opts: &Options,
    plugin: &str,
    target: &Target,
    observed: &Observed,
) -> Result<String, Error> {
    let services = list_names(cx, opts, plugin, NameList::Services).await?;
    // A service the project no longer declares is the orphan case: `up` would not refresh its
    // containers, it would fail to find them.
    if !services.contains(&target.service) {
        return Err(refuse(
            Reason::ServiceNotDeclared,
            format!(
                "project {} no longer declares service {}",
                quoted(&target.project),
                quoted(&target.service)
            ),
        )
        .into());
    }
    let hash = config_hash(cx, opts, plugin, &target.service).await?;
    // Necessary but not sufficient: Compose's service hash zeroes build, pull policy, scale,
    // replicas, depends_on and profiles before hashing. The argv pins each of them explicitly;
    // this check covers everything else.
    if hash != observed.config_hash {
        return Err(refuse(
            Reason::ConfigHashDrift,
            format!(
                "the declaration for {} has changed since its instances were created",
                quoted(&target.service)
            ),
        )
        .into());
    }
    Ok(hash)
}
