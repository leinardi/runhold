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

//! What uses each network, volume, config and secret Runhold knows about, and whether it is safe
//! to remove (`internal/consumers`).
//!
//! It is the read side of the per-evidence-source completeness model of docs/features/data-model.md
//! ("Inventory completeness" and "Coverage evaluation algorithm"), which is normative. The
//! invariant everything here serves: stale, incomplete, offline or degraded inventory reports
//! unknown, never safe.

pub mod compose_authority;
mod coverage;
mod index;
mod snapshot;

#[cfg(test)]
pub(crate) mod testing;
#[cfg(test)]
mod tests;

use std::collections::HashMap;
use std::sync::Arc;
use std::time::Duration;

use clock::Clock;
use jiff::{SignedDuration, Timestamp};
use runhold_protocol::labels;
use runhold_protocol::wire::InventoryKind;
use sqlx::SqlitePool;

use self::coverage::Coverage;
use self::index::{ConsumerIndex, ResourceKind};
use self::snapshot::Snapshot;
use crate::db::repo::networks::Network;
use crate::db::repo::volumes::Volume;
use crate::db::stamp;

pub use self::snapshot::LoadError;

/// The only agent status whose statements are current (`agentStatusOnline`): `degraded` reaches
/// the transport but not Docker, so its inventory is stale by definition.
const AGENT_STATUS_ONLINE: &str = "online";

/// Docker's scope of an engine-local network (`dockerLocalScope`): it exists on one engine, and
/// only that engine's containers can attach to it.
const DOCKER_LOCAL_SCOPE: &str = "local";

/// A resource's removal-safety answer as far as consumers go (`Safety`). Whether Runhold removes
/// that kind of resource at all is the separate [`runhold_protocol::removal`] question.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash)]
pub enum Safety {
    /// The evidence needed was covered, and nothing uses it.
    Safe,
    /// At least one live consumer was positively observed.
    InUse,
    /// The evidence needed to prove nothing uses it was not available.
    Unknown,
}

impl Safety {
    /// The API's text.
    #[must_use]
    pub const fn as_str(self) -> &'static str {
        match self {
            Self::Safe => "safe",
            Self::InUse => "in-use",
            Self::Unknown => "unknown",
        }
    }
}

/// What kind of thing uses a resource (`ConsumerType`).
#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash)]
pub enum ConsumerType {
    /// A container observed attached to it, or mounting it.
    Container,
    /// A Swarm service that declares it, running or scaled to zero.
    Service,
    /// A configured Compose project that declares it, whose containers may all be stopped.
    ComposeProject,
}

impl ConsumerType {
    /// The API's text.
    #[must_use]
    pub const fn as_str(self) -> &'static str {
        match self {
            Self::Container => "container",
            Self::Service => "service",
            Self::ComposeProject => "compose-project",
        }
    }
}

/// One thing using a resource, by identity only (`Consumer`).
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Consumer {
    /// What kind of thing.
    pub consumer_type: ConsumerType,
    /// Its ID; a Compose project's is scoped by its agent.
    pub id: String,
    /// Its name.
    pub name: String,
}

/// The consumer answer for one resource (`Verdict`).
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Verdict {
    /// The answer.
    pub safe_to_remove: Safety,
    /// Every consumer positively observed; it may be incomplete when the answer is unknown, which
    /// is what unknown means.
    pub used_by: Vec<Consumer>,
    /// What evidence was missing; empty unless the answer is unknown. The console renders it and
    /// never re-derives it.
    pub unknown_reason: String,
}

/// [`Verdict`] plus the volume-only reclaim fields (`VolumeVerdict`).
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct VolumeVerdict {
    /// The consumer answer.
    pub verdict: Verdict,
    /// When a container was last seen mounting it, RFC 3339 UTC; empty when never.
    pub last_seen_used_at: String,
    /// `runhold.prune.protect`: never changes the answer, always disqualifies reclaim.
    pub protected: bool,
    /// The decided reclaim algorithm (`Projector::volume_verdict`).
    pub reclaim_candidate: bool,
}

/// A volume's identity (`VolumeKey`): the same name can exist independently on every node.
#[derive(Debug, Clone, PartialEq, Eq, Hash)]
pub struct VolumeKey {
    /// The volume's name.
    pub volume_name: String,
    /// The agent that reports it.
    pub agent_id: String,
}

/// One consistent answer for every resource, computed in a single pass (`Projection`), so one
/// page cannot mix answers from different states of the world.
#[derive(Debug, Clone, Default, PartialEq, Eq)]
pub struct Projection {
    /// By network ID.
    pub networks: HashMap<String, Verdict>,
    /// By volume identity.
    pub volumes: HashMap<VolumeKey, VolumeVerdict>,
    /// By config ID.
    pub configs: HashMap<String, Verdict>,
    /// By secret ID.
    pub secrets: HashMap<String, Verdict>,
}

