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

//! A node-local prune, or its plan (`internal/dockerclient/prune.go`).
//!
//! Prune is one of the runtime mutations the IaC-safety invariant allows: it removes stopped
//! containers, unused networks, images, build cache and, only when asked, unused volumes, and
//! never touches a service, a stack or a declared object. Every category but the build cache
//! skips what carries `runhold.prune.protect=true`, unless a manual run overrides it.
//!
//! Networks are listed and removed one by one, never through the engine's network prune: on a
//! Swarm manager that endpoint also prunes unused cluster-scope overlays, which would exceed the
//! node-local contract and could remove a network a stack scaled to zero still needs. Whether a
//! network is attached is read from its inspect, since the list fills `Containers` only for API
//! clients older than 1.28.

use std::collections::{BTreeMap, BTreeSet};
use std::fmt::Write as _;
use std::time::Duration;

use jiff::{SignedDuration, Timestamp};
use runhold_protocol::go_json::GoTime;
use runhold_protocol::go_text::quote;
use runhold_protocol::labels::{KEY_PRUNE_PROTECT, is_protected};
use serde::{Deserialize, Serialize};

use crate::client::{Client, first_value, path_id};
use crate::context::CallContext;
use crate::diskusage::DiskUsage;
use crate::error::Error;

/// The engine's own networks, never prune candidates.
const BUILTIN_NETWORK_NAMES: [&str; 3] = ["bridge", "host", "none"];

/// Docker's "not a plugin, not cluster-wide" value: the only volume driver the engine's prune
/// reaches, and the scope of an engine-local network.
const DOCKER_LOCAL_SCOPE: &str = "local";

const CONTAINER_STATE_RUNNING: &str = "running";

/// One prune run, real or a plan (`PrunePolicy`), the decoded parameters of the `node.prune`
/// action.
#[derive(Clone, Copy, Debug, Default, PartialEq, Eq)]
#[expect(
    clippy::struct_excessive_bools,
    reason = "independent switches of one wire action's parameters, each read on its own"
)]
pub struct PrunePolicy {
    /// Keeps whatever is newer than this age; zero is no age filter.
    pub until: Duration,
    /// Prunes stopped containers.
    pub containers: bool,
    /// Prunes unused engine-local networks.
    pub networks: bool,
    /// Prunes unused images.
    pub images: bool,
    /// Prunes the build cache.
    pub build_cache: bool,
    /// Prunes every unused image, not only the dangling (untagged) ones.
    pub all_images: bool,
    /// Prunes unused volumes, named or anonymous: opt-in, never implied by another category
    /// (maintenance.md §10.10).
    pub volumes: bool,
    /// Counts and sizes what a run would remove, removing nothing.
    pub dry_run: bool,
    /// Drops the `runhold.prune.protect` guard for this run. Only a manual trigger may set it
    /// (labels.md); the caller gates that.
    pub protect_override: bool,
}

/// One category's outcome, or its estimate in a plan (`PruneCategoryResult`).
#[derive(Clone, Copy, Debug, Default, PartialEq, Eq, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct PruneCategoryResult {
    pub count: u64,
    pub space_reclaimed: u64,
    /// Candidates left only for `runhold.prune.protect=true`; zero under an override. Computed
    /// for containers and images, the two categories whose real run lists no candidates.
    #[serde(default, skip_serializing_if = "is_zero")]
    pub protected_skipped: u64,
}

#[expect(
    clippy::trivially_copy_pass_by_ref,
    reason = "serde's skip_serializing_if takes a reference"
)]
const fn is_zero(value: &u64) -> bool {
    *value == 0
}

/// Every category's outcome (`PruneResult`); a category the policy left out is `None`.
#[derive(Clone, Copy, Debug, Default, PartialEq, Eq, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct PruneResult {
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub containers: Option<PruneCategoryResult>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub networks: Option<PruneCategoryResult>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub images: Option<PruneCategoryResult>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub build_cache: Option<PruneCategoryResult>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub volumes: Option<PruneCategoryResult>,
}

