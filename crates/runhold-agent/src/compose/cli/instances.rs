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

//! Checks 0, 5 and 6 (Go's `checks.go`, its first half): which containers back the service, that
//! they are settled, distinguishable and in agreement, and that they run what the controller
//! decided against.

use std::collections::HashSet;

use runhold_docker::ContainerInfo;
use runhold_protocol::image;
use runhold_protocol::labels::compose;
use runhold_protocol::registry::hostnorm;

use super::preflight::{Binding, Facts, label, quote_raw};
use super::refusal::{Reason, Refusal, quoted, refuse, short};

/// The only container state a refresh target may be in (`statusRunning`). Every other state is
/// transitional or not a running instance, and `up` would start the merely stopped ones, turning
/// a digest refresh into a deployment.
pub(super) const STATUS_RUNNING: &str = "running";

/// What the instances backing one service agree on (`observed`). Every field is a single value
/// because a group that disagreed about one was refused.
#[derive(Debug, Default)]
pub(super) struct Observed {
    /// The instances' IDs, sorted.
    pub(super) ids: Vec<String>,
    pub(super) image_ref: String,
    pub(super) platform_os: String,
    pub(super) platform_arch: String,
    pub(super) config_hash: String,
}

/// One fact every instance must report, and report the same (`consensus`).
#[derive(Debug, Default)]
struct Consensus(Option<String>);

/// What a [`Consensus`] is about, and how it refuses.
struct Fact {
    what: &'static str,
    missing: Reason,
    mismatch: Reason,
}

impl Consensus {
    /// Records one instance's answer (`fold`).
    ///
    /// An empty value is a refusal, never "not seen yet": tracking presence with the value itself
    /// would let one instance's silence be filled in by the next one's answer, and the verdict
    /// would depend on which container the daemon listed first.
    fn fold(&mut self, value: &str, fact: &Fact, container_id: &str) -> Result<(), Refusal> {
        if value.is_empty() {
            return Err(refuse(
                fact.missing,
                format!("container {} reports no {}", short(container_id), fact.what),
            ));
        }
        match &self.0 {
            None => {
                self.0 = Some(value.to_owned());
                Ok(())
            }
            Some(agreed) if agreed == value => Ok(()),
            Some(_) => Err(refuse(
                fact.mismatch,
                format!("the instances do not agree on a {}", fact.what),
            )),
        }
    }

    fn into_value(self) -> String {
        self.0.unwrap_or_default()
    }
}

/// Finds the containers backing one Compose service on this node (`collectInstances`).
///
/// Membership is by both labels: the project label alone can be set by anything. Swarm task
/// containers are excluded outright; they belong to a service Docker reconciles.
pub(super) fn collect_instances<'facts>(
    facts: &'facts Facts,
    project: &str,
    service: &str,
) -> Result<Vec<&'facts ContainerInfo>, Refusal> {
    let instances: Vec<&ContainerInfo> = facts
        .containers
        .iter()
        .filter(|cont| cont.swarm_task_id.is_empty() && cont.swarm_service_id.is_empty())
        .filter(|cont| {
            let labels = cont.labels.as_ref();
            label(labels, compose::PROJECT) == project && label(labels, compose::SERVICE) == service
        })
        .collect();
    if instances.is_empty() {
        return Err(refuse(
            Reason::NoInstances,
            format!(
                "no container on this node carries the Compose labels for {}/{}",
                quoted(project),
                quoted(service)
            ),
        ));
    }
    Ok(instances)
}

/// Checks 5 and 6 (`checkInstances`): the instances are real service instances, all running and
/// settled, distinguishable, and agreeing about what they run.
pub(super) fn check_instances(instances: &[&ContainerInfo]) -> Result<Observed, Refusal> {
    let mut ids = Vec::with_capacity(instances.len());
    let mut numbers = HashSet::with_capacity(instances.len());
    let (mut image_ref, mut config_hash) = (Consensus::default(), Consensus::default());
    let (mut platform_os, mut platform_arch) = (Consensus::default(), Consensus::default());
    for cont in instances {
        check_instance(cont, &mut numbers)?;
        // The across-instances half: every instance must report each fact, and the same one.
        let id = cont.container_id.as_str();
        let labels = cont.labels.as_ref();
        image_ref.fold(&cont.image_ref, &IMAGE_REF, id)?;
        config_hash.fold(label(labels, compose::CONFIG_HASH), &CONFIG_HASH, id)?;
        platform_os.fold(&cont.platform_os, &PLATFORM_OS, id)?;
        platform_arch.fold(&cont.platform_arch, &PLATFORM_ARCH, id)?;
        ids.push(cont.container_id.clone());
    }
    ids.sort_unstable();
    Ok(Observed {
        ids,
        image_ref: image_ref.into_value(),
        platform_os: platform_os.into_value(),
        platform_arch: platform_arch.into_value(),
        config_hash: config_hash.into_value(),
    })
}

const IMAGE_REF: Fact = Fact {
    what: "image reference",
    missing: Reason::ImageMismatch,
    mismatch: Reason::MixedImages,
};
const CONFIG_HASH: Fact = Fact {
    what: "Compose config hash",
    missing: Reason::ConfigHashDrift,
    mismatch: Reason::ConfigHashDrift,
};
const PLATFORM_OS: Fact = Fact {
    what: "OS",
    missing: Reason::BindingMismatch,
    mismatch: Reason::BindingMismatch,
};
const PLATFORM_ARCH: Fact = Fact {
    what: "architecture",
    missing: Reason::BindingMismatch,
    mismatch: Reason::BindingMismatch,
};

