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

//! The contract between an agent's Compose capability report and the controller's decision about
//! whether to offer a refresh (`internal/composecap`).
//!
//! Two states are kept apart here. An agent that predates capability reporting never sends one,
//! and the answer is to upgrade it; an agent that supports it but has not reported yet resolves
//! within a heartbeat. Both look alike when only the report's presence is checked, which is why
//! the agent's advertised protocol version tells them apart, and why neither reads as eligible
//! meanwhile.

use std::collections::HashSet;
use std::fmt;

use runhold_protocol::registry::hostnorm;
use runhold_protocol::wire::{
    COMPOSE_CAPABILITY_VERSION, ComposeCapability, ComposeProjectInvocation,
    PROTOCOL_VERSION_COMPOSE_CAPABILITY,
};
use serde::{Deserialize, Serialize};

#[cfg(test)]
mod tests;

/// The number of Compose projects one agent may report on (`MaxProjects`).
pub const MAX_PROJECTS: usize = 64;
/// The number of registry hosts one agent may report credentials for (`MaxCredentialHosts`).
pub const MAX_CREDENTIAL_HOSTS: usize = 64;
/// The longest human-readable reason, in bytes (`MaxReasonBytes`): reasons quote paths and CLI
/// output, both operator-controlled.
pub const MAX_REASON_BYTES: usize = 512;
/// The longest project name, in bytes (`MaxProjectNameBytes`).
pub const MAX_PROJECT_NAME_BYTES: usize = 255;
/// The most elements of one reported command list (`MaxCommandArgs`); a command past it is
/// dropped, never truncated.
pub const MAX_COMMAND_ARGS: usize = 64;
/// The longest element of a reported command, in characters (`MaxCommandArgBytes`, which Go
/// counts in runes).
pub const MAX_COMMAND_ARG_CHARS: usize = 512;
/// The largest whole invocation of one project, in bytes (`MaxInvocationBytes`).
pub const MAX_INVOCATION_BYTES: usize = 8 * 1024;

/// What [`incomplete_reason`] appends once a second problem follows the first.
const AND_MORE: &str = " (and more)";

/// The controller's answer about whether Compose refresh can be offered (`Availability`).
#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash)]
pub enum Availability {
    /// This agent reported, this session, that it can refresh the project.
    Eligible,
    /// The agent reported and said no, with a reason.
    Ineligible,
    /// A supporting agent has not sent its report yet; transient, never something to fix.
    NotReported,
    /// The agent's advertised protocol predates capability reporting; upgrade the agent.
    Unsupported,
}

impl Availability {
    /// Go's constant, as the API writes it.
    #[must_use]
    pub const fn as_str(self) -> &'static str {
        match self {
            Self::Eligible => "eligible",
            Self::Ineligible => "ineligible",
            Self::NotReported => "capability-not-yet-reported",
            Self::Unsupported => "agent-version-unsupported",
        }
    }
}

impl fmt::Display for Availability {
    fn fmt(&self, formatter: &mut fmt::Formatter<'_>) -> fmt::Result {
        formatter.write_str(self.as_str())
    }
}

/// A sanitized capability report, as stored and as read back (`composecap.Capability`). Its JSON
/// is Go's `json.Marshal` of the same struct.
#[derive(Debug, Clone, Default, PartialEq, Eq, Serialize, Deserialize)]
#[serde(default, rename_all = "camelCase")]
pub struct Capability {
    /// The Compose plugin version the agent can invoke.
    #[serde(skip_serializing_if = "String::is_empty")]
    pub cli_version: String,
    /// Why no version could be read.
    #[serde(skip_serializing_if = "String::is_empty")]
    pub cli_reason: String,
    /// One entry per project, unique by name.
    #[serde(skip_serializing_if = "Vec::is_empty")]
    pub projects: Vec<Project>,
    /// Whether `projects` is the whole set.
    pub capability_complete: bool,
    /// Why it is not.
    #[serde(skip_serializing_if = "String::is_empty")]
    pub capability_incomplete_reason: String,
    /// The normalized registry hosts the agent holds credentials for, sorted and unique.
    #[serde(skip_serializing_if = "Vec::is_empty")]
    pub credential_hosts: Vec<String>,
    /// Whether `credential_hosts` is the whole set.
    pub credentials_complete: bool,
    /// Why it is not.
    #[serde(skip_serializing_if = "String::is_empty")]
    pub credentials_incomplete_reason: String,
}

