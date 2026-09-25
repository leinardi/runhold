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

package hub

import (
	"context"
	"fmt"
	"time"

	"github.com/leinardi/runhold/internal/transport/wire"
)

// clusterAuthorityConfirmThreshold is the number of consecutive cluster-wide snapshots the same
// session must report before its absence-based prune decisions are trusted — see
// decideClusterWideAuthorityLocked.
const clusterAuthorityConfirmThreshold = 2

// ClusterAuthorityAgentID returns the agent ID of the session that currently holds confirmed
// cluster-wide authority (services/configs/secrets and swarm-scoped networks, and therefore node
// membership), and false when no session holds it — nobody has claimed leadership, the holder
// disconnected, or its claim is not yet confirmed past clusterAuthorityConfirmThreshold.
//
// It is the read side of the coverage algorithm's Step 2 for leader-only evidence. Like
// CurrentSessionID this is live hub state by design: leadership is re-decided per snapshot from
// session state, and a persisted copy would be a second answer that can disagree with the one the
// write path actually acted on. "No holder" fails the corresponding coverage clause, which is the
// fail-closed direction.
func (hub *Hub) ClusterAuthorityAgentID() (string, bool) {
	hub.clusterAuthorityMu.Lock()
	defer hub.clusterAuthorityMu.Unlock()

	if hub.clusterAuthorityAgent == nil ||
		hub.clusterAuthorityStreak < clusterAuthorityConfirmThreshold {
		return "", false
	}

	return hub.clusterAuthorityAgent.agentID, true
}

// ClusterLeaderClaimAgentID returns the agent ID of the connected session currently claiming Swarm
// leadership — the cluster-authority holder, confirmed or not — and false when no session holds
// the claim.
//
// Good enough for a read, never for a destructive action or a coverage decision: the claim is
// self-reported and, until clusterAuthorityConfirmThreshold, unconfirmed. A read aimed at a stale
// claim costs an error from that node; a removal aimed at one could act on a cluster the controller
// has not verified. Those use ClusterAuthorityAgentID.
//
// A non-nil holder is still a meaningful claim, not an arbitrary session:
//   - it can never be fenced: decideClusterWideAuthorityLocked returns early for a fenced session,
//     and replaces a displaced holder with its successor in the same critical section;
//   - its streak is at least 1, so it has sent at least one cluster-wide snapshot claiming leadership;
//   - it is cleared on a non-leader claim and on disconnect (revokeClusterWideAuthorityIfHeldBy).
func (hub *Hub) ClusterLeaderClaimAgentID() (string, bool) {
	hub.clusterAuthorityMu.Lock()
	defer hub.clusterAuthorityMu.Unlock()

	if hub.clusterAuthorityAgent == nil {
		return "", false
	}

	return hub.clusterAuthorityAgent.agentID, true
}

// revokeClusterWideAuthorityIfHeldBy clears cluster-wide authority if sess is the session
// currently holding or accumulating it. Called from a disconnecting session's own teardown
// (becomeOfflineIfCurrent) — sess's pointer identity already stops it from ever presenting a new
// claim once its connection is gone (a reconnect is always a distinct *session, so
// decideClusterWideAuthorityLocked would reset on its first claim regardless), but this makes the
// revocation immediate and explicit rather than merely inert, and keeps clusterAuthorityAgent from
// referencing a session no longer tracked in hub.sessions.
func (hub *Hub) revokeClusterWideAuthorityIfHeldBy(sess *session) {
	hub.clusterAuthorityMu.Lock()
	defer hub.clusterAuthorityMu.Unlock()

	if hub.clusterAuthorityAgent == sess {
		hub.clusterAuthorityAgent = nil
		hub.clusterAuthorityStreak = 0
	}

	// sess's own fence entry (if any) is safe to forget once its connection is gone for good: a
	// dead *session can never present another claim, fenced or not. This is NOT a general
	// amnesty for every other fenced session — see decideClusterWideAuthorityLocked's doc for why
	// a batch release here would reopen the exact race this whole mechanism exists to close (this
	// session disconnecting from the controller says nothing about whether it is still the real
	// Swarm leader out there; a merely-blipped connection must not hand authority back to
	// whichever session it had displaced).
	delete(hub.clusterAuthorityFenced, sess)
}

