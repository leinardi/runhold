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

//! What a preflight is given and what it establishes (Go's `composecli.go`): the dispatched
//! target and binding, the node's facts, and the two entry points, [`preflight`] and
//! [`check_declared_resources`].

use std::collections::BTreeMap;
use std::sync::Arc;

use runhold_docker::{CallContext, ContainerInfo, NetworkInfo, VolumeInfo};
use runhold_protocol::go_text::quote;
use runhold_protocol::wire::{COMPOSE_REFRESH_REQUEST_VERSION, ComposeRefreshRequest};

use super::instances::{check_binding, check_instances, collect_instances};
use super::project::{check_declaration, check_project_files, require_cli, scan_project};
use super::refusal::{Error, Reason, Refusal, refuse};
use super::resources::{ResourceSnapshot, check_declared};
use crate::compose::auth;
use crate::compose::probe::{self, Environment, Runner};
use crate::compose::scan::Limits;
use crate::config::ComposeProject;

/// What the controller decided this operation is about (Go's `Binding`).
///
/// Three of the fields are re-verified against what the agent observes; the fourth,
/// `anonymously_resolved`, is not, because nothing observable establishes it.
#[derive(Clone, Debug, Default, PartialEq, Eq)]
pub struct Binding {
    /// The reference the controller resolved and checked, compared against what the instances
    /// run.
    pub image_ref: String,
    /// The platform's OS the controller checked the image for, compared against the containers'
    /// own platform (never the node's: a node can run another platform under emulation).
    pub platform_os: String,
    /// Its architecture.
    pub platform_arch: String,
    /// The normalized registry the image comes from, used to decide which credential the pull
    /// needs, and compared against the registry of the observed reference.
    pub registry_host: String,
    /// That a past controller-side registry check succeeded with no credential matched: trusted
    /// controller evidence, consumed as policy input and never re-derived.
    pub anonymously_resolved: bool,
}

/// The Compose service this operation is for.
#[derive(Clone, Debug, Default, PartialEq, Eq, Hash)]
pub struct Target {
    /// The Compose project.
    pub project: String,
    /// The Compose service.
    pub service: String,
}

/// Turns a dispatched request into the target and binding the preflight checks against (`Bind`).
///
/// A version this build does not understand refuses outright rather than being read for the
/// fields it recognizes: a binding is the set of facts a mutation is authorized against, and
/// acting on the understood half of one means running against facts nobody checked.
///
/// # Errors
///
/// A [`Reason::BindingMismatch`] refusal when the request is absent or of another version.
pub fn bind(request: Option<&ComposeRefreshRequest>) -> Result<(Target, Binding), Refusal> {
    let Some(request) = request else {
        return Err(refuse(
            Reason::BindingMismatch,
            "the dispatched action carries no Compose refresh binding",
        ));
    };
    if request.version <= 0 || request.version > COMPOSE_REFRESH_REQUEST_VERSION {
        return Err(refuse(
            Reason::BindingMismatch,
            format!(
                "the Compose refresh binding is schema version {}, which this agent does not \
                 understand",
                request.version
            ),
        ));
    }
    let target = Target {
        project: request.project.clone(),
        service: request.service.clone(),
    };
    let binding = Binding {
        image_ref: request.binding.image_ref.clone(),
        platform_os: request.binding.platform_os.clone(),
        platform_arch: request.binding.platform_arch.clone(),
        registry_host: request.binding.registry_host.clone(),
        anonymously_resolved: request.binding.anonymously_resolved,
    };
    Ok((target, binding))
}

/// Everything the preflight needs from the process around it (Go's `Options`); it mirrors what
/// capability reporting is given, since the two ask the same questions of the same environment.
#[derive(Clone)]
pub struct Options {
    /// The configured entry for the target's project. Its presence is the authoritative gate:
    /// without a configured entry there is no refresh, whatever the labels say.
    pub project: ComposeProject,
    /// Runs a read-only Compose invocation and answers its stdout, bounded.
    pub runner: Arc<dyn Runner>,
    /// The pinned Compose plugin; empty falls back to the agent image's own location.
    pub plugin_path: String,
    /// Where the agent runs, for the path-identity proof.
    pub environment: Environment,
    /// The validated operator Docker config, or `None` when none could be loaded, in which case
    /// only an anonymously-resolved image may be refreshed.
    pub docker_config: Option<auth::Config>,
    /// Bounds the Compose file scan.
    pub limits: Limits,
}

impl std::fmt::Debug for Options {
    fn fmt(&self, formatter: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        formatter
            .debug_struct("Options")
            .field("project", &self.project)
            .field("plugin_path", &self.plugin_path)
            .field("environment", &self.environment)
            .field("docker_config", &self.docker_config)
            .field("limits", &self.limits)
            .finish_non_exhaustive()
    }
}

/// What the agent observes on this node at one moment (Go's `Facts`), passed in rather than
/// fetched by each check, so that one collection serves the whole preflight.
#[derive(Clone, Debug, Default, PartialEq)]
pub struct Facts {
    /// Every container on this engine, not only the target's: which containers back a service is
    /// itself one of the answers.
    pub containers: Vec<ContainerInfo>,
    /// Every network.
    pub networks: Vec<NetworkInfo>,
    /// Every volume.
    pub volumes: Vec<VolumeInfo>,
}

