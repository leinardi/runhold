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

//! The runtime mutations (`internal/dockerclient/actions.go` and `removals.go`), each reviewed
//! against the IaC-safety invariant: Runhold may change runtime state, never declared intent.
//!
//! - A container is restarted, stopped or removed (forced, its volumes kept).
//! - A service is restarted (`ForceUpdate + 1`) or its image re-pinned to a new digest of the same
//!   reference, both by sending back the spec the engine just returned, kept as raw JSON so no
//!   field a model does not know is lost (finding 26), with only that one value changed.
//! - A service, network, volume, config or secret is removed, the network and the volume after a
//!   re-check of [`removal`](crate::removal) against the live object: the controller's row that
//!   authorised the request may be minutes old.
//!
//! Every request is the one moby's Go client sends ([`Client::post`], [`Client::delete`]).

use runhold_protocol::go_text::quote;
use runhold_protocol::image::{self, reference::Reference};
use serde::Deserialize;
use serde_json::{Map, Value};

use crate::client::{Client, drop_null_members, path_id};
use crate::context::CallContext;
use crate::error::{Error, ErrorKind};
use crate::removal;

/// The refusal of a service whose spec still attaches networks at its top level.
const LEGACY_NETWORKS: &str = "its spec attaches networks through the deprecated top-level \
                               Networks field, which an update would drop; redeploy the service \
                               from its definition so the networks are recorded under the task \
                               template, then retry";

/// The runtime `swarm.RuntimePlugin` names.
const RUNTIME_PLUGIN: &str = "plugin";
/// The runtime `swarm.RuntimeContainer` names.
const RUNTIME_CONTAINER: &str = "container";

#[derive(Debug, Default, Deserialize)]
#[serde(default, rename_all = "PascalCase")]
struct NetworkFacts {
    name: String,
    driver: String,
    scope: String,
    ingress: bool,
}

/// Go's `legacyNetworkShim`: the deprecated top-level networks of a service and of its previous
/// spec, decoded as Go decodes them, so a shape Go refuses is refused here too.
#[derive(Debug, Default, Deserialize)]
#[serde(default, rename_all = "PascalCase")]
struct LegacyNetworkShim {
    spec: LegacyNetworkSpec,
    #[serde(rename = "PreviousSpec")]
    _previous_spec: Option<LegacyNetworkSpec>,
}

#[derive(Debug, Default, Deserialize)]
#[serde(default, rename_all = "PascalCase")]
struct LegacyNetworkSpec {
    /// A `null` entry counts, as Go's zero-valued element does.
    networks: Option<Vec<Option<LegacyNetworkTarget>>>,
}

#[derive(Debug, Default, Deserialize)]
#[serde(default, rename_all = "PascalCase")]
struct LegacyNetworkTarget {
    #[serde(rename = "Target")]
    _target: String,
}

/// What a pinned digest refresh expects the service to declare: the reference and the digest its
/// caller checked, so a spec redeployed since then is refused rather than re-pinned.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub struct ExpectedImage<'expected> {
    /// The spec's reference without its digest ([`image::base_ref`]).
    pub reference: &'expected str,
    /// The digest the spec pinned; empty when it pinned none.
    pub digest: &'expected str,
}

/// Whether Swarm rolls the written spec out as replacement tasks someone could wait on.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum RolloutKind {
    /// A replicated service with replicas, or a global one: the update replaces running tasks.
    Rolling,
    /// A replicated service scaled to zero, or a job: there is no rolling update to wait for.
    None,
}

/// What a digest refresh wrote, all read from the inspected spec its versioned update replaced.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Written {
    /// The service version the update was sent at; the engine's next version is the written spec.
    pub at_version: u64,
    /// The image the spec declared before the update, as the engine returned it.
    pub old_image: String,
    /// The image the update wrote, before the familiar form the request sends it in (an engine
    /// stores either): compare it as a parsed reference, never as text.
    pub new_image: String,
    /// Whether the written spec rolls out.
    pub rollout: RolloutKind,
}

#[derive(Debug, Default, Deserialize)]
#[serde(default, rename_all = "PascalCase")]
struct VolumeFacts {
    driver: String,
    scope: String,
}