// decideClusterWideAuthorityLocked implements the cluster-wide authority state machine for one
// snapshot carrying cluster-wide data (services/configs/secrets, or a complete network list, whose
// swarm-scoped half is cluster-wide) reported by sess with the given self-reported isLeader flag —
// see clusterAuthorityAgent/Streak/Fenced for the rules this enforces. Must be called with
// clusterAuthorityMu held, and the caller must keep holding it for as long as it acts on the
// returned decision (see clusterWideKindsStep): releasing it in between would
// let a concurrent claim from another session invalidate a decision that has already been, or is
// about to be, applied to the database.
func (hub *Hub) decideClusterWideAuthorityLocked(
	sess *session,
	isLeader bool,
) (canUpsert, canPrune bool) {
	if !isLeader {
		// An explicit demotion acknowledgment lifts sess's own fence — this is one of the two
		// ways a fenced session can ever become eligible again (the other is reconnecting; see
		// clusterAuthorityFenced). It is scoped to sess alone: a departure must never release
		// anyone else's fence, since a session's own connection dropping or self-demoting says
		// nothing about whether whoever it had displaced is safe to trust again (see the field
		// doc for the race this would otherwise reopen).
		delete(hub.clusterAuthorityFenced, sess)

		if hub.clusterAuthorityAgent == sess {
			hub.clusterAuthorityAgent = nil
			hub.clusterAuthorityStreak = 0
		}

		return false, false
	}

	if hub.clusterAuthorityFenced[sess] {
		return false, false
	}

	if sess != hub.clusterAuthorityAgent {
		// Displacing a session that was still actively claiming authority fences it PERMANENTLY
		// (until its own explicit demotion or a reconnect — never merely by a competing claimant
		// going away, see the field doc) and forces it to reconnect immediately: closing its
		// connection here, rather than waiting for it to notice on its own, guarantees its next
		// appearance is a genuinely new *session that re-establishes leadership from scratch
		// (the agent's own isSwarmLeader() re-check runs again on that new connection) instead of
		// depending on some other event to ever release it — see clusterAuthorityFenced.
		if hub.clusterAuthorityAgent != nil {
			hub.clusterAuthorityFenced[hub.clusterAuthorityAgent] = true

			if hub.clusterAuthorityAgent.conn != nil {
				_ = hub.clusterAuthorityAgent.conn.CloseNow()
			}
		}

		hub.clusterAuthorityAgent = sess
		hub.clusterAuthorityStreak = 0
	}

	hub.clusterAuthorityStreak++

	return true, hub.clusterAuthorityStreak >= clusterAuthorityConfirmThreshold
}

// applyClusterWideKind upserts (if canUpsert) and prunes (if canPrune && kindPresent) one
// cluster-wide kind, given an authority decision already made by the caller — see
// clusterWideKindsStep, which is the only caller and holds clusterAuthorityMu across all three
// kinds' calls to this. kindPresent mirrors inventorystore.UpsertAndPrune's contract for every other kind: it
// gates only pruning, never the upsert — a snapshot that carries items for a kind it didn't
// declare itself authoritative for still upserts them unconditionally (matching
// containers/networks/volumes), it just never prunes on their account.
func applyClusterWideKind[T any](
	ctx context.Context,
	agentID string,
	canUpsert, canPrune, kindPresent bool,
	items []T,
	idFn func(*T) string,
	upsert func(context.Context, string, *T) error,
	prune func(context.Context, []string) error,
	kindName string,
) error {
	applyItems := items
	if !canUpsert {
		applyItems = nil
	}

	ids := make([]string, 0, len(applyItems))

	for idx := range applyItems {
		err := upsert(ctx, agentID, &applyItems[idx])
		if err != nil {
			return err
		}

		ids = append(ids, idFn(&applyItems[idx]))
	}

	if canPrune && kindPresent {
		err := prune(ctx, ids)
		if err != nil {
			return fmt.Errorf("prune %s: %w", kindName, err)
		}
	}

	return nil
}