type Labels = Option<BTreeMap<String, String>>;

fn protected(labels: &Labels) -> bool {
    labels.as_ref().is_some_and(is_protected)
}

#[derive(Debug, Default, Deserialize)]
#[serde(default, rename_all = "PascalCase")]
struct ContainerEntry {
    state: String,
    created: i64,
    labels: Labels,
    #[serde(rename = "ImageID")]
    image_id: String,
    size_rw: i64,
}

#[derive(Debug, Default, Deserialize)]
#[serde(default, rename_all = "PascalCase")]
struct ImageEntry {
    #[serde(rename = "Id")]
    id: String,
    created: i64,
    labels: Labels,
    repo_tags: Option<Vec<String>>,
    repo_digests: Option<Vec<String>>,
    size: i64,
}

impl ImageEntry {
    fn dangling(&self) -> bool {
        self.repo_tags.as_ref().is_none_or(Vec::is_empty)
            && self.repo_digests.as_ref().is_none_or(Vec::is_empty)
    }
}

#[derive(Debug, Default, Deserialize)]
#[serde(default, rename_all = "PascalCase")]
struct NetworkEntry {
    name: String,
    #[serde(rename = "Id")]
    id: String,
    created: GoTime,
    scope: String,
    config_only: bool,
    labels: Labels,
}

#[derive(Debug, Default, Deserialize)]
#[serde(default, rename_all = "PascalCase")]
struct NetworkAttachments {
    containers: Option<serde_json::Map<String, serde_json::Value>>,
}

/// A prune endpoint's report: what it deleted, and the bytes it freed.
#[derive(Debug, Default, Deserialize)]
#[serde(default, rename_all = "PascalCase")]
struct ContainersReport {
    containers_deleted: Option<Vec<String>>,
    space_reclaimed: u64,
}

#[derive(Debug, Default, Deserialize)]
#[serde(default, rename_all = "PascalCase")]
struct ImagesReport {
    images_deleted: Option<Vec<ImageDeleted>>,
    space_reclaimed: u64,
}

/// moby's `image.DeleteResponse`: an untagging and a deletion are both entries.
#[derive(Debug, Default, Deserialize)]
#[serde(default, rename_all = "PascalCase")]
struct ImageDeleted {
    #[serde(rename = "Untagged")]
    _untagged: String,
    #[serde(rename = "Deleted")]
    _deleted: String,
}

#[derive(Debug, Default, Deserialize)]
#[serde(default, rename_all = "PascalCase")]
struct CachesReport {
    caches_deleted: Option<Vec<String>>,
    space_reclaimed: u64,
}

#[derive(Debug, Default, Deserialize)]
#[serde(default, rename_all = "PascalCase")]
struct VolumesReport {
    volumes_deleted: Option<Vec<String>>,
    space_reclaimed: u64,
}

fn count<T>(deleted: Option<&Vec<T>>) -> u64 {
    deleted.map_or(0, |deleted| deleted.len() as u64)
}

/// A report decoded as moby's prune calls decode it, under moby's own prefix.
fn report<T: serde::de::DeserializeOwned>(
    body: &[u8],
    moby: &str,
    context: &str,
) -> Result<T, Error> {
    first_value(body).map_err(|error| Error::decode(moby, &error).wrap(context))
}

