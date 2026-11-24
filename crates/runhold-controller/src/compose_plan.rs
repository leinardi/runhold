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
 */

//! The controller's side of a Compose refresh (`internal/composeplan` and `internal/composecap`):
//! what an agent's capability report allows, and the plan of a refresh.
//!
//! M4 ported [`cap`], which the agent hub needs to store a report. M5 phase 4 ports the reads the
//! workloads projection makes of a plan (the registry facts, the command and the stored reports),
//! and M5 phase 10 the dispatch half ([`instances`], [`binding`], [`is_instance`]).
//! `IsBacking` and `IsOneOff` live with the image check's targets, their first caller.

pub mod cap;

use std::collections::HashMap;

use runhold_protocol::compose_argv;
use runhold_protocol::image;
use runhold_protocol::registry::hostnorm;
use runhold_protocol::wire::ComposeRefreshBinding;

use self::cap::{Capability, Invocation};
use crate::db::repo::agents::Agent;
use crate::db::repo::containers::Container;
use crate::db::repo::image_checks::ImageCheck;
use crate::image::check::is_backing;

/// The only state an instance may be in (`statusRunning`): a stopped one is what `up` would
/// start, a deployment rather than a refresh, and counting it would pin `--scale` to a number
/// that is not what is deployed.
const STATUS_RUNNING: &str = "running";

/// The containers backing one Compose service on one agent, right now (`Instances`): scoped to
/// the agent, since two nodes each running a project called "media" run two projects; one-offs and
/// Swarm task containers excluded, as the workload projection excludes them.
#[must_use]
pub fn instances<'rows>(
    containers: &'rows [Container],
    agent_id: &str,
    project: &str,
    service: &str,
) -> Vec<&'rows Container> {
    containers
        .iter()
        .filter(|container| {
            container.agent_id.as_deref() == Some(agent_id)
                && container.compose_project.as_deref().unwrap_or_default() == project
                && container.compose_service.as_deref().unwrap_or_default() == service
                && is_instance(container)
        })
        .collect()
}

/// Whether a container is one of a Compose service's running instances (`IsInstance`).
#[must_use]
pub fn is_instance(container: &Container) -> bool {
    container.status == STATUS_RUNNING && is_backing(container)
}

/// The facts the agent re-verifies before it runs anything (`Binding`), from one instance: the
/// instances were already shown to agree, a group that did not is reported mixed and never gets
/// here.
#[must_use]
pub fn binding(instance: &Container, facts: &Facts) -> ComposeRefreshBinding {
    ComposeRefreshBinding {
        image_ref: instance.image_ref.clone(),
        platform_os: instance.platform_os.clone().unwrap_or_default(),
        platform_arch: instance.platform_arch.clone().unwrap_or_default(),
        registry_host: facts.registry_host.clone(),
        anonymously_resolved: facts.anonymously_resolved,
    }
}

/// The registry facts a refresh is authorized against (`composeplan.Facts`).
#[derive(Debug, Clone, Default, PartialEq, Eq)]
pub struct Facts {
    /// The normalized registry the pull will contact, which decides the credential it needs.
    pub registry_host: String,
    /// The check that last resolved this image matched no credential: evidence, since nothing
    /// about a running container reveals it.
    pub anonymously_resolved: bool,
}

/// Which registry a workload pulls from, and whether the check that last resolved its image
/// needed a credential (`RegistryFacts`); `None` when the running reference names no usable
/// registry.
///
/// The host comes from the running reference, not the checked one: a declared-image override can
/// point the check elsewhere, but `up --pull always` contacts the registry the container's own
/// image names. The anonymity fact comes from `checks` (the resolved reference's), narrowed to
/// `platform` and to a check that succeeded.
#[must_use]
pub fn registry_facts(checks: &[ImageCheck], running_ref: &str, platform: &str) -> Option<Facts> {
    let reference = image::parse(running_ref).ok()?;
    let registry_host = hostnorm::normalize(&reference.registry).ok()?;
    let mut facts = Facts {
        registry_host,
        anonymously_resolved: false,
    };
    if platform.is_empty() {
        return Some(facts);
    }
    if let Some(check) = checks
        .iter()
        .find(|check| check.platform == platform && check.last_success_at.is_some())
    {
        facts.anonymously_resolved = check.anonymous != 0;
    }
    Some(facts)
}

/// The exact command a refresh would run on the node (`Command`), `None` when the node has not
/// said what it would run or nothing runs: rendered from the invocation it reported through the
/// argv builder the child is started with.
#[must_use]
pub fn command(
    invocation: Option<&Invocation>,
    project: &str,
    service: &str,
    scale: usize,
) -> Option<Vec<String>> {
    let invocation = invocation.filter(|_| scale >= 1)?;
    let rest = compose_argv::refresh_args(
        &compose_argv::Project {
            project_name: project,
            working_dir: &invocation.working_dir,
            config_files: &invocation.config_files,
            env_files: &invocation.env_files,
            profiles: &invocation.profiles,
        },
        service,
        scale,
    )
    .ok()?;
    let mut argv = Vec::with_capacity(rest.len() + 1);
    argv.push(invocation.plugin.clone());
    argv.extend(rest);
    Some(argv)
}

/// The reported invocation for one project on one agent (`ProjectInvocation`), `None` when the
/// node has not said what it would run.
#[must_use]
pub fn project_invocation<'capability>(
    capability: Option<&'capability Capability>,
    project: &str,
) -> Option<&'capability Invocation> {
    capability?
        .projects
        .iter()
        .find(|entry| entry.project_name == project)?
        .invocation
        .as_ref()
}

/// Each agent's stored capability report (`Capabilities`). A row with no report is absent rather
/// than refused: "not told yet" and "says no" are different answers. A report that does not read
/// back is a bug, logged and treated as not reported.
#[must_use]
pub fn capabilities(agents: &[Agent]) -> HashMap<String, Capability> {
    let mut reports = HashMap::with_capacity(agents.len());
    for agent in agents {
        let Some(stored) = agent
            .compose_capability
            .as_deref()
            .filter(|text| !text.is_empty())
        else {
            continue;
        };
        // The hub stores Go's `json.Marshal` of a sanitized report, whose keys serde reads as
        // written; a stored `null` is Go's zero report.
        if let Ok(report) = serde_json::from_str::<Option<Capability>>(stored) {
            reports.insert(agent.agent_id.clone(), report.unwrap_or_default());
        } else {
            tracing::warn!(agent_id = %agent.agent_id, "decode stored compose capability");
        }
    }
    reports
}