// clusterWideKindsStep builds the single snapshotStep that applies every cluster-wide kind
// (services, configs, secrets) this envelope carries, and prunes swarm-scoped networks when it
// carries a complete network list. Authority is decided exactly ONCE for the whole envelope — not
// once per kind — and clusterAuthorityMu is held across applying that one decision to every kind
// and to the network prune, not just across the decision itself. Both of these fix a real bug
// found in an earlier version of this design: deciding (and thus advancing the confirm streak)
// separately per kind meant a single full snapshot carrying all three kinds could reach
// clusterAuthorityConfirmThreshold by its second kind and start pruning within its own first-ever
// message; and releasing the lock between kinds let a genuinely different agent's snapshot
// interleave its own claim mid-envelope, reclaim authority, and have this envelope's later kinds
// prune under credentials that had already been revoked by the time they ran.
//
// A complete network list takes part in that one decision exactly as a cluster-wide kind does, even
// when it is all the envelope carries: a swarm-scoped network is one cluster-wide object that only
// the confirmed leader's list can say is gone, and every envelope that could prune one moves the
// streak, so an IsLeader=false list clears a holder it came from rather than slipping past. A
// worker's snapshot therefore reaches the decision too, always as a non-leader, which changes
// nothing: a worker never holds authority and is never fenced. The one exception is a network-only
// list from an agent that does not report leadership on it (reportsNetworkLeadership), whose
// IsLeader=false is an unset field rather than an answer. The prune itself runs here, under
// the lock, and before the envelope's own network upserts in the networks step; that order is
// harmless, since the keep list is the payload's own network IDs rather than anything read back.
//
// knownServiceIDs (pre-allocated by the caller, empty) is filled in-place with the service IDs
// actually persisted after this step — read back from the database, not from payload.Services —
// for the tasks step that follows to scrub FK references against. A non-leader's or a
// not-yet-confirmed candidate's service records are rejected (never upserted), so treating them
// as "known" would let a task referencing one violate the FK and abort the rest of this
// snapshot's processing.
func (hub *Hub) clusterWideKindsStep(
	payload *wire.InventorySnapshotPayload,
	kinds map[wire.InventoryKind]bool,
	sess *session,
	knownServiceIDs map[string]bool,
) snapshotStep {
	// Authority must be decided whenever this envelope carries ANY cluster-wide data, not only
	// when Kinds happens to declare it: a real agent always sets Kinds to match what it
	// populates (collector.go), so Kinds omitting a kind that nonetheless carries records is
	// either a bug or an attempt to bypass leader gating outright — a non-leader could otherwise
	// smuggle service/config/secret upserts simply by never declaring the kind, since the
	// decision would be skipped and canUpsert would default open below. Checking the slices
	// themselves closes that regardless of what Kinds says.
	anyClusterWideKind := kinds[wire.KindService] || kinds[wire.KindConfig] ||
		kinds[wire.KindSecret] ||
		len(payload.Services) > 0 || len(payload.Configs) > 0 || len(payload.Secrets) > 0

	// Only a complete, declared network list can prune, so only that one needs the decision: a
	// network upsert is last-writer-wins by design and needs no authority at all. The list's
	// IsLeader must also be a real answer: it is in a snapshot that carries cluster-wide kinds,
	// whose leadership samples have always bracketed the network list, and in a network-only list
	// only from an agent that says it samples there too (see reportsNetworkLeadership).
	networkAuthority := kinds[wire.KindNetwork] && kindComplete(payload, wire.KindNetwork) &&
		(anyClusterWideKind || reportsNetworkLeadership(sess))

	return func(ctx context.Context, agentID string) error {
		return hub.runClusterWideKindsStep(
			ctx,
			agentID,
			payload,
			kinds,
			sess,
			knownServiceIDs,
			anyClusterWideKind || networkAuthority,
			networkAuthority,
		)
	}
}

// reportsNetworkLeadership reports whether sess's agent sets IsLeader on a network-only list. An
// agent below wire.ProtocolVersionNetworkLeaderClaim, or one that has not said hello yet, sends
// every such list as IsLeader=false whatever its node's role; letting that list decide would read a
// field it never filled in as a demotion. Its network-only lists therefore stay out of the decision
// entirely, as every network list was before swarm-scoped networks were pruned here: they upsert,
// and prune only local networks.
func reportsNetworkLeadership(sess *session) bool {
	return sess.helloSeen.Load() &&
		sess.protocolVersion.Load() >= wire.ProtocolVersionNetworkLeaderClaim
}