/// What a passing preflight establishes (Go's `Result`), including the values the execution step
/// carries forward rather than recomputes.
#[derive(Clone, Debug, Default, PartialEq, Eq)]
pub struct Admission {
    /// The instances backing the service, sorted: the frozen target set.
    pub container_ids: Vec<String>,
    /// The observed running count, frozen here. `up` runs with it pinned, because Compose's own
    /// service hash excludes scale and an unpinned `up` would quietly add a container.
    pub scale: usize,
    /// The config hash both sides agreed on.
    pub config_hash: String,
    /// The reference every instance runs.
    pub image_ref: String,
    /// The project's declared network keys, each proven to exist with Compose identity.
    pub declared_networks: Vec<String>,
    /// The project's declared volume keys, likewise.
    pub declared_volumes: Vec<String>,
    /// The identity of every one of those objects when the check ran: the before-image the
    /// postcondition compares against.
    pub resources: ResourceSnapshot,
    /// The absolute path of the pinned plugin this preflight resolved, so the execution step runs
    /// the binary the checks were made against.
    pub plugin: String,
}

/// Verifies everything that must hold before a Compose digest refresh may run (`Preflight`).
///
/// The cheapest disqualifying facts come first, then the ones that cost a process, so a project
/// that can never be refreshed does not pay for a CLI invocation to find out.
///
/// # Errors
///
/// An [`Error::Refused`] verdict, or an [`Error::Failed`] that says nothing about the project
/// (the caller's context ended, a scan was interrupted).
pub async fn preflight(
    cx: &CallContext,
    opts: &Options,
    target: &Target,
    binding: &Binding,
    facts: &Facts,
) -> Result<Admission, Error> {
    check_configured_project(opts, target)?;
    let instances = collect_instances(facts, &opts.project.project_name, &target.service)?;
    // 0, 5, 6: the observed facts, checked before anything is executed.
    let observed = check_instances(&instances)?;
    check_binding(binding, &observed)?;
    // 1: the CLI and the credential the pull will need.
    let plugin = require_cli(cx, opts, binding).await?;
    // 2, 3, 6a: the project's own files: shape, readability, and whether they mean the same file
    // to the daemon.
    let findings = check_project_files(cx, opts, target).await?;
    // 6 (membership) and 7: what the project says about this service right now.
    let config_hash = check_declaration(cx, opts, &plugin, target, &observed).await?;
    // 8: every declared project resource already exists, with proven Compose identity.
    let declared = check_declared(cx, opts, &plugin, target, facts, &findings).await?;
    Ok(Admission {
        scale: observed.ids.len(),
        container_ids: observed.ids,
        config_hash,
        image_ref: observed.image_ref,
        declared_networks: declared.networks,
        declared_volumes: declared.volumes,
        resources: declared.snapshot,
        plugin,
    })
}

/// Re-runs check 8 on its own, for the moment immediately before `up`
/// (`CheckDeclaredResources`).
///
/// It is the check whose subject can change without anything about the project or its
/// containers changing: an operator or a prune removing a project network between admission and
/// execution is exactly how a digest refresh becomes a resource-creating operation. The project's
/// files are read again, since which resources are external is a property of the file.
///
/// # Errors
///
/// As [`preflight`]. On success, the identity snapshot taken at that instant.
pub async fn check_declared_resources(
    cx: &CallContext,
    opts: &Options,
    target: &Target,
    facts: &Facts,
) -> Result<ResourceSnapshot, Error> {
    check_configured_project(opts, target)?;
    let plugin = probe::require_plugin(&opts.plugin_path).map_err(|_| {
        refuse(
            Reason::CliUnavailable,
            "the pinned Compose plugin is not usable",
        )
    })?;
    let findings = scan_project(cx, opts).await?;
    let declared = check_declared(cx, opts, &plugin, target, facts, &findings).await?;
    Ok(declared.snapshot)
}

/// The gate every other check stands behind (`checkConfiguredProject`): an explicit operator
/// configuration entry, matching the project the operation names.
///
/// Labels corroborate identity later; they never establish it. A container can carry any project
/// label anything cared to set.
fn check_configured_project(opts: &Options, target: &Target) -> Result<(), Refusal> {
    if opts.project.project_name.is_empty() || opts.project.project_name != target.project {
        return Err(refuse(
            Reason::ProjectNotConfigured,
            format!(
                "no configured Compose project named {} on this node",
                super::refusal::quoted(&target.project)
            ),
        ));
    }
    if target.service.is_empty() {
        return Err(refuse(
            Reason::NoTargetService,
            "the operation names no Compose service",
        ));
    }
    Ok(())
}

/// A label's value, empty when the object has none, as Go reads a missing map key.
pub(super) fn label<'labels>(
    labels: Option<&'labels BTreeMap<String, String>>,
    key: &str,
) -> &'labels str {
    labels
        .and_then(|labels| labels.get(key))
        .map_or("", String::as_str)
}

/// Go's `%q` of a value printed as it is.
pub(super) fn quote_raw(value: &str) -> String {
    quote(value)
}
