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

//! Check 8 and the identity snapshot (Go's `checks.go`, its end, and `postcondition.go`'s
//! snapshot half): every project-level network and volume the project declares already exists
//! with proven identity, and what each of them is at one instant.

use std::collections::{BTreeMap, HashMap, HashSet};

use runhold_docker::{CallContext, NetworkInfo, VolumeInfo};
use runhold_protocol::labels::compose;

use super::invoke::{NameList, list_names};
use super::outcome::Cause;
use super::preflight::{Facts, Options, Target, label, quote_raw};
use super::refusal::{Error, Reason, Refusal, quoted, refuse};
use crate::compose::scan::Findings;

/// Joins the fields of a composite identity (`identityFieldSeparator`): a unit separator cannot
/// occur in a driver name, a mount point or a timestamp, so two objects cannot be spelled into
/// one identity.
pub(super) const IDENTITY_FIELD_SEPARATOR: &str = "\x1f";

/// The key prefix of a Compose-managed object in a snapshot (`keyCompose`).
const KEY_COMPOSE: &str = "compose:";
/// The key prefix of a declared external object (`keyExternal`); kept apart from
/// [`KEY_COMPOSE`] so an object of each kind with one name can never be mistaken for the other.
const KEY_EXTERNAL: &str = "external:";

/// The identity of every network and volume a project owns or declares, at one instant
/// (`ResourceSnapshot`).
///
/// Identities, not names: a volume removed and recreated under the same name is a different
/// volume with none of the old one's data. Networks are keyed by their Docker ID; volumes, which
/// have none, by the fields that change when one is replaced. Declared external resources are
/// included, since one disappearing while a refresh runs is something the operation never
/// authorized; unrelated churn on a shared one can trip the comparison, which is the safe
/// direction.
#[derive(Clone, Debug, Default, PartialEq, Eq)]
pub struct ResourceSnapshot {
    /// `compose:<name>` or `external:<name>` to the network's ID.
    pub networks: BTreeMap<String, String>,
    /// `compose:<name>` or `external:<name>` to the volume's composite identity.
    pub volumes: BTreeMap<String, String>,
}

impl ResourceSnapshot {
    /// The kind of difference between two snapshots, if there is one (`changed`).
    pub(super) fn changed(&self, other: &Self) -> Option<Cause> {
        if self.networks != other.networks {
            return Some(Cause::NetworkChanged);
        }
        if self.volumes != other.volumes {
            return Some(Cause::VolumeChanged);
        }
        None
    }
}

/// A network's identity (`networkIdentity`): its Docker ID, regenerated when one is removed and
/// recreated.
fn network_identity(network: &NetworkInfo) -> String {
    network.network_id.clone()
}

/// What tells one volume from another wearing its name (`volumeIdentity`).
///
/// A recreated volume is identical in name, driver and mount point while its contents are gone;
/// the creation time is the only field that moves. A volume that reports none has no identity at
/// all rather than a stable-looking one, and [`require_provable_identity`] refuses it.
fn volume_identity(volume: &VolumeInfo) -> String {
    if volume.created_at.trim().is_empty() {
        return String::new();
    }
    [
        volume.driver.as_str(),
        volume.mountpoint.as_str(),
        volume.created_at.as_str(),
    ]
    .join(IDENTITY_FIELD_SEPARATOR)
}

/// One real network or volume, reduced to what proving a declaration needs (`object`).
struct Object<'facts> {
    name: &'facts str,
    labels: Option<&'facts BTreeMap<String, String>>,
    identity: String,
}

fn networks(facts: &Facts) -> Vec<Object<'_>> {
    facts
        .networks
        .iter()
        .map(|network| Object {
            name: &network.name,
            labels: network.labels.as_ref(),
            identity: network_identity(network),
        })
        .collect()
}

fn volumes(facts: &Facts) -> Vec<Object<'_>> {
    facts
        .volumes
        .iter()
        .map(|volume| Object {
            name: &volume.volume_name,
            labels: volume.labels.as_ref(),
            identity: volume_identity(volume),
        })
        .collect()
}

/// What check 8 proved (`declaredResources`).
pub(super) struct Declared {
    pub(super) networks: Vec<String>,
    pub(super) volumes: Vec<String>,
    pub(super) snapshot: ResourceSnapshot,
}

/// Check 8 (`checkDeclaredResources`): every project-level network and volume the project
/// declares already exists, and its identity is proven.
///
/// `up <service>` creates missing project resources (`--no-deps` bounds dependent services, not
/// resources), so an absent one turns a digest refresh into a resource-creating operation.
pub(super) async fn check_declared(
    cx: &CallContext,
    opts: &Options,
    plugin: &str,
    target: &Target,
    facts: &Facts,
    findings: &Findings,
) -> Result<Declared, Error> {
    let network_keys = list_names(cx, opts, plugin, NameList::Networks).await?;
    let volume_keys = list_names(cx, opts, plugin, NameList::Volumes).await?;
    let (networks, volumes) = (networks(facts), volumes(facts));
    let project = target.project.as_str();
    require_present(
        &networks,
        &Declaration {
            project,
            key_label: compose::NETWORK,
            keys: &network_keys,
            external: &findings.external_networks,
            kind: "network",
        },
    )?;
    require_present(
        &volumes,
        &Declaration {
            project,
            key_label: compose::VOLUME,
            keys: &volume_keys,
            external: &findings.external_volumes,
            kind: "volume",
        },
    )?;
    let snapshot = ResourceSnapshot {
        networks: identities(
            &networks,
            project,
            &network_keys,
            &findings.external_networks,
        ),
        volumes: identities(&volumes, project, &volume_keys, &findings.external_volumes),
    };
    // Usable as a before-image, not merely present: an object it cannot tell from a replacement
    // is one the comparison after `up` would call unchanged whatever happened.
    require_provable_identity(&snapshot.networks, "network")?;
    require_provable_identity(&snapshot.volumes, "volume")?;
    Ok(Declared {
        networks: network_keys,
        volumes: volume_keys,
        snapshot,
    })
}