// runClusterWideKindsStep is clusterWideKindsStep's returned snapshotStep body, split out to keep
// clusterWideKindsStep's own cyclomatic complexity down — see its doc for the authority-decision
// and known-service-ID contract this implements.
func (hub *Hub) runClusterWideKindsStep(
	ctx context.Context,
	agentID string,
	payload *wire.InventorySnapshotPayload,
	kinds map[wire.InventoryKind]bool,
	sess *session,
	knownServiceIDs map[string]bool,
	decideAuthority, networkAuthority bool,
) error {
	canUpsert, canPrune := true, false

	if decideAuthority {
		hub.clusterAuthorityMu.Lock()
		defer hub.clusterAuthorityMu.Unlock()

		canUpsert, canPrune = hub.decideClusterWideAuthorityLocked(sess, payload.IsLeader)
	}

	err := applyClusterWideKind(
		ctx,
		agentID,
		canUpsert,
		canPrune,
		kinds[wire.KindService] && kindComplete(payload, wire.KindService),
		payload.Services,
		func(rec *wire.ServiceRecord) string { return rec.ServiceID },
		hub.upsertService,
		hub.queries.PruneServicesNotIn,
		"services",
	)
	if err != nil {
		return err
	}

	err = applyClusterWideKind(
		ctx,
		agentID,
		canUpsert,
		canPrune,
		kinds[wire.KindConfig] && kindComplete(payload, wire.KindConfig),
		payload.Configs,
		func(rec *wire.ConfigRecord) string { return rec.ConfigID },
		hub.store.UpsertConfig,
		hub.queries.PruneConfigsNotIn,
		"configs",
	)
	if err != nil {
		return err
	}

	err = applyClusterWideKind(
		ctx,
		agentID,
		canUpsert,
		canPrune,
		kinds[wire.KindSecret] && kindComplete(payload, wire.KindSecret),
		payload.Secrets,
		func(rec *wire.SecretRecord) string { return rec.SecretID },
		hub.store.UpsertSecret,
		hub.queries.PruneSecretsNotIn,
		"secrets",
	)
	if err != nil {
		return err
	}

	err = hub.pruneSwarmNetworksIfLeaderConfirmed(ctx, canPrune && networkAuthority, payload)
	if err != nil {
		return err
	}

	err = hub.applyNodeMembershipIfLeaderConfirmed(ctx, canPrune, kinds, payload)
	if err != nil {
		return err
	}

	services, err := hub.queries.ListServices(ctx)
	if err != nil {
		return fmt.Errorf("list services for task FK scrub: %w", err)
	}

	for idx := range services {
		knownServiceIDs[services[idx].ServiceID] = true
	}

	return nil
}

// pruneSwarmNetworksIfLeaderConfirmed removes every swarm-scoped network the envelope's complete
// network list omits, when confirmed — the leader-confirmed canPrune for an envelope whose network
// list is complete (see clusterWideKindsStep). A manager lists every swarm-scoped network in the
// cluster whether or not a task of its own uses one, which is what makes the leader's list, and
// no other, a complete answer.
func (hub *Hub) pruneSwarmNetworksIfLeaderConfirmed(
	ctx context.Context,
	confirmed bool,
	payload *wire.InventorySnapshotPayload,
) error {
	if !confirmed {
		return nil
	}

	keep := make([]string, 0, len(payload.Networks))
	for idx := range payload.Networks {
		keep = append(keep, payload.Networks[idx].NetworkID)
	}

	err := hub.queries.PruneSwarmNetworksNotIn(ctx, keep)
	if err != nil {
		return fmt.Errorf("prune swarm networks: %w", err)
	}

	return nil
}

// applyNodeMembershipIfLeaderConfirmed marks node membership (removed_at) as a state, under the
// same confirmed-leader gate (canPrune) as services/configs/secrets — never merely per-node
// upserted (that stays unconditional, last-writer-wins, in the node-upsert step above). It is
// gated on the envelope's own complete node list too, and that is what keeps it out of reach of
// every envelope but a manager's full snapshot: a worker never declares KindNode (it has no node
// list; see the collector's buildFullSnapshot), so its snapshot — which does reach the authority
// decision now, for its network list, always as a non-leader — can never apply membership, and
// neither can a leader's network-only list, whose canPrune is otherwise genuine. "Workers must not
// claim node-list authority" per docs/features/data-model.md "Inventory completeness" holds
// without a separate check.
func (hub *Hub) applyNodeMembershipIfLeaderConfirmed(
	ctx context.Context,
	canPrune bool,
	kinds map[wire.InventoryKind]bool,
	payload *wire.InventorySnapshotPayload,
) error {
	if !canPrune || !kinds[wire.KindNode] || !kindComplete(payload, wire.KindNode) {
		return nil
	}

	present := make([]string, 0, len(payload.Nodes))
	for idx := range payload.Nodes {
		present = append(present, payload.Nodes[idx].NodeID)
	}

	err := hub.queries.ApplyNodeMembership(ctx, present, time.Now())
	if err != nil {
		return fmt.Errorf("apply node membership: %w", err)
	}

	return nil
}