/// One project's sanitized capability (`composecap.Project`).
#[derive(Debug, Clone, Default, PartialEq, Eq, Serialize, Deserialize)]
#[serde(default, rename_all = "camelCase")]
pub struct Project {
    /// The project name.
    pub project_name: String,
    /// Whether the agent can refresh it.
    pub refresh_eligible: bool,
    /// Why not.
    #[serde(skip_serializing_if = "String::is_empty")]
    pub reason: String,
    /// What the agent would run it with, which a confirmation dialog renders.
    #[serde(skip_serializing_if = "Option::is_none")]
    pub invocation: Option<Invocation>,
}

/// The project half of a refresh command, as the agent reported it (`composecap.Invocation`).
#[derive(Debug, Clone, Default, PartialEq, Eq, Serialize, Deserialize)]
#[serde(default, rename_all = "camelCase")]
pub struct Invocation {
    /// The pinned Compose plugin's absolute path.
    pub plugin: String,
    /// The project directory.
    pub working_dir: String,
    /// The config files.
    #[serde(skip_serializing_if = "Vec::is_empty")]
    pub config_files: Vec<String>,
    /// The env files.
    #[serde(skip_serializing_if = "Vec::is_empty")]
    pub env_files: Vec<String>,
    /// The profiles.
    #[serde(skip_serializing_if = "Vec::is_empty")]
    pub profiles: Vec<String>,
}

/// Turns what an agent sent into what the controller is willing to store (`composecap.Sanitize`);
/// `None` for no report or a schema version this build does not read.
///
/// Over-long lists are truncated and the report marked incomplete rather than dropped, since what
/// did arrive is still true; over-long strings are trimmed; an unknown schema is refused whole,
/// because guessing at a newer shape is how its meaning gets silently reinterpreted.
#[must_use]
pub fn sanitize(report: Option<&ComposeCapability>) -> Option<Capability> {
    let report = report?;
    if report.version <= 0 || report.version > COMPOSE_CAPABILITY_VERSION {
        return None;
    }
    let mut capability = Capability {
        cli_version: truncate(&report.cli_version, MAX_REASON_BYTES).to_owned(),
        cli_reason: truncate(&report.cli_reason, MAX_REASON_BYTES).to_owned(),
        projects: Vec::new(),
        capability_complete: report.capability_complete,
        capability_incomplete_reason: truncate(
            &report.capability_incomplete_reason,
            MAX_REASON_BYTES,
        )
        .to_owned(),
        credential_hosts: Vec::new(),
        credentials_complete: report.credentials_complete,
        credentials_incomplete_reason: truncate(
            &report.credentials_incomplete_reason,
            MAX_REASON_BYTES,
        )
        .to_owned(),
    };

    let mut projects = report.projects.as_slice();
    if projects.len() > MAX_PROJECTS {
        projects = projects.get(..MAX_PROJECTS).unwrap_or(projects);
        capability.capability_complete = false;
        capability.capability_incomplete_reason = incomplete_reason(
            &capability.capability_incomplete_reason,
            "the agent reported more than the maximum number of projects",
        );
    }
    let mut seen = HashSet::with_capacity(projects.len());
    for project in projects {
        let name = truncate(project.project_name.trim(), MAX_PROJECT_NAME_BYTES);
        // A nameless project matches no workload, and a repeated one leaves two answers to one
        // question.
        if name.is_empty() || !seen.insert(name) {
            capability.capability_complete = false;
            capability.capability_incomplete_reason = incomplete_reason(
                &capability.capability_incomplete_reason,
                "the agent reported a project with no name, or the same project twice",
            );
            continue;
        }
        capability.projects.push(Project {
            project_name: name.to_owned(),
            refresh_eligible: project.refresh_eligible,
            reason: truncate(&project.reason, MAX_REASON_BYTES).to_owned(),
            invocation: project.invocation.as_ref().and_then(sanitize_invocation),
        });
    }

    sanitize_credentials(&mut capability, &report.credential_hosts);
    Some(capability)
}