impl Client {
    /// Prunes, or with `dry_run` plans a prune of, each category `policy` enables
    /// (`PruneNode`), in a fixed order: containers, networks, images, build cache, volumes.
    ///
    /// # Errors
    ///
    /// The first category's failure, under its name (`prune containers: …`, `prune networks: …`,
    /// `prune images: …`, `prune build cache: …`, `prune volumes: …`). What earlier categories
    /// removed stays removed.
    pub async fn prune_node(
        &self,
        cx: &CallContext,
        policy: &PrunePolicy,
    ) -> Result<PruneResult, Error> {
        let mut result = PruneResult::default();
        if policy.containers {
            let outcome = self.prune_containers(cx, policy).await;
            result.containers = Some(outcome.map_err(|error| error.wrap("prune containers"))?);
        }
        if policy.networks {
            let outcome = self.prune_networks(cx, policy).await;
            result.networks = Some(outcome.map_err(|error| error.wrap("prune networks"))?);
        }
        if policy.images {
            let outcome = self.prune_images(cx, policy).await;
            result.images = Some(outcome.map_err(|error| error.wrap("prune images"))?);
        }
        if policy.build_cache {
            let outcome = self.prune_build_cache(cx, policy).await;
            result.build_cache = Some(outcome.map_err(|error| error.wrap("prune build cache"))?);
        }
        if policy.volumes {
            let outcome = self.prune_volumes(cx, policy).await;
            result.volumes = Some(outcome.map_err(|error| error.wrap("prune volumes"))?);
        }
        Ok(result)
    }

    /// The cutoff of `until` on the injected clock.
    fn prune_cutoff(&self, until: Duration) -> Option<Timestamp> {
        prune_cutoff(self.now(), until)
    }

    async fn prune_containers_list(
        &self,
        cx: &CallContext,
        query: &str,
    ) -> Result<Vec<ContainerEntry>, Error> {
        self.get(cx, "list containers", "/containers/json", query)
            .await
    }