/// One kind of declaration [`require_present`] checks.
struct Declaration<'decl> {
    project: &'decl str,
    key_label: &'decl str,
    keys: &'decl [String],
    external: &'decl BTreeMap<String, String>,
    kind: &'decl str,
}

/// Refuses unless every declared key names something already there (`requirePresent`).
///
/// A Compose-managed resource is proven through the labels Compose stamps on it, never by name: a
/// guessed name would attribute an unrelated object. An `external: true` resource is one Compose
/// never creates or labels, so its name is its identity, which is what Compose matches on; `up`
/// fails on a missing one rather than creating it.
fn require_present(objects: &[Object<'_>], declaration: &Declaration<'_>) -> Result<(), Refusal> {
    let named: HashSet<&str> = objects.iter().map(|object| object.name).collect();
    let labeled: HashSet<&str> = objects
        .iter()
        .filter(|object| label(object.labels, compose::PROJECT) == declaration.project)
        .map(|object| label(object.labels, declaration.key_label))
        .filter(|key| !key.is_empty())
        .collect();
    let Declaration { project, kind, .. } = declaration;
    for key in declaration.keys {
        if let Some(real_name) = declaration.external.get(key) {
            if !named.contains(real_name.as_str()) {
                return Err(refuse(
                    Reason::DeclaredResourceMissing,
                    format!(
                        "project {} declares external {kind} {}, which names no {kind} on this \
                         node",
                        quote_raw(project),
                        quoted(real_name)
                    ),
                ));
            }
            continue;
        }
        if !labeled.contains(key.as_str()) {
            return Err(refuse(
                Reason::DeclaredResourceMissing,
                format!(
                    "project {} declares {kind} {}, and no {kind} on this node carries this \
                     project's Compose labels for it; a refresh would create it",
                    quote_raw(project),
                    quoted(key)
                ),
            ));
        }
    }
    Ok(())
}

/// Reduces the objects a declaration check looked at to the snapshot it compares later
/// (`identities`): everything this project's Compose labels claim, and every declared external
/// resource by the name the project names it with.
fn identities(
    objects: &[Object<'_>],
    project: &str,
    keys: &[String],
    external: &BTreeMap<String, String>,
) -> BTreeMap<String, String> {
    let mut snapshot = BTreeMap::new();
    // The last object of a name wins, as Go's map assignment in list order does.
    let mut by_name: HashMap<&str, &str> = HashMap::with_capacity(objects.len());
    for object in objects {
        by_name.insert(object.name, &object.identity);
        if label(object.labels, compose::PROJECT) == project {
            snapshot.insert(
                format!("{KEY_COMPOSE}{}", object.name),
                object.identity.clone(),
            );
        }
    }
    for key in keys {
        let Some(real_name) = external.get(key) else {
            continue;
        };
        if let Some(identity) = by_name.get(real_name.as_str()) {
            snapshot.insert(format!("{KEY_EXTERNAL}{real_name}"), (*identity).to_owned());
        }
    }
    snapshot
}

/// Refuses a project whose resources cannot be told apart from replacements
/// (`requireProvableIdentity`): one object with no identity is one the comparison afterwards
/// would call unchanged whatever happened to it. Keys are visited in sorted order.
fn require_provable_identity(
    snapshot: &BTreeMap<String, String>,
    kind: &str,
) -> Result<(), Refusal> {
    let Some((key, _)) = snapshot.iter().find(|(_, identity)| identity.is_empty()) else {
        return Ok(());
    };
    let name = key.split_once(':').map_or(key.as_str(), |(_, name)| name);
    Err(refuse(
        Reason::ResourceIdentityUnprovable,
        format!(
            "{kind} {} reports nothing that would tell it apart from a replacement under the \
             same name, so a refresh could not prove it survived",
            quoted(name)
        ),
    ))
}

/// Rebuilds the identity snapshot from a later observation by the before-image's rule
/// (`snapshotFrom`).
///
/// Rebuilt rather than looked up key by key, which is what makes a creation visible: a
/// project-labeled network that did not exist before appears as a key the before-image lacks.
/// External resources carry no label to enumerate them by, so only the declared ones are watched,
/// by name.
pub(super) fn snapshot_from(
    facts: &Facts,
    project: &str,
    before: &ResourceSnapshot,
) -> ResourceSnapshot {
    let mut after = ResourceSnapshot::default();
    for object in networks(facts) {
        fill(&mut after.networks, &before.networks, project, &object);
    }
    for object in volumes(facts) {
        fill(&mut after.volumes, &before.volumes, project, &object);
    }
    after
}

/// Records one object's identity under the keys the snapshot rule gives it (`fill`).
fn fill(
    into: &mut BTreeMap<String, String>,
    before: &BTreeMap<String, String>,
    project: &str,
    object: &Object<'_>,
) {
    if label(object.labels, compose::PROJECT) == project {
        into.insert(
            format!("{KEY_COMPOSE}{}", object.name),
            object.identity.clone(),
        );
    }
    let external_key = format!("{KEY_EXTERNAL}{}", object.name);
    if before.contains_key(&external_key) {
        into.insert(external_key, object.identity.clone());
    }
}
