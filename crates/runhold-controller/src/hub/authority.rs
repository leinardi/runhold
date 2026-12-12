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

//! Cluster-wide authority (`authority.go`): which session's swarm-scoped facts (services,
//! configs, secrets, swarm-scoped networks and node membership) may be written and pruned.
//!
//! Only the confirmed Swarm leader is trusted: a session claiming leadership becomes the holder,
//! and its claim is confirmed once it has made [`CONFIRM_THRESHOLD`] consecutive claims. A
//! holder may upsert from its first claim (Raft elects only a caught-up leader) but may prune
//! only once confirmed, since one list could come from a store that has not caught up. A claim
//! from another session displaces the holder, fences it for good and closes its socket, so its
//! next appearance is a new session that starts from nothing. A fence is lifted only by that
//! session's own non-leader report or by its end, never by another session leaving: whoever
//! displaced it going away says nothing about whether it may be trusted again.
//!
//! One decision covers a whole envelope, and nothing else decides until everything it allows
//! has been applied: deciding per kind would let one full snapshot confirm itself, and letting
//! another claim in between would let this envelope prune under authority already revoked.

use std::collections::HashSet;
use std::sync::{Arc, Mutex};

use runhold_protocol::wire::InventoryKind;

use super::inventory::{InventoryError, Snapshot};
use super::session::Session;
use super::{Hub, lock};
use crate::db::repo::{configs, networks, nodes, secrets, services, tasks};

#[cfg(test)]
mod tests;

/// How many consecutive cluster-wide claims the same session must make before its prunes are
/// trusted (`clusterAuthorityConfirmThreshold`).
pub const CONFIRM_THRESHOLD: u32 = 2;

/// The cluster-wide authority state (`clusterAuthorityMu` and the fields it guards).
#[derive(Debug, Default)]
pub(crate) struct State {
    /// Held from a decision until everything it allows has been applied.
    apply: tokio::sync::Mutex<()>,
    /// The holder, its streak and the fenced sessions; held only for a decision or a read.
    claim: Mutex<Claim>,
    /// The unfinished tasks the last confirmed leader task list omitted, whichever session sent
    /// it: confirmed lists follow one another in time, even across a change of leader. Written
    /// only under `apply`. Lost on a restart, which only delays a removal by one list.
    missing_tasks: Mutex<HashSet<String>>,
}

#[derive(Debug, Default)]
struct Claim {
    /// The session accumulating or holding authority (`clusterAuthorityAgent`): a session, never
    /// an agent ID, so a reconnect never inherits its predecessor's streak.
    holder: Option<Arc<Session>>,
    /// Its consecutive leader claims (`clusterAuthorityStreak`).
    streak: u32,
    /// The sessions displaced by a competing claim, by their controller-assigned ID
    /// (`clusterAuthorityFenced`): unique per connection, as Go's session pointer was.
    fenced: HashSet<String>,
}

/// What one decision allows.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
struct Decision {
    upsert: bool,
    prune: bool,
}

/// Whether an envelope reaches the decision at all, and whether its network list may prune
/// swarm-scoped networks (`clusterWideKindsStep`'s two flags).
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub(super) struct Scope {
    decide: bool,
    network: bool,
}

impl Claim {
    /// One claim from `session` (`decideClusterWideAuthorityLocked`).
    fn decide(&mut self, session: &Arc<Session>, is_leader: bool) -> Decision {
        let denied = Decision {
            upsert: false,
            prune: false,
        };
        let holds = self
            .holder
            .as_ref()
            .is_some_and(|holder| Arc::ptr_eq(holder, session));
        if !is_leader {
            // A session's own demotion lifts its own fence, never anyone else's.
            self.fenced.remove(session.session_id());
            if holds {
                self.holder = None;
                self.streak = 0;
            }
            return denied;
        }
        if self.fenced.contains(session.session_id()) {
            return denied;
        }
        if !holds {
            // The displaced holder is fenced and closed at once, so it comes back only as a new
            // session re-establishing leadership from scratch.
            if let Some(displaced) = self.holder.take() {
                self.fenced.insert(displaced.session_id().to_owned());
                displaced.close_now();
            }
            self.holder = Some(Arc::clone(session));
            self.streak = 0;
        }
        self.streak += 1;
        Decision {
            upsert: true,
            prune: self.streak >= CONFIRM_THRESHOLD,
        }
    }
}