    #[expect(
        clippy::disallowed_methods,
        reason = "IaC-reviewed: prunes stopped containers, protected ones skipped"
    )]
    async fn prune_containers(
        &self,
        cx: &CallContext,
        policy: &PrunePolicy,
    ) -> Result<PruneCategoryResult, Error> {
        if policy.dry_run {
            return self.plan_container_prune(cx, policy).await;
        }
        let query = prune_real_filters(policy, true).query();
        let context = "containers prune";
        let body = self.post(cx, context, "/containers/prune", &query).await?;
        let pruned: ContainersReport = report(&body, "Error retrieving disk usage", context)?;
        let mut result = PruneCategoryResult {
            count: count(pruned.containers_deleted.as_ref()),
            space_reclaimed: pruned.space_reclaimed,
            protected_skipped: 0,
        };
        if !policy.protect_override {
            result.protected_skipped = self
                .count_protected_containers(cx, policy)
                .await
                .map_err(|error| error.wrap("count protected containers"))?;
        }
        Ok(result)
    }

    /// What the real run's single prune call cannot report: the stopped containers it left for
    /// their protection label (`countProtectedContainers`).
    async fn count_protected_containers(
        &self,
        cx: &CallContext,
        policy: &PrunePolicy,
    ) -> Result<u64, Error> {
        let containers = self.prune_containers_list(cx, "all=1").await?;
        let cutoff = self.prune_cutoff(policy.until);
        let protected = containers
            .iter()
            .filter(|entry| entry.state != CONTAINER_STATE_RUNNING)
            .filter(|entry| protected(&entry.labels))
            .filter(|entry| !too_recent(unix(entry.created), cutoff))
            .count();
        Ok(protected as u64)
    }

    async fn plan_container_prune(
        &self,
        cx: &CallContext,
        policy: &PrunePolicy,
    ) -> Result<PruneCategoryResult, Error> {
        let containers = self.prune_containers_list(cx, "all=1&size=1").await?;
        let cutoff = self.prune_cutoff(policy.until);
        let mut result = PruneCategoryResult::default();
        for entry in &containers {
            if entry.state == CONTAINER_STATE_RUNNING || too_recent(unix(entry.created), cutoff) {
                continue;
            }
            if protected(&entry.labels) && !policy.protect_override {
                result.protected_skipped += 1;
                continue;
            }
            result.count += 1;
            result.space_reclaimed = add_size(result.space_reclaimed, entry.size_rw);
        }
        Ok(result)
    }

    /// Lists the networks, keeps the candidates the list alone qualifies, and confirms each is
    /// unattached through its inspect before removing it, or in a plan counting it
    /// (`pruneNetworks`).
    #[expect(
        clippy::disallowed_methods,
        reason = "IaC-reviewed: removes unused engine-local networks one by one, never the engine's network prune"
    )]
    async fn prune_networks(
        &self,
        cx: &CallContext,
        policy: &PrunePolicy,
    ) -> Result<PruneCategoryResult, Error> {
        let networks: Vec<NetworkEntry> = self.get(cx, "list networks", "/networks", "").await?;
        let cutoff = self.prune_cutoff(policy.until);
        let mut result = PruneCategoryResult::default();
        for network in &networks {
            if !network_passes_static_filters(network, cutoff, policy.protect_override) {
                continue;
            }
            let inspect = format!("inspect network {}", quote(&network.name));
            let path = format!(
                "/networks/{}",
                path_id(
                    &format!("{inspect}: network inspect"),
                    "network",
                    &network.id
                )?
            );
            let attachments: NetworkAttachments = self
                .get(cx, "network inspect", &path, "")
                .await
                .map_err(|error| error.wrap(&inspect))?;
            if attachments
                .containers
                .as_ref()
                .is_some_and(|map| !map.is_empty())
            {
                continue;
            }
            if !policy.dry_run {
                let remove = format!("remove network {}", quote(&network.name));
                self.delete(cx, &remove, &path, "").await?;
            }
            result.count += 1;
        }
        Ok(result)
    }

    #[expect(
        clippy::disallowed_methods,
        reason = "IaC-reviewed: prunes unused images, protected ones skipped"
    )]
    async fn prune_images(
        &self,
        cx: &CallContext,
        policy: &PrunePolicy,
    ) -> Result<PruneCategoryResult, Error> {
        if policy.dry_run {
            return self.plan_image_prune(cx, policy).await;
        }
        let mut filters = prune_real_filters(policy, true);
        filters.add("dangling", (!policy.all_images).to_string());
        let context = "images prune";
        let body = self
            .post(cx, context, "/images/prune", &filters.query())
            .await?;
        let pruned: ImagesReport = report(&body, "Error retrieving disk usage", context)?;
        let mut result = PruneCategoryResult {
            count: count(pruned.images_deleted.as_ref()),
            space_reclaimed: pruned.space_reclaimed,
            protected_skipped: 0,
        };
        if !policy.protect_override {
            result.protected_skipped = self
                .count_protected_images(cx, policy)
                .await
                .map_err(|error| error.wrap("count protected images"))?;
        }
        Ok(result)
    }

    /// What both image passes read (`imagePruneInputs`): the images any container, running or
    /// not, still uses, and the image list.
    async fn image_prune_inputs(
        &self,
        cx: &CallContext,
    ) -> Result<(BTreeSet<String>, Vec<ImageEntry>), Error> {
        let containers = self.prune_containers_list(cx, "all=1").await?;
        let in_use = containers.into_iter().map(|entry| entry.image_id).collect();
        let images = self.get(cx, "list images", "/images/json", "").await?;
        Ok((in_use, images))
    }

    /// The candidates of an image prune: dangling unless all are asked for, unused, old enough.
    fn image_candidates<'image>(
        &self,
        policy: &PrunePolicy,
        in_use: &'image BTreeSet<String>,
        images: &'image [ImageEntry],
    ) -> impl Iterator<Item = &'image ImageEntry> {
        let cutoff = self.prune_cutoff(policy.until);
        let all_images = policy.all_images;
        images.iter().filter(move |image| {
            (all_images || image.dangling())
                && !in_use.contains(&image.id)
                && !too_recent(unix(image.created), cutoff)
        })
    }

    /// The real run's counterpart of the plan's protected count (`countProtectedImages`).
    async fn count_protected_images(
        &self,
        cx: &CallContext,
        policy: &PrunePolicy,
    ) -> Result<u64, Error> {
        let (in_use, images) = self.image_prune_inputs(cx).await?;
        let protected = self
            .image_candidates(policy, &in_use, &images)
            .filter(|image| protected(&image.labels))
            .count();
        Ok(protected as u64)
    }

    async fn plan_image_prune(
        &self,
        cx: &CallContext,
        policy: &PrunePolicy,
    ) -> Result<PruneCategoryResult, Error> {
        let (in_use, images) = self.image_prune_inputs(cx).await?;
        let mut result = PruneCategoryResult::default();
        for image in self.image_candidates(policy, &in_use, &images) {
            if protected(&image.labels) && !policy.protect_override {
                result.protected_skipped += 1;
                continue;
            }
            result.count += 1;
            result.space_reclaimed = add_size(result.space_reclaimed, image.size);
        }
        Ok(result)
    }

    #[expect(
        clippy::disallowed_methods,
        reason = "IaC-reviewed: prunes the build cache"
    )]
    async fn prune_build_cache(
        &self,
        cx: &CallContext,
        policy: &PrunePolicy,
    ) -> Result<PruneCategoryResult, Error> {
        if policy.dry_run {
            return self.plan_build_cache_prune(cx, policy).await;
        }
        let context = "build cache prune";
        let query = build_cache_filters(policy).query();
        let body = self.post(cx, context, "/build/prune", &query).await?;
        let pruned: CachesReport = report(&body, "error retrieving disk usage", context)?;
        Ok(PruneCategoryResult {
            count: count(pruned.caches_deleted.as_ref()),
            space_reclaimed: pruned.space_reclaimed,
            protected_skipped: 0,
        })
    }

    /// The build-cache records a prune would evict (`planBuildCachePrune`). A shared record is
    /// counted, on purpose: the prune evicts it and the engine puts its size in what it freed,
    /// though the disk-usage summary leaves those bytes to the image layers holding them.
    async fn plan_build_cache_prune(
        &self,
        cx: &CallContext,
        policy: &PrunePolicy,
    ) -> Result<PruneCategoryResult, Error> {
        let usage = self
            .prune_disk_usage(cx, "type=build-cache&verbose=1")
            .await?;
        let cutoff = self.prune_cutoff(policy.until);
        let mut result = PruneCategoryResult::default();
        for record in usage.build_cache.iter().filter(|record| !record.in_use) {
            // buildkit's KeepDuration: the last use when known, else the creation.
            let last_used = record.last_used_at.unwrap_or(record.created_at);
            if too_recent(go_instant(last_used), cutoff) {
                continue;
            }
            result.count += 1;
            result.space_reclaimed = add_size(result.space_reclaimed, record.size);
        }
        Ok(result)
    }

    /// Prunes every unused volume, named or anonymous, once opted in (`pruneVolumes`); the `all`
    /// filter widens the engine's anonymous-only default to that.
    #[expect(
        clippy::disallowed_methods,
        reason = "IaC-reviewed: prunes unused volumes, only when opted in, protected ones skipped"
    )]
    async fn prune_volumes(
        &self,
        cx: &CallContext,
        policy: &PrunePolicy,
    ) -> Result<PruneCategoryResult, Error> {
        if policy.dry_run {
            return self.plan_volume_prune(cx, policy).await;
        }
        let mut filters = prune_real_filters(policy, false);
        filters.add("all", "true".to_owned());
        let context = "volumes prune";
        let body = self
            .post(cx, context, "/volumes/prune", &filters.query())
            .await?;
        let pruned: VolumesReport = report(&body, "error retrieving volume prune report", context)?;
        Ok(PruneCategoryResult {
            count: count(pruned.volumes_deleted.as_ref()),
            space_reclaimed: pruned.space_reclaimed,
            protected_skipped: 0,
        })
    }

    /// The volumes the engine's prune would remove (`planVolumePrune`), from the disk usage, the
    /// only answer with a volume's size: the local driver, no driver options (a mount-backed
    /// volume frees nothing and the engine skips it), and no reference.
    async fn plan_volume_prune(
        &self,
        cx: &CallContext,
        policy: &PrunePolicy,
    ) -> Result<PruneCategoryResult, Error> {
        let usage = self.prune_disk_usage(cx, "type=volume&verbose=1").await?;
        let mut result = PruneCategoryResult::default();
        for volume in &usage.volumes {
            if volume.driver != DOCKER_LOCAL_SCOPE
                || volume
                    .options
                    .as_ref()
                    .is_some_and(|options| !options.is_empty())
            {
                continue;
            }
            let Some(usage) = volume
                .usage_data
                .as_ref()
                .filter(|data| data.ref_count == 0)
            else {
                continue;
            };
            if !policy.protect_override && protected(&volume.labels) {
                continue;
            }
            result.count += 1;
            result.space_reclaimed = add_size(result.space_reclaimed, usage.size);
        }
        Ok(result)
    }

    async fn prune_disk_usage(&self, cx: &CallContext, query: &str) -> Result<DiskUsage, Error> {
        self.system_df(cx, "disk usage", query).await
    }
}