/// The two live facts coverage needs and nothing persists (`SessionSource`): the hub. Both
/// answering none is the fail-closed direction.
pub trait SessionSource: Send + Sync {
    /// The agent's live session ID, `None` when it has no live session (`CurrentSessionID`, Go's
    /// `sessionsource.CurrentSessionSource`).
    fn current_session_id(&self, agent_id: &str) -> Option<String>;

    /// The agent holding confirmed cluster-wide authority, `None` when nobody does
    /// (`ClusterAuthorityAgentID`).
    fn cluster_authority_agent_id(&self) -> Option<String>;
}

impl SessionSource for crate::hub::Hub {
    fn current_session_id(&self, agent_id: &str) -> Option<String> {
        Self::current_session_id(self, agent_id)
    }

    fn cluster_authority_agent_id(&self) -> Option<String> {
        Self::cluster_authority_agent_id(self)
    }
}

/// Computes projections (`Projector`). It holds no mutable state, so one is shared by every
/// handler that asks.
#[derive(Clone)]
pub struct Projector {
    db: SqlitePool,
    sessions: Arc<dyn SessionSource>,
    /// `inventory.completeness_stale_after`: a report older than this is a statement about the
    /// past.
    stale_after: Duration,
    /// `resources.reclaim_candidate_after`.
    reclaim_after: Duration,
    clock: Arc<dyn Clock>,
}

impl std::fmt::Debug for Projector {
    fn fmt(&self, formatter: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        formatter
            .debug_struct("Projector")
            .field("stale_after", &self.stale_after)
            .field("reclaim_after", &self.reclaim_after)
            .finish_non_exhaustive()
    }
}

/// The part of any agent-reported set the usability clauses read (`reportedSet`): who said it,
/// on which connection, whether they got to the end of it, and when.
struct ReportedSet<'row> {
    agent_id: &'row str,
    session_id: &'row str,
    complete: bool,
    collected_at: &'row str,
}

impl Projector {
    /// A projector over `db`, fenced by `sessions`, with `stale_after` as its freshness window
    /// and `reclaim_after` as the reclaim threshold (`New`); both are validated positive at
    /// config load.
    #[must_use]
    pub fn new(
        db: SqlitePool,
        sessions: Arc<dyn SessionSource>,
        stale_after: Duration,
        reclaim_after: Duration,
        clock: Arc<dyn Clock>,
    ) -> Self {
        Self {
            db,
            sessions,
            stale_after,
            reclaim_after,
            clock,
        }
    }

    /// The consumer answer for every known resource (`Project`).
    ///
    /// # Errors
    ///
    /// [`LoadError`] when the rows cannot be read.
    pub async fn project(&self) -> Result<Projection, LoadError> {
        let snapshot = Snapshot::load(&self.db).await?;
        let now = self.clock.now();
        let coverage = self.evaluate_coverage(&snapshot, now);
        let used = ConsumerIndex::build(&snapshot);
        Ok(Projection {
            networks: network_verdicts(&snapshot, &coverage, &used),
            volumes: self.volume_verdicts(&snapshot, &coverage, &used, now),
            configs: object_verdicts(
                &snapshot.config_ids,
                &InventoryKind::Config,
                &coverage,
                &used.configs,
            ),
            secrets: object_verdicts(
                &snapshot.secret_ids,
                &InventoryKind::Secret,
                &coverage,
                &used.secrets,
            ),
        })
    }

    /// Whether one reported set is current evidence (`reportUsable`): a set the agent could not
    /// finish, a set from a replaced connection or none at all, a set from an agent that is not
    /// online, and a set older than the window (or dated in the future) are all statements about
    /// the past.
    fn report_usable(&self, report: &ReportedSet<'_>, agent_status: &str, now: Timestamp) -> bool {
        if !report.complete {
            return false;
        }
        if self.sessions.current_session_id(report.agent_id).as_deref() != Some(report.session_id) {
            return false;
        }
        if agent_status != AGENT_STATUS_ONLINE {
            return false;
        }
        let Ok(collected_at) = stamp::parse(report.collected_at) else {
            return false;
        };
        // A negative age is an agent clock running fast, which would otherwise keep its coverage
        // fresh forever; it never satisfies the window. A slow clock errs toward unknown.
        let age = now.duration_since(collected_at);
        if age.is_negative() {
            return false;
        }
        age < SignedDuration::try_from(self.stale_after).unwrap_or(SignedDuration::MAX)
    }