impl Hub {
    /// The agent whose session holds confirmed cluster-wide authority (`ClusterAuthorityAgentID`),
    /// `None` when nobody does: nobody claims leadership, the holder left, or its claim is not
    /// confirmed yet. Live hub state by design: a stored copy could disagree with the decision
    /// the writes acted on, and "none" fails a coverage clause, the fail-closed direction.
    #[must_use]
    pub fn cluster_authority_agent_id(&self) -> Option<String> {
        let claim = lock(&self.inner.authority.claim);
        claim
            .holder
            .as_ref()
            .filter(|_| claim.streak >= CONFIRM_THRESHOLD)
            .map(|holder| holder.agent_id().to_owned())
    }

    /// The agent whose connected session claims Swarm leadership, confirmed or not
    /// (`ClusterLeaderClaimAgentID`), `None` when no session does. Good enough to route a read;
    /// never a destructive action or a coverage decision, which use
    /// [`Self::cluster_authority_agent_id`]. The claimant is never fenced, has made at least one
    /// claim, and is cleared by its own non-leader report and by its end.
    #[must_use]
    pub fn cluster_leader_claim_agent_id(&self) -> Option<String> {
        lock(&self.inner.authority.claim)
            .holder
            .as_ref()
            .map(|holder| holder.agent_id().to_owned())
    }

    /// Clears cluster-wide authority when `session` holds or accumulates it, and forgets its own
    /// fence (`revokeClusterWideAuthorityIfHeldBy`): called from the session's teardown, so the
    /// holder never names a session no longer registered. Every other fence stays: this session
    /// leaving says nothing about whether the one it displaced may be trusted again.
    pub(crate) fn revoke_cluster_wide_authority_if_held_by(&self, session: &Arc<Session>) {
        let mut claim = lock(&self.inner.authority.claim);
        if claim
            .holder
            .as_ref()
            .is_some_and(|holder| Arc::ptr_eq(holder, session))
        {
            claim.holder = None;
            claim.streak = 0;
        }
        claim.fenced.remove(session.session_id());
    }

    /// Which part of the decision `snapshot` reaches (`clusterWideKindsStep`).
    ///
    /// Any cluster-wide records decide, declared or not: a sender omitting a kind from its
    /// declared kinds must not get its records upserted past the gate. A complete, declared
    /// network list decides too, a swarm-scoped network being one cluster-wide object only the
    /// confirmed leader's list can say is gone; a worker's list reaches the decision as a
    /// non-leader, which changes nothing. Every agent samples its leadership around a network-only
    /// list, so that answer counts on its own. A complete, declared task list decides for the same
    /// reason: only the confirmed leader's says a task is gone, whatever kinds come with it.
    pub(super) fn cluster_wide_authority_scope(snapshot: &Snapshot) -> Scope {
        let payload = &snapshot.payload;
        let carries = |records: Option<usize>| records.is_some_and(|count| count > 0);
        let any_cluster_wide_kind = snapshot.declares(&InventoryKind::Service)
            || snapshot.declares(&InventoryKind::Config)
            || snapshot.declares(&InventoryKind::Secret)
            || carries(payload.services.as_ref().map(Vec::len))
            || carries(payload.configs.as_ref().map(Vec::len))
            || carries(payload.secrets.as_ref().map(Vec::len));
        let network = snapshot.prunes(&InventoryKind::Network);
        let task = snapshot.prunes(&InventoryKind::Task);
        Scope {
            decide: any_cluster_wide_kind || network || task,
            network,
        }
    }