impl Client {
    /// Restarts a container (`RestartContainer`): no `t` and no `signal`, so the engine applies
    /// the container's own stop timeout and signal.
    ///
    /// # Errors
    ///
    /// `restart container "<id>": …` when the engine refuses or cannot be reached.
    #[expect(
        clippy::disallowed_methods,
        reason = "IaC-reviewed: a restart changes runtime state only"
    )]
    pub async fn restart_container(&self, cx: &CallContext, id: &str) -> Result<(), Error> {
        let context = format!("restart container {}", quote(id));
        let path = format!(
            "/containers/{}/restart",
            path_id(&context, "container", id)?
        );
        self.post(cx, &context, &path, "").await.map(drop)
    }

    /// Stops a container gracefully (`StopContainer`); one already stopped is not an error.
    ///
    /// # Errors
    ///
    /// `stop container "<id>": …` when the engine refuses or cannot be reached.
    #[expect(
        clippy::disallowed_methods,
        reason = "IaC-reviewed: a stop changes runtime state only"
    )]
    pub async fn stop_container(&self, cx: &CallContext, id: &str) -> Result<(), Error> {
        let context = format!("stop container {}", quote(id));
        let path = format!("/containers/{}/stop", path_id(&context, "container", id)?);
        self.post(cx, &context, &path, "").await.map(drop)
    }

    /// Removes a container, killing it first if it runs (`RemoveContainer`): the protect-label
    /// preflight and the confirmation gate the intent. Its volumes are never removed with it.
    ///
    /// # Errors
    ///
    /// `remove container "<id>": …` when the engine refuses or cannot be reached.
    #[expect(
        clippy::disallowed_methods,
        reason = "IaC-reviewed: removes a container, forced, its volumes kept; declared intent untouched"
    )]
    pub async fn remove_container(&self, cx: &CallContext, id: &str) -> Result<(), Error> {
        let context = format!("remove container {}", quote(id));
        let path = format!("/containers/{}", path_id(&context, "container", id)?);
        self.delete(cx, &context, &path, "force=1").await.map(drop)
    }

    /// Restarts every task of a service by raising its `ForceUpdate` (`RestartService`), the spec
    /// otherwise sent back as the engine returned it.
    ///
    /// # Errors
    ///
    /// [`ErrorKind::ServiceUpdateUnsupported`] for a spec with top-level networks, nothing sent;
    /// `inspect service "<id>": …` and `update service "<id>": …` when the engine refuses.
    pub async fn restart_service(&self, cx: &CallContext, id: &str) -> Result<(), Error> {
        let inspect = format!("inspect service {}", quote(id));
        let service = self.inspect_service_raw(cx, &inspect, id).await?;
        refuse_legacy_networks(&service.value)
            .map_err(|error| error.wrap(&format!("restart service {}", quote(id))))?;
        let mut spec = service.spec().cloned().unwrap_or_else(empty_object);
        let template = object_member(as_object(&mut spec), "TaskTemplate");
        let force_update = template
            .get("ForceUpdate")
            .and_then(Value::as_u64)
            .unwrap_or_default();
        template.insert(
            "ForceUpdate".to_owned(),
            Value::from(force_update.wrapping_add(1)),
        );
        self.update_service(cx, id, service.version, spec).await
    }

    /// Pins a service's image to `new_digest`, keeping its registry, repository and tag
    /// (`RefreshServiceImageDigest`): the one change to a spec's image the invariant allows.
    ///
    /// # Errors
    ///
    /// [`ErrorKind::ServiceUpdateUnsupported`] for a spec with top-level networks; an image that
    /// does not parse (`parse spec image "<image>": …`) or that pins a digest with no tag, which
    /// has no mutable tag to re-resolve; nothing is sent for any of them. `inspect service
    /// "<id>": …` and `update service "<id>": …` when the engine refuses.
    /// [`ErrorKind::SpecChanged`] when `expected` is given and the spec no longer declares it.
    /// Every error's [`Error::landed`] says whether the update may have been applied anyway.
    pub async fn refresh_service_image_digest(
        &self,
        cx: &CallContext,
        id: &str,
        new_digest: &str,
        expected: Option<ExpectedImage<'_>>,
    ) -> Result<Written, Error> {
        let inspect = format!("inspect service {}", quote(id));
        let service = self.inspect_service_raw(cx, &inspect, id).await?;
        refuse_legacy_networks(&service.value)
            .map_err(|error| error.wrap(&format!("refresh service {}", quote(id))))?;
        let mut spec = service.spec().cloned().unwrap_or_else(empty_object);
        let container_spec = object_member(
            object_member(as_object(&mut spec), "TaskTemplate"),
            "ContainerSpec",
        );
        let current = container_spec
            .get("Image")
            .and_then(Value::as_str)
            .unwrap_or_default()
            .to_owned();
        let reference = image::parse(&current).map_err(|error| {
            Error::new(
                ErrorKind::Other,
                format!("parse spec image {}: {error}", quote(&current)),
            )
        })?;
        // First: a spec redeployed since the check is a skip, whatever shape it has now.
        if let Some(expected) = expected {
            refuse_changed_image(&current, &reference, expected)?;
        }
        // A digest with no tag is immutable intent; a tag@digest is the ordinary update case.
        if reference.has_digest && !reference.has_tag {
            return Err(Error::new(
                ErrorKind::Other,
                format!(
                    "spec image is a digest-only pin {}; refusing same-reference digest refresh",
                    quote(&reference.digest)
                ),
            ));
        }
        let new_image = format!("{}@{new_digest}", image::base_ref(&reference));
        container_spec.insert("Image".to_owned(), Value::from(new_image.clone()));
        let rollout = rollout_of(&spec);
        self.update_service(cx, id, service.version, spec).await?;
        Ok(Written {
            at_version: service.version,
            old_image: current,
            new_image,
            rollout,
        })
    }

    /// moby's `ServiceUpdate` on a raw spec: `validateServiceSpec`, the container image or the
    /// plugin remote in its familiar form (finding 35), then the update at `version`.
    #[expect(
        clippy::disallowed_methods,
        reason = "IaC-reviewed: sends back the inspected spec; its callers change only TaskTemplate.ForceUpdate or the image digest of the same reference"
    )]
    async fn update_service(
        &self,
        cx: &CallContext,
        id: &str,
        version: u64,
        mut spec: Value,
    ) -> Result<(), Error> {
        let context = format!("update service {}", quote(id));
        validate_service_spec(&spec)
            .map_err(|message| Error::new(ErrorKind::Other, format!("{context}: {message}")))?;
        normalise_image(&mut spec);
        self.update_service_raw(cx, &context, id, version, &spec)
            .await
            .map(drop)
    }

    /// Removes a Swarm service (`RemoveService`).
    ///
    /// # Errors
    ///
    /// `remove service "<id>": …` when the engine refuses or cannot be reached.
    #[expect(
        clippy::disallowed_methods,
        reason = "IaC-reviewed: removes a service at the operator's request; no definition is written"
    )]
    pub async fn remove_service(&self, cx: &CallContext, id: &str) -> Result<(), Error> {
        let context = format!("remove service {}", quote(id));
        let path = format!("/services/{}", path_id(&context, "service", id)?);
        self.delete(cx, &context, &path, "").await.map(drop)
    }

    /// Removes a network after re-checking, on its live facts, that Runhold supports removing it
    /// (`RemoveNetwork`). A network still in use is the engine's refusal, passed on.
    ///
    /// # Errors
    ///
    /// [`ErrorKind::RemovalUnsupported`] with the verdict's reason, nothing removed; `inspect
    /// network "<id>": …` and `remove network "<id>": …` when the engine refuses.
    #[expect(
        clippy::disallowed_methods,
        reason = "IaC-reviewed: removes a network the removal verdict allows, re-checked on the live object"
    )]
    pub async fn remove_network(&self, cx: &CallContext, id: &str) -> Result<(), Error> {
        let inspect = format!("inspect network {}", quote(id));
        let path = format!("/networks/{}", path_id(&inspect, "network", id)?);
        let facts: NetworkFacts = self.get(cx, &inspect, &path, "").await?;
        let verdict = removal::network(&facts.name, &facts.driver, &facts.scope, facts.ingress);
        refuse_blocked(&verdict)?;
        let context = format!("remove network {}", quote(id));
        self.delete(cx, &context, &path, "").await.map(drop)
    }

    /// Removes a named volume after re-checking that Runhold supports removing it
    /// (`RemoveVolume`). Never forced: force would report success for a volume already gone,
    /// one this call did not remove (edge-cases.md §15.10).
    ///
    /// # Errors
    ///
    /// [`ErrorKind::RemovalUnsupported`] with the verdict's reason, nothing removed; `inspect
    /// volume "<name>": …` and `remove volume "<name>": …` when the engine refuses.
    #[expect(
        clippy::disallowed_methods,
        reason = "IaC-reviewed: removes a volume the removal verdict allows, re-checked on the live object, never forced"
    )]
    pub async fn remove_volume(&self, cx: &CallContext, name: &str) -> Result<(), Error> {
        let inspect = format!("inspect volume {}", quote(name));
        let path = format!("/volumes/{}", path_id(&inspect, "volume", name)?);
        let facts: VolumeFacts = self.get(cx, &inspect, &path, "").await?;
        refuse_blocked(&removal::volume(&facts.driver, &facts.scope))?;
        let context = format!("remove volume {}", quote(name));
        self.delete(cx, &context, &path, "").await.map(drop)
    }

    /// Removes a Swarm config (`RemoveConfig`). Its value is never read: removal needs the ID
    /// alone.
    ///
    /// # Errors
    ///
    /// `remove config "<id>": …` when the engine refuses or cannot be reached.
    #[expect(
        clippy::disallowed_methods,
        reason = "IaC-reviewed: removes a Swarm config; its value is never read"
    )]
    pub async fn remove_config(&self, cx: &CallContext, id: &str) -> Result<(), Error> {
        refuse_blocked(&removal::swarm_object())?;
        let context = format!("remove config {}", quote(id));
        let path = format!("/configs/{}", path_id(&context, "config", id)?);
        self.delete(cx, &context, &path, "").await.map(drop)
    }

    /// Removes a Swarm secret (`RemoveSecret`). Its value is never read, logged or returned.
    ///
    /// # Errors
    ///
    /// `remove secret "<id>": …` when the engine refuses or cannot be reached.
    #[expect(
        clippy::disallowed_methods,
        reason = "IaC-reviewed: removes a Swarm secret; its value is never read"
    )]
    pub async fn remove_secret(&self, cx: &CallContext, id: &str) -> Result<(), Error> {
        refuse_blocked(&removal::swarm_object())?;
        let context = format!("remove secret {}", quote(id));
        let path = format!("/secrets/{}", path_id(&context, "secret", id)?);
        self.delete(cx, &context, &path, "").await.map(drop)
    }
}