/// The per-instance half (`checkInstance`): what disqualifies one container on its own.
fn check_instance(cont: &ContainerInfo, numbers: &mut HashSet<i64>) -> Result<(), Refusal> {
    let labels = cont.labels.as_ref();
    if label(labels, compose::ONE_OFF).eq_ignore_ascii_case("true") {
        return Err(refuse(
            Reason::OneOff,
            format!(
                "container {} is a one-off `compose run` invocation, not a service instance",
                short(&cont.container_id)
            ),
        ));
    }
    if cont.status != STATUS_RUNNING {
        return Err(refuse(
            Reason::NotAllRunning,
            format!(
                "container {} is {}; every instance must be running, and `up` would start a \
                 stopped one rather than refresh it",
                short(&cont.container_id),
                quote_raw(&cont.status)
            ),
        ));
    }
    // Docker's health is deliberately not consulted: the list response carries none, so a check
    // on it would be a guarantee this cannot keep. "Running" already excludes every transitional
    // state Docker names. The container number is what tells two instances apart, and `up
    // --scale` reasons in terms of it.
    let number = container_number(label(labels, compose::CONTAINER_NUMBER));
    let Some(number) = number.filter(|number| *number > 0) else {
        return Err(refuse(
            Reason::AmbiguousInstances,
            format!(
                "container {} carries no usable Compose container number",
                short(&cont.container_id)
            ),
        ));
    };
    if !numbers.insert(number) {
        return Err(refuse(
            Reason::AmbiguousInstances,
            format!("two instances share Compose container number {number}"),
        ));
    }
    Ok(())
}

/// Go's `strconv.Atoi(strings.TrimSpace(raw))`: a signed decimal, `None` when it is not one.
pub(super) fn container_number(raw: &str) -> Option<i64> {
    raw.trim().parse().ok()
}

/// Check 0 (`checkBinding`): the facts the controller decided against are the facts here now.
///
/// Comparison is by parsed reference rather than by string: `nginx:1` and
/// `docker.io/library/nginx:1` are the same image, and refusing on the spelling would refuse a
/// correct operation.
pub(super) fn check_binding(binding: &Binding, observed: &Observed) -> Result<(), Refusal> {
    if binding.image_ref.is_empty() {
        return Err(refuse(
            Reason::BindingMismatch,
            "the dispatch binding names no image",
        ));
    }
    let Ok(bound) = image::parse(&binding.image_ref) else {
        return Err(refuse(
            Reason::BindingMismatch,
            "the dispatch binding's image reference is unparseable",
        ));
    };
    // Docker reports an image ID here when a container was created from one, and there is then
    // no repository or tag for a refresh to re-resolve.
    let Ok(running) = image::parse(&observed.image_ref) else {
        return Err(refuse(
            Reason::ImageMismatch,
            "the running instances name no parseable image reference",
        ));
    };
    // Check 5: the same repository and tag. A digest difference is the whole point of the
    // operation, so it is deliberately not compared.
    if bound.registry != running.registry
        || bound.repository != running.repository
        || bound.tag != running.tag
    {
        return Err(refuse(
            Reason::ImageMismatch,
            format!(
                "the instances run {}, not the {} Runhold checked",
                image::base_ref(&running),
                image::base_ref(&bound)
            ),
        ));
    }
    check_bound_platform(binding, observed)?;
    check_bound_registry(binding, &running)
}

/// Compares the platform the controller checked with the containers' own
/// (`checkBoundPlatform`). An instance whose platform Docker did not report was refused when the
/// instances were folded, so "the daemon did not tell us" never stands in for "it matches".
fn check_bound_platform(binding: &Binding, observed: &Observed) -> Result<(), Refusal> {
    if binding.platform_os.is_empty() || binding.platform_arch.is_empty() {
        return Err(refuse(
            Reason::BindingMismatch,
            "the dispatch binding names no platform",
        ));
    }
    if binding.platform_os != observed.platform_os
        || binding.platform_arch != observed.platform_arch
    {
        return Err(refuse(
            Reason::BindingMismatch,
            format!(
                "the instances run {}/{}, not the {}/{} Runhold checked",
                observed.platform_os,
                observed.platform_arch,
                binding.platform_os,
                binding.platform_arch
            ),
        ));
    }
    Ok(())
}

/// Compares the registry the credential decision was made against with the one the running
/// reference names, both canonical (`checkBoundRegistry`).
fn check_bound_registry(binding: &Binding, running: &image::Ref) -> Result<(), Refusal> {
    let Ok(bound) = hostnorm::normalize(&binding.registry_host) else {
        return Err(refuse(
            Reason::BindingMismatch,
            "the dispatch binding names no usable registry host",
        ));
    };
    let Ok(observed) = hostnorm::normalize(&running.registry) else {
        return Err(refuse(
            Reason::BindingMismatch,
            "the running image reference names no usable registry host",
        ));
    };
    if bound != observed {
        return Err(refuse(
            Reason::BindingMismatch,
            format!(
                "the instances pull from {observed}, not the {bound} the credential decision was \
                 made against"
            ),
        ));
    }
    Ok(())
}