    /// Applies the envelope's services, configs and secrets, prunes vanished tasks and
    /// swarm-scoped networks and applies node membership, all under one decision held for the whole step
    /// (`runClusterWideKindsStep`). Returns the service IDs stored afterwards, read back rather
    /// than taken from the payload, for the task step's foreign-key scrub: a rejected service
    /// record is not known.
    ///
    /// A kind's records are upserted whether or not the kind is declared, as every other kind's
    /// are; only its prune needs the kind declared and complete.
    pub(super) async fn apply_cluster_wide_kinds(
        &self,
        session: &Arc<Session>,
        snapshot: &Snapshot,
        scope: Scope,
    ) -> Result<HashSet<String>, InventoryError> {
        let payload = &snapshot.payload;
        let agent_id = session.agent_id();
        let mut decision = Decision {
            upsert: true,
            prune: false,
        };
        let _applying = if scope.decide {
            let guard = self.inner.authority.apply.lock().await;
            decision = lock(&self.inner.authority.claim).decide(session, payload.is_leader);
            Some(guard)
        } else {
            None
        };

        let mut ids = Vec::new();
        if decision.upsert {
            for record in payload.services.iter().flatten() {
                self.upsert_service(agent_id, record).await?;
                ids.push(record.service_id.clone());
            }
        }
        if decision.prune && snapshot.prunes(&InventoryKind::Service) {
            services::prune_services_not_in(self.db(), &ids)
                .await
                .map_err(InventoryError::db("prune services"))?;
        }

        let store = self.store();
        let mut ids = Vec::new();
        if decision.upsert {
            for record in payload.configs.iter().flatten() {
                store.upsert_config(agent_id, record).await?;
                ids.push(record.config_id.clone());
            }
        }
        if decision.prune && snapshot.prunes(&InventoryKind::Config) {
            configs::prune_configs_not_in(self.db(), &ids)
                .await
                .map_err(InventoryError::db("prune configs"))?;
        }

        let mut ids = Vec::new();
        if decision.upsert {
            for record in payload.secrets.iter().flatten() {
                store.upsert_secret(agent_id, record).await?;
                ids.push(record.secret_id.clone());
            }
        }
        if decision.prune && snapshot.prunes(&InventoryKind::Secret) {
            secrets::prune_secrets_not_in(self.db(), &ids)
                .await
                .map_err(InventoryError::db("prune secrets"))?;
        }

        if decision.prune && snapshot.prunes(&InventoryKind::Task) {
            self.prune_vanished_tasks(snapshot).await?;
        }

        if decision.prune && scope.network {
            self.prune_swarm_networks(snapshot).await?;
        }
        if decision.prune && snapshot.prunes(&InventoryKind::Node) {
            self.apply_node_membership(snapshot).await?;
        }

        let known = services::list_services(self.db())
            .await
            .map_err(InventoryError::db("list services for task FK scrub"))?
            .into_iter()
            .map(|service| service.service_id)
            .collect();
        Ok(known)
    }

    /// Removes every unfinished task the confirmed leader's complete task list omits for the
    /// second list in a row: a manager lists every task in the cluster, so only the leader's list
    /// can say one is gone. It runs before the envelope's own task upserts, so a task this list
    /// holds has its tombstone lifted before its write; the keep list is the payload's.
    async fn prune_vanished_tasks(&self, snapshot: &Snapshot) -> Result<(), InventoryError> {
        let keep: Vec<String> = snapshot
            .payload
            .tasks
            .iter()
            .flatten()
            .map(|record| record.task_id.clone())
            .collect();
        let missing_before = lock(&self.inner.authority.missing_tasks).clone();
        let outcome = tasks::prune_unfinished_tasks_not_in(self.db(), &keep, &missing_before)
            .await
            .map_err(InventoryError::db("prune vanished tasks"))?;
        if !outcome.removed.is_empty() {
            tracing::info!(
                pruned = outcome.removed.len(),
                "removed unfinished tasks Swarm no longer lists"
            );
        }
        *lock(&self.inner.authority.missing_tasks) = outcome.missing;
        Ok(())
    }

    /// Removes and tombstones every swarm-scoped network the confirmed leader's complete list
    /// omits (`pruneSwarmNetworksIfLeaderConfirmed`): a manager lists every swarm-scoped network
    /// in the cluster, which makes the leader's list, and no other, a complete answer. It runs
    /// before the envelope's own network upserts; the keep list is the payload's, so the order
    /// does not matter.
    async fn prune_swarm_networks(&self, snapshot: &Snapshot) -> Result<(), InventoryError> {
        let keep: Vec<String> = snapshot
            .payload
            .networks
            .iter()
            .flatten()
            .map(|record| record.network_id.clone())
            .collect();
        networks::prune_swarm_networks_not_in(self.db(), &keep)
            .await
            .map_err(InventoryError::db("prune swarm networks"))
    }

    /// Records node membership as a state under the confirmed leader's complete node list
    /// (`applyNodeMembershipIfLeaderConfirmed`). A worker never declares the node kind, and a
    /// leader's network-only list carries no node list, so only a manager's full snapshot
    /// reaches it. The per-node upsert stays unconditional, in the node step.
    async fn apply_node_membership(&self, snapshot: &Snapshot) -> Result<(), InventoryError> {
        let present: Vec<String> = snapshot
            .payload
            .nodes
            .iter()
            .flatten()
            .map(|record| record.node_id.clone())
            .collect();
        nodes::apply_node_membership(self.db(), &present, self.clock().now())
            .await
            .map_err(InventoryError::db("apply node membership"))
    }
}