/// A blocked verdict as Go's `fmt.Errorf("%w: %s", ErrRemovalUnsupported, reason)`.
fn refuse_blocked(verdict: &removal::Verdict) -> Result<(), Error> {
    match verdict.blocked_reason() {
        Some(reason) => Err(Error::sentinel(ErrorKind::RemovalUnsupported, reason)),
        None => Ok(()),
    }
}

/// `refuseLegacyNetworks`: a service whose spec attaches networks through the deprecated
/// top-level `Spec.Networks`. An update sends the spec back, and the daemon would read one
/// without them as detaching the service. The refusal names the remedy and never the networks.
/// A shape Go cannot decode fails closed (`decode service networks: …`), nothing sent.
pub(crate) fn refuse_legacy_networks(service: &Value) -> Result<(), Error> {
    let mut members = service.clone();
    drop_null_members(&mut members);
    let shim: LegacyNetworkShim = serde_json::from_value(members)
        .map_err(|error| Error::decode("decode service networks", &error))?;
    if shim
        .spec
        .networks
        .is_some_and(|networks| !networks.is_empty())
    {
        return Err(Error::sentinel(
            ErrorKind::ServiceUpdateUnsupported,
            LEGACY_NETWORKS,
        ));
    }
    Ok(())
}

/// A spec that no longer declares what a pinned refresh's caller checked: another reference, or
/// another digest, means someone redeployed it since, and re-pinning it would overwrite that.
fn refuse_changed_image(
    current: &str,
    reference: &image::Ref,
    expected: ExpectedImage<'_>,
) -> Result<(), Error> {
    let digest = if reference.has_digest {
        reference.digest.as_str()
    } else {
        ""
    };
    if image::base_ref(reference) == expected.reference && digest == expected.digest {
        return Ok(());
    }
    Err(Error::new(
        ErrorKind::SpecChanged,
        format!(
            "spec image {} is no longer the checked {}; refusing to re-pin it",
            quote(current),
            quote(&checked_image(expected)),
        ),
    ))
}