/// When a resource must have been created by to be a candidate (`pruneCutoff`), the engine's own
/// `until`; `None` is no age filter.
fn prune_cutoff(now: Timestamp, until: Duration) -> Option<Timestamp> {
    if until.is_zero() {
        return None;
    }
    let cutoff = SignedDuration::try_from(until)
        .ok()
        .and_then(|until| now.checked_sub(until).ok());
    Some(cutoff.unwrap_or(Timestamp::MIN))
}

/// Whether `created` is newer than the cutoff and so kept (`tooRecent`).
fn too_recent(created: Timestamp, cutoff: Option<Timestamp>) -> bool {
    cutoff.is_some_and(|cutoff| created > cutoff)
}

/// Go's `time.Unix(seconds, 0)`, clamped to the instants jiff holds.
fn unix(seconds: i64) -> Timestamp {
    Timestamp::from_second(seconds).unwrap_or(if seconds > 0 {
        Timestamp::MAX
    } else {
        Timestamp::MIN
    })
}

/// A Go time as an instant; one past jiff's last instant, late on 9999-12-31, is after any
/// cutoff.
fn go_instant(time: GoTime) -> Timestamp {
    time.timestamp().unwrap_or(Timestamp::MAX)
}

/// `total` plus a size the engine reported, when it is one (`-1` is never computed); Go's
/// `uint64` sum wraps.
fn add_size(total: u64, size: i64) -> u64 {
    u64::try_from(size).map_or(total, |size| total.wrapping_add(size))
}