/// The reported invocation within its bounds, or none at all: an invocation missing one of its
/// files would show an operator a different command than the one being authorized.
fn sanitize_invocation(reported: &ComposeProjectInvocation) -> Option<Invocation> {
    let head = [reported.plugin.clone(), reported.working_dir.clone()];
    let lists: [&[String]; 4] = [
        &head,
        &reported.config_files,
        &reported.env_files,
        &reported.profiles,
    ];
    let mut total = 0;
    for list in lists {
        if list.len() > MAX_COMMAND_ARGS {
            return None;
        }
        for value in list {
            if value.is_empty() || value.chars().count() > MAX_COMMAND_ARG_CHARS {
                return None;
            }
            total += value.len();
        }
    }
    // Sixty-four projects at the element limits would be a report past what one message carries,
    // and such a report drops the connection rather than being refused.
    if total > MAX_INVOCATION_BYTES {
        return None;
    }
    Some(Invocation {
        plugin: reported.plugin.clone(),
        working_dir: reported.working_dir.clone(),
        config_files: reported.config_files.clone(),
        env_files: reported.env_files.clone(),
        profiles: reported.profiles.clone(),
    })
}

/// Normalizes the advertised registry hosts and drops what cannot be one, so the set compares with
/// a workload's own registry host.
fn sanitize_credentials(capability: &mut Capability, hosts: &[String]) {
    let mut hosts = hosts;
    if hosts.len() > MAX_CREDENTIAL_HOSTS {
        hosts = hosts.get(..MAX_CREDENTIAL_HOSTS).unwrap_or(hosts);
        capability.credentials_complete = false;
        capability.credentials_incomplete_reason = incomplete_reason(
            &capability.credentials_incomplete_reason,
            "the agent reported more than the maximum number of registry hosts",
        );
    }
    let mut seen = HashSet::with_capacity(hosts.len());
    for host in hosts {
        // A blank host normalizes to Docker Hub, which would claim a Hub credential nobody
        // configured.
        let normalized = hostnorm::normalize(host)
            .ok()
            .filter(|_| !host.trim().is_empty());
        let Some(normalized) = normalized else {
            // Dropped silently, it would understate what the agent has: the set stops being
            // authoritative instead.
            capability.credentials_complete = false;
            capability.credentials_incomplete_reason = incomplete_reason(
                &capability.credentials_incomplete_reason,
                "the agent reported a registry host that could not be normalized",
            );
            continue;
        };
        if seen.insert(normalized.clone()) {
            capability.credential_hosts.push(normalized);
        }
    }
    capability.credential_hosts.sort();
}

/// Everything the controller knows when it asks whether refresh may be offered (`Query`). Both
/// session fields are required: a report is a fact about one connection.
#[derive(Debug, Clone, Copy)]
pub struct Query<'query> {
    /// What the agent advertised about itself in its hello.
    pub protocol_version: i64,
    /// The stored report, if any.
    pub capability: Option<&'query Capability>,
    /// The hub session that reported it.
    pub report_session: &'query str,
    /// The agent's live session, empty when it is not connected.
    pub current_session: &'query str,
    /// The Compose project asked about.
    pub project_name: &'query str,
}