    /// Every known volume's answer with its reclaim fields (`volumeVerdicts`). A volume is
    /// node-scoped, so its coverage is its owning agent's alone: that agent's volume inventory (the
    /// volume still exists), its container inventory (what mounts it) and its Compose
    /// declarations.
    fn volume_verdicts(
        &self,
        snapshot: &Snapshot,
        coverage: &Coverage,
        used: &ConsumerIndex,
        now: Timestamp,
    ) -> HashMap<VolumeKey, VolumeVerdict> {
        snapshot
            .volumes
            .iter()
            .map(|volume| {
                let agent_id = volume.agent_id.as_deref().unwrap_or_default();
                let key = VolumeKey {
                    volume_name: volume.volume_name.clone(),
                    agent_id: agent_id.to_owned(),
                };
                let inventory = coverage.agent_kind_usable(agent_id, &InventoryKind::Volume)
                    && coverage.agent_kind_usable(agent_id, &InventoryKind::Container);
                let (compose_usable, compose_reason) = coverage.compose_usable(agent_id);
                let covered = inventory && compose_usable;
                // Named for what is actually missing: an operator told to check inventory
                // freshness when the gap is a declaration set is sent to the wrong place.
                let reason = if covered {
                    String::new()
                } else if !compose_usable {
                    compose_reason
                } else {
                    format!(
                        "the owning agent {} has no fresh, complete volume and container inventory",
                        quote(agent_id)
                    )
                };
                let verdict = self.volume_verdict(volume, used, &key, covered, reason, now);
                (key, verdict)
            })
            .collect()
    }

    /// The decided reclaim candidacy on top of the consumer answer (`volumeVerdict`). A volume is
    /// a candidate only when the answer is safe, it is not protected, Runhold has observed it for
    /// at least the threshold (so a volume found this morning is not reclaimable by lunchtime; a
    /// missing first sighting fails, fail-closed), and it has gone unused for at least as long.
    fn volume_verdict(
        &self,
        volume: &Volume,
        used: &ConsumerIndex,
        key: &VolumeKey,
        covered: bool,
        reason: String,
        now: Timestamp,
    ) -> VolumeVerdict {
        let protected = labels::decode_null_json_strict(volume.labels.as_deref())
            .is_some_and(|labels| labels::is_protected(&labels));
        let verdict = with_unresolved_declarations(
            verdict_for(
                used.volumes.get(key).cloned().unwrap_or_default(),
                covered,
                reason,
            ),
            used,
            &volume.scope,
            &key.agent_id,
            ResourceKind::Volume,
        );
        let reclaim_candidate = verdict.safe_to_remove == Safety::Safe
            && !protected
            && self.observed_long_enough(volume.first_seen_at.as_deref(), now)
            && self.unused_long_enough(volume.last_seen_used_at.as_deref(), now);
        VolumeVerdict {
            verdict,
            last_seen_used_at: volume.last_seen_used_at.clone().unwrap_or_default(),
            protected,
            reclaim_candidate,
        }
    }

    /// Whether Runhold has known the volume for at least the threshold (`observedLongEnough`); an
    /// absent or unparseable first sighting is not long enough.
    fn observed_long_enough(&self, first_seen_at: Option<&str>, now: Timestamp) -> bool {
        first_seen_at.is_some_and(|seen| self.at_least_threshold_ago(seen, now))
    }

    /// Whether the volume has gone unused for at least the threshold (`unusedLongEnough`): never
    /// seen in use qualifies, an unparseable stamp does not, since guessing it idle is the unsafe
    /// direction.
    fn unused_long_enough(&self, last_seen_used_at: Option<&str>, now: Timestamp) -> bool {
        last_seen_used_at.is_none_or(|used| self.at_least_threshold_ago(used, now))
    }

    fn at_least_threshold_ago(&self, stamp_text: &str, now: Timestamp) -> bool {
        stamp::parse(stamp_text).is_ok_and(|at| {
            now.duration_since(at)
                >= SignedDuration::try_from(self.reclaim_after).unwrap_or(SignedDuration::MAX)
        })
    }
}

/// Turns who was found and whether the evidence was covered into an answer, the only place that
/// mapping happens (`verdictFor`).
///
/// Coverage gates the verdict outright, positive evidence included: under failed coverage an
/// observed consumer is proof of nothing current (stopping an agent must flip an attached network
/// from in-use to unknown). The consumers are still listed then, as the operator's best context.
fn verdict_for(consumers: Vec<Consumer>, covered: bool, reason: String) -> Verdict {
    if !covered {
        return Verdict {
            safe_to_remove: Safety::Unknown,
            used_by: consumers,
            unknown_reason: reason,
        };
    }
    if consumers.is_empty() {
        return Verdict {
            safe_to_remove: Safety::Safe,
            used_by: Vec::new(),
            unknown_reason: String::new(),
        };
    }
    Verdict {
        safe_to_remove: Safety::InUse,
        used_by: consumers,
        unknown_reason: String::new(),
    }
}