/// The image a pinned refresh's caller checked, as one reference.
fn checked_image(expected: ExpectedImage<'_>) -> String {
    if expected.digest.is_empty() {
        expected.reference.to_owned()
    } else {
        format!("{}@{}", expected.reference, expected.digest)
    }
}

/// moby's `validateServiceSpec`, on the members its typed spec would hold.
fn validate_service_spec(spec: &Value) -> Result<(), &'static str> {
    let template = spec.get("TaskTemplate");
    let present = |name: &str| {
        template
            .and_then(|template| template.get(name))
            .is_some_and(|member| !member.is_null())
    };
    let runtime = template
        .and_then(|template| template.get("Runtime"))
        .and_then(Value::as_str)
        .unwrap_or_default();
    let (container, plugin) = (present("ContainerSpec"), present("PluginSpec"));
    if container && plugin {
        return Err(
            "must not specify both a container spec and a plugin spec in the task template",
        );
    }
    if plugin && runtime != RUNTIME_PLUGIN {
        return Err("mismatched runtime with plugin spec");
    }
    if container && !runtime.is_empty() && runtime != RUNTIME_CONTAINER {
        return Err("mismatched runtime with container spec");
    }
    Ok(())
}

/// moby's `imageWithTagString` on the container spec's image, or else the plugin spec's remote:
/// `TagNameOnly` then `FamiliarString`, a reference that does not parse left as it is.
fn normalise_image(spec: &mut Value) {
    let Some(template) = spec.get_mut("TaskTemplate").and_then(Value::as_object_mut) else {
        return;
    };
    let member = if template
        .get("ContainerSpec")
        .is_some_and(|spec| !spec.is_null())
    {
        template
            .get_mut("ContainerSpec")
            .and_then(|spec| spec.get_mut("Image"))
    } else {
        template
            .get_mut("PluginSpec")
            .and_then(|spec| spec.get_mut("remote"))
    };
    let Some(Value::String(image)) = member else {
        return;
    };
    if let Ok(named) = Reference::parse_normalized_named(image) {
        *image = named.tag_name_only().familiar_string();
    }
}