/// Whether refresh may be offered for one project on one agent (`ProjectAvailability`), with the
/// agent's reason when it said no.
#[must_use]
pub fn project_availability(query: &Query<'_>) -> (Availability, String) {
    // Liveness first: the stored protocol version is a claim only once the agent has connected.
    if query.current_session.is_empty() {
        return (Availability::NotReported, String::new());
    }
    if query.protocol_version < PROTOCOL_VERSION_COMPOSE_CAPABILITY {
        return (Availability::Unsupported, String::new());
    }
    let Some(capability) = query.capability else {
        return (Availability::NotReported, String::new());
    };
    // A report from a replaced session describes a connection that no longer exists.
    if query.report_session != query.current_session {
        return (Availability::NotReported, String::new());
    }
    if let Some(project) = capability
        .projects
        .iter()
        .find(|project| project.project_name == query.project_name)
    {
        return if project.refresh_eligible {
            (Availability::Eligible, String::new())
        } else {
            (Availability::Ineligible, project.reason.clone())
        };
    }
    // Absent from an incomplete report means nothing; absent from a complete one is an answer.
    if !capability.capability_complete {
        return (Availability::NotReported, String::new());
    }
    (
        Availability::Ineligible,
        "the agent has no Compose configuration for this project".to_owned(),
    )
}

/// One workload's registry facts, as the controller decided them (`composecap.Target`).
#[derive(Debug, Clone, Default, PartialEq, Eq)]
pub struct Target {
    /// The image's registry host.
    pub registry_host: String,
    /// Whether a past controller-side check resolved the image without credentials.
    pub anonymously_resolved: bool,
}

/// Whether refresh may be offered for one workload on one agent (`TargetAvailability`): the
/// project's answer first and alone, then the workload's own registry.
#[must_use]
pub fn target_availability(query: &Query<'_>, target: &Target) -> (Availability, String) {
    let (availability, reason) = project_availability(query);
    if availability != Availability::Eligible {
        return (availability, reason);
    }
    // A public image needs no credential on the agent.
    if target.anonymously_resolved {
        return (Availability::Eligible, String::new());
    }
    let Some(normalized) = normalize_host(&target.registry_host) else {
        return (Availability::NotReported, String::new());
    };
    let (held, authoritative) = holds_credential_for(query.capability, &normalized);
    if held {
        return (Availability::Eligible, String::new());
    }
    // Not known to hold one is not known not to.
    if !authoritative {
        return (Availability::NotReported, String::new());
    }
    (
        Availability::Ineligible,
        format!("the agent holds no registry credential for {normalized}"),
    )
}

/// Whether the agent advertised a credential for a registry, and whether that answer is
/// authoritative (`HoldsCredentialFor`): a miss in an incomplete set means "not known to have
/// one", never "known not to".
#[must_use]
pub fn holds_credential_for(capability: Option<&Capability>, registry_host: &str) -> (bool, bool) {
    let Some(capability) = capability else {
        return (false, false);
    };
    let Some(normalized) = normalize_host(registry_host) else {
        return (false, false);
    };
    if capability.credential_hosts.contains(&normalized) {
        // Truncation can omit hosts, never invent one.
        return (true, true);
    }
    (false, capability.credentials_complete)
}

/// A registry host's canonical spelling, refusing a blank one rather than folding it into Docker
/// Hub (`normalizeHost`).
fn normalize_host(registry_host: &str) -> Option<String> {
    if registry_host.trim().is_empty() {
        return None;
    }
    hostnorm::normalize(registry_host).ok()
}

/// The first reason, noting that others followed (`incompleteReason`).
fn incomplete_reason(existing: &str, reason: &str) -> String {
    if existing.is_empty() {
        reason.to_owned()
    } else if existing.ends_with(AND_MORE) {
        existing.to_owned()
    } else {
        format!("{existing}{AND_MORE}")
    }
}

/// `value` cut to `limit` bytes without splitting a character (`truncate`).
fn truncate(value: &str, limit: usize) -> &str {
    if value.len() <= limit {
        return value;
    }
    let mut cut = limit;
    while !value.is_char_boundary(cut) {
        cut -= 1;
    }
    value.get(..cut).unwrap_or_default()
}