/// Every known network's answer, scoped to the evidence each one needs (`networkVerdicts`): a
/// `local` network rests on its owning agent's inventory and Compose declarations; a `swarm` or
/// `global` one needs container evidence from every agent, the leader's service inventory for
/// the declared half, and every agent's declarations.
fn network_verdicts(
    snapshot: &Snapshot,
    coverage: &Coverage,
    used: &ConsumerIndex,
) -> HashMap<String, Verdict> {
    snapshot
        .networks
        .iter()
        .map(|network| {
            let (covered, reason) = network_coverage(network, coverage, snapshot);
            let verdict = verdict_for(
                used.networks
                    .get(&network.network_id)
                    .cloned()
                    .unwrap_or_default(),
                covered,
                reason,
            );
            let verdict = with_unresolved_declarations(
                verdict,
                used,
                &network.scope,
                network.agent_id.as_deref().unwrap_or_default(),
                ResourceKind::Network,
            );
            (network.network_id.clone(), verdict)
        })
        .collect()
}

/// The evidence one network's answer rests on (`networkCoverage`).
fn network_coverage(network: &Network, coverage: &Coverage, snapshot: &Snapshot) -> (bool, String) {
    if network.scope == DOCKER_LOCAL_SCOPE {
        let agent_id = network.agent_id.as_deref().unwrap_or_default();
        if !coverage.agent_kind_usable(agent_id, &InventoryKind::Network)
            || !coverage.agent_kind_usable(agent_id, &InventoryKind::Container)
        {
            return (
                false,
                format!(
                    "the owning agent {} has no fresh, complete network and container inventory",
                    quote(agent_id)
                ),
            );
        }
        // A local network is exactly what a Compose project creates on its own node.
        return coverage.compose_usable(agent_id);
    }
    if !coverage.live_attachments {
        return (false, coverage.live_reason.clone());
    }
    if !coverage.declared_covered(&InventoryKind::Service) {
        return (false, coverage.leader_reason(&InventoryKind::Service));
    }
    // Cluster-wide: any node's project could be the one declaring it.
    coverage.compose_fleet_usable(snapshot)
}

/// Degrades a `safe` answer to `unknown` when an unresolved Compose declaration could be about
/// this very resource (`withUnresolvedDeclarations`).
///
/// Narrow on purpose: an `external:` resource is never labeled by Compose, so a blanket penalty
/// would pin a whole node unknown. The one exclusion is a resource something already uses, which
/// the guard reads off the verdict; Compose labels are deliberately not a second one, since a
/// leftover another project adopts through `external:` carries its old project's labels.
fn with_unresolved_declarations(
    verdict: Verdict,
    used: &ConsumerIndex,
    scope: &str,
    agent_id: &str,
    kind: ResourceKind,
) -> Verdict {
    if verdict.safe_to_remove != Safety::Safe {
        return verdict;
    }
    // A swarm-scoped network can be adopted by a project on any node.
    let reason = if kind == ResourceKind::Network && scope != DOCKER_LOCAL_SCOPE {
        used.unmatched_anywhere(kind)
    } else {
        used.unmatched_for(agent_id, kind)
    };
    match reason {
        Some(reason) => Verdict {
            safe_to_remove: Safety::Unknown,
            used_by: verdict.used_by,
            unknown_reason: reason.to_owned(),
        },
        None => verdict,
    }
}

/// The answers for configs and secrets, whose only consumers are Swarm service references
/// (`objectVerdicts`): both halves come from the leader, the service inventory that references
/// the object and the object's own inventory, without which the row cannot be trusted to exist.
fn object_verdicts(
    ids: &[String],
    kind: &InventoryKind,
    coverage: &Coverage,
    used: &HashMap<String, Vec<Consumer>>,
) -> HashMap<String, Verdict> {
    let covered =
        coverage.declared_covered(&InventoryKind::Service) && coverage.declared_covered(kind);
    let mut reason = coverage.leader_reason(&InventoryKind::Service);
    if reason.is_empty() {
        reason = coverage.leader_reason(kind);
    }
    ids.iter()
        .map(|id| {
            let consumers = used.get(id).cloned().unwrap_or_default();
            (id.clone(), verdict_for(consumers, covered, reason.clone()))
        })
        .collect()
}

/// Go's `%q` of an agent ID in a reason.
fn quote(text: &str) -> String {
    runhold_protocol::go_text::quote(text)
}