/// How Swarm applies an update to `spec`: a replicated service at zero replicas and a job have no
/// running tasks to replace. A replicated mode without a replica count is read as rolling, so a
/// shape this build does not know is waited on rather than skipped.
fn rollout_of(spec: &Value) -> RolloutKind {
    let Some(mode) = spec.get("Mode") else {
        return RolloutKind::Rolling;
    };
    let present = |name: &str| mode.get(name).is_some_and(|member| !member.is_null());
    if present("ReplicatedJob") || present("GlobalJob") {
        return RolloutKind::None;
    }
    let replicas = mode
        .get("Replicated")
        .and_then(|replicated| replicated.get("Replicas"))
        .and_then(Value::as_u64);
    if replicas == Some(0) {
        RolloutKind::None
    } else {
        RolloutKind::Rolling
    }
}

fn empty_object() -> Value {
    Value::Object(Map::new())
}

/// `value` as an object, made an empty one when it is another type, as Go's typed spec holds a
/// zero struct where the answer had none.
fn as_object(value: &mut Value) -> &mut Map<String, Value> {
    match value {
        Value::Object(map) => map,
        other @ (Value::Null
        | Value::Bool(_)
        | Value::Number(_)
        | Value::String(_)
        | Value::Array(_)) => {
            *other = empty_object();
            as_object(other)
        }
    }
}

/// `parent`'s member `name` as an object, made one when it is missing or another type.
fn object_member<'map>(
    parent: &'map mut Map<String, Value>,
    name: &str,
) -> &'map mut Map<String, Value> {
    as_object(parent.entry(name).or_insert_with(empty_object))
}