/// Whether a network passes every candidate check its list entry answers
/// (`networkPassesStaticFilters`): not built in or config-only, engine-local (a Swarm-scope one is
/// the cluster's), not protected, and old enough. Its attachment needs its inspect.
fn network_passes_static_filters(
    network: &NetworkEntry,
    cutoff: Option<Timestamp>,
    protect_override: bool,
) -> bool {
    if network.config_only || BUILTIN_NETWORK_NAMES.contains(&network.name.as_str()) {
        return false;
    }
    if network.scope != DOCKER_LOCAL_SCOPE {
        return false;
    }
    if !protect_override && protected(&network.labels) {
        return false;
    }
    !too_recent(go_instant(network.created), cutoff)
}

/// moby's `client.Filters`: each key's set of values, sent as JSON in the `filters` parameter.
#[derive(Debug, Default)]
struct Filters(BTreeMap<&'static str, BTreeSet<String>>);

impl Filters {
    fn add(&mut self, key: &'static str, value: String) {
        self.0.entry(key).or_default().insert(value);
    }

    /// The query moby's `updateURLValues` writes: none for no filter, else `filters=` and
    /// `{"key":{"value":true}}` with sorted keys, as `url.Values.Encode` escapes it.
    fn query(&self) -> String {
        if self.0.is_empty() {
            return String::new();
        }
        let mut json = String::from("{");
        for (index, (key, values)) in self.0.iter().enumerate() {
            if index > 0 {
                json.push(',');
            }
            let _ = write!(json, "{}:{{", json_string(key));
            for (index, value) in values.iter().enumerate() {
                if index > 0 {
                    json.push(',');
                }
                let _ = write!(json, "{}:true", json_string(value));
            }
            json.push('}');
        }
        json.push('}');
        format!("filters={}", query_escape(&json))
    }
}

fn json_string(text: &str) -> String {
    serde_json::Value::String(text.to_owned()).to_string()
}

/// Go's `url.QueryEscape`: every byte but an ASCII letter, digit, `-`, `_`, `.` and `~` as `%XX`,
/// a space as `+`.
fn query_escape(text: &str) -> String {
    let mut escaped = String::with_capacity(text.len());
    for byte in text.bytes() {
        match byte {
            b'A'..=b'Z' | b'a'..=b'z' | b'0'..=b'9' | b'-' | b'_' | b'.' | b'~' => {
                escaped.push(char::from(byte));
            }
            b' ' => escaped.push('+'),
            _ => {
                let _ = write!(escaped, "%{byte:02X}");
            }
        }
    }
    escaped
}

/// The `label!` and `until` filters of the container, image and volume prunes
/// (`pruneRealFilters`); the volume prune takes no `until`.
fn prune_real_filters(policy: &PrunePolicy, include_until: bool) -> Filters {
    let mut filters = Filters::default();
    if !policy.protect_override {
        filters.add("label!", format!("{KEY_PRUNE_PROTECT}=true"));
    }
    if include_until && !policy.until.is_zero() {
        filters.add("until", go_duration(policy.until));
    }
    filters
}

/// The build-cache prune's filters (`buildCacheFilters`): `until` alone. The endpoint takes
/// `label!` too, but the engine's buildkit ignores it, and build-cache records carry no labels.
fn build_cache_filters(policy: &PrunePolicy) -> Filters {
    let mut filters = Filters::default();
    if !policy.until.is_zero() {
        filters.add("until", go_duration(policy.until));
    }
    filters
}

/// Go's `time.Duration.String`: `72h3m0.5s`, a span under a second in the largest unit that keeps
/// it at one or more (`1.5ms`, `999ns`, `µs` with the micro sign), `0s` for zero.
fn go_duration(duration: Duration) -> String {
    let nanos = duration.as_nanos();
    if nanos == 0 {
        return "0s".to_owned();
    }
    if nanos < 1_000_000_000 {
        let (precision, unit) = if nanos < 1_000 {
            (0, "ns")
        } else if nanos < 1_000_000 {
            (3, "\u{b5}s")
        } else {
            (6, "ms")
        };
        let (fraction, whole) = go_fraction(nanos, precision);
        return format!("{whole}{fraction}{unit}");
    }
    let (fraction, seconds) = go_fraction(nanos, 9);
    let minutes = seconds / 60;
    let hours = minutes / 60;
    let mut text = String::new();
    if hours > 0 {
        let _ = write!(text, "{hours}h");
    }
    if minutes > 0 {
        let _ = write!(text, "{}m", minutes % 60);
    }
    let _ = write!(text, "{}{fraction}s", seconds % 60);
    text
}

/// Go's `fmtFrac`: the last `precision` digits of `value` as a fraction with its trailing zeros
/// dropped (empty when all are zero), and what is left of `value`.
fn go_fraction(value: u128, precision: u32) -> (String, u128) {
    let divisor = 10_u128.pow(precision);
    let digits = value % divisor;
    if digits == 0 {
        return (String::new(), value / divisor);
    }
    let width = usize::try_from(precision).unwrap_or_default();
    let written = format!("{digits:0width$}");
    (
        format!(".{}", written.trim_end_matches('0')),
        value / divisor,
    )
}

#[cfg(test)]
#[path = "prune_tests.rs"]
mod tests;
