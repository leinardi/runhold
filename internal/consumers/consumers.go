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

// Package consumers answers, for every network, volume, config and secret Runhold knows about,
// "what is using this, and is it safe to remove?".
//
// It is the read side of the per-evidence-source completeness model specified in
// docs/features/data-model.md ("Inventory completeness" and "Coverage evaluation algorithm"). That
// specification is normative: this package implements it and does not redefine it.
//
// The invariant everything here serves: stale, incomplete, offline, or degraded inventory reports
// unknown. Never safe.
package consumers

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/labels"
	"github.com/leinardi/runhold/internal/transport/wire"
)

// Safety is a resource's removal-safety answer as far as *consumers* are concerned. Whether the
// resource is removable at all is a separate question (driver, scope, predefined objects) that
// Phase 3 owns — one enum cannot say both without lying.
type Safety string

const (
	// SafetySafe means the evidence needed to answer was covered, and nothing is using this.
	SafetySafe Safety = "safe"
	// SafetyInUse means at least one live consumer was positively observed.
	SafetyInUse Safety = "in-use"
	// SafetyUnknown means the evidence needed to prove nothing is using this was not available.
	SafetyUnknown Safety = "unknown"
)

// ConsumerType distinguishes the heterogeneous things that can use a resource.
type ConsumerType string

const (
	// ConsumerContainer is a container observed attached to, or mounting, the resource.
	ConsumerContainer ConsumerType = "container"
	// ConsumerService is a Swarm service that declares the resource. Declared, not observed:
	// a service scaled to zero still holds its configs and secrets, and removing them would
	// break it the moment it scales up.
	ConsumerService ConsumerType = "service"
	// ConsumerComposeProject is a configured Compose project that declares the resource. Declared
	// like a service's, and for the same reason: a project whose containers are all stopped still
	// declares its network and its volume, and removing either would break the project the moment
	// it comes back up. Project-level rather than per service, because establishing which service
	// uses what would mean rendering the full config -- which resolves environment values and
	// secrets Runhold has no business reading.
	ConsumerComposeProject ConsumerType = "compose-project"
)

// Consumer is one thing using a resource, by identity only.
type Consumer struct {
	Type ConsumerType
	ID   string
	Name string
}

// Verdict is the consumer answer for one resource.
type Verdict struct {
	SafeToRemove Safety
	// UsedBy is every consumer positively observed. Non-empty implies SafetyInUse. It may be
	// incomplete when SafeToRemove is SafetyUnknown — that is what unknown means.
	UsedBy []Consumer
	// UnknownReason explains what evidence was missing. Empty unless SafeToRemove is
	// SafetyUnknown. The UI renders this; it never re-derives it.
	UnknownReason string
}

// VolumeVerdict is Verdict plus the volume-only reclaim fields.
type VolumeVerdict struct {
	Verdict

	// LastSeenUsedAt is the most recent time a container was observed mounting this volume,
	// RFC 3339 UTC; empty when never observed in use.
	LastSeenUsedAt string
	// Protected reports the runhold.prune.protect label. It never changes SafeToRemove — a
	// protected volume can still be genuinely unused — but it always disqualifies reclaim
	// candidacy.
	Protected bool
	// ReclaimCandidate is the decided algorithm; see Projector.volumeVerdict.
	ReclaimCandidate bool
}

// VolumeKey identifies a volume. A bare name is ambiguous: volume identity is
// (volume_name, agent_id), since the same name can exist independently on every node.
type VolumeKey struct {
	VolumeName string
	AgentID    string
}

// Projection is one consistent answer for every resource, computed in a single pass. Callers take
// a whole projection rather than asking per resource so that one page render cannot mix answers
// derived from different states of the world.
type Projection struct {
	Networks map[string]Verdict
	Volumes  map[VolumeKey]VolumeVerdict
	Configs  map[string]Verdict
	Secrets  map[string]Verdict
}

// SessionSource supplies the two facts the coverage algorithm needs that are deliberately not
// persisted — see docs/features/data-model.md's "Coverage evaluation algorithm". Satisfied by
// *transport/hub.Hub.
//
// A consumer of this package therefore needs a hub handle, not only a *db.Queries. Both methods
// returning false is the fail-closed direction: no live session and no authority holder both fail
// the clauses that depend on them, yielding unknown.
type SessionSource interface {
	// CurrentSessionID returns the controller-assigned session identity of the agent's live
	// connection, and false when it has none.
	CurrentSessionID(agentID string) (string, bool)
	// ClusterAuthorityAgentID returns the agent holding confirmed cluster-wide authority, and
	// false when nobody does.
	ClusterAuthorityAgentID() (string, bool)
}

// Projector computes projections. Safe for concurrent use: it holds no mutable state.
type Projector struct {
	queries      *db.Queries
	sessions     SessionSource
	staleAfter   time.Duration
	reclaimAfter time.Duration
	// now is injectable so tests can exercise the freshness and observation-age thresholds
	// without waiting real time. Production passes nil and gets time.Now.
	now func() time.Time
}

// New returns a Projector. staleAfter is inventory.completeness_stale_after and reclaimAfter is
// resources.reclaim_candidate_after; both are validated as positive at config load.
func New(
	queries *db.Queries,
	sessions SessionSource,
	staleAfter, reclaimAfter time.Duration,
) *Projector {
	return &Projector{
		queries:      queries,
		sessions:     sessions,
		staleAfter:   staleAfter,
		reclaimAfter: reclaimAfter,
		now:          time.Now,
	}
}

// Project computes the consumer answer for every known resource.
func (prj *Projector) Project(ctx context.Context) (*Projection, error) {
	snap, err := prj.loadSnapshot(ctx)
	if err != nil {
		return nil, err
	}

	now := prj.now().UTC()
	cov := prj.evaluateCoverage(snap, now)
	used := buildConsumerIndex(snap)

	return &Projection{
		Networks: networkVerdicts(snap, cov, used),
		Volumes:  prj.volumeVerdicts(snap, cov, used, now),
		Configs:  objectVerdicts(snap.configIDs, wire.KindConfig, cov, used.configs),
		Secrets:  objectVerdicts(snap.secretIDs, wire.KindSecret, cov, used.secrets),
	}, nil
}

// verdictFor turns "who did we find" plus "was the evidence covered" into an answer, and it is the
// only place that mapping happens.
//
// Coverage gates the verdict outright, positive evidence included. That is the frozen invariant:
// stale, incomplete, offline, or degraded inventory reports unknown. An observed consumer looks
// like proof of use, but under failed coverage it is proof of nothing current — the row may be a
// container the agent stopped reporting an hour ago, retained only because nothing has been able to
// prune it. "This was attached when we last heard" is not "this is attached", and the milestone's
// own acceptance case says so directly: stopping an agent must flip an attached network and a
// mounted volume from in-use to unknown, not leave them looking live.
//
// UsedBy is still populated when it is known, because a stale list is worth showing next to an
// explicit unknown — it is the operator's best available context. It just does not decide the
// verdict.
func verdictFor(consumers []Consumer, covered bool, reason string) Verdict {
	if !covered {
		return Verdict{
			SafeToRemove:  SafetyUnknown,
			UsedBy:        consumers,
			UnknownReason: reason,
		}
	}

	if len(consumers) > 0 {
		return Verdict{SafeToRemove: SafetyInUse, UsedBy: consumers}
	}

	return Verdict{SafeToRemove: SafetySafe}
}

// dockerLocalScope is Docker's own scope value for an engine-local network. A local network exists
// on one engine and only that engine's containers can attach to it.
const dockerLocalScope = "local"

// networkVerdicts answers for every known network, scoping the evidence each one actually needs.
//
// Scope decides, because the two kinds of network are genuinely different questions:
//
//   - a `local` network exists on exactly one engine, so only that engine's containers can attach
//     to it and no Swarm service declares it. Its answer rests entirely on its owning agent's
//     network and container inventory. Requiring fleet-wide coverage would let an unrelated node
//     going offline turn a perfectly observable local network unknown; ignoring the owner would let
//     a retained network from a departed or offline owner read as safe.
//   - a `swarm` or `global` network can be attached from anywhere and declared by a service, so it
//     needs both halves: container evidence from every agent that could be running containers, and
//     the leader's service inventory for the declared half.
//
// A third evidence source now feeds the local case: what an agent's configured Compose projects
// declare. A project whose containers are all stopped still declares its network, so it is no
// longer read as unused — provided the declaring agent's set is current. Where it is not, the
// answer is unknown rather than safe, because nothing can then distinguish "this project declares
// nothing" from "we could not ask". The limit that remains, and that the docs state rather than
// paper over: a Compose project with no `compose_projects` entry declares nothing Runhold can
// enumerate, so its stopped-project resources still read as unused.
func networkVerdicts(snap *snapshot, cov *coverage, used *consumerIndex) map[string]Verdict {
	verdicts := make(map[string]Verdict, len(snap.networks))

	for idx := range snap.networks {
		net := &snap.networks[idx]

		covered, reason := networkCoverage(net, cov, snap)
		verdict := verdictFor(used.networks[net.NetworkID], covered, reason)
		verdicts[net.NetworkID] = withUnresolvedDeclarations(
			verdict, used, net.Scope, net.AgentID.String, kindNetwork)
	}

	return verdicts
}

// networkCoverage picks the evidence one network's answer rests on — see networkVerdicts.
func networkCoverage(
	net *db.Network,
	cov *coverage,
	snap *snapshot,
) (covered bool, reason string) {
	if net.Scope == dockerLocalScope {
		agentID := net.AgentID.String
		if !cov.agentKindUsable(agentID, wire.KindNetwork) ||
			!cov.agentKindUsable(agentID, wire.KindContainer) {
			return false, fmt.Sprintf(
				"the owning agent %q has no fresh, complete network and container inventory",
				agentID,
			)
		}

		// A local network is exactly what a Compose project creates on its own node, so a project
		// set this agent could not report is missing evidence for this network specifically.
		return cov.composeUsable(agentID)
	}

	if !cov.liveAttachments {
		return false, cov.liveReason
	}

	if !cov.declaredCovered(wire.KindService) {
		return false, cov.leaderReason[wire.KindService]
	}

	// A swarm-scoped network is cluster-wide: any node's project could be the one declaring it, so
	// every publishing agent has to have answered before it can be called unused.
	return cov.composeFleetUsable(snap)
}

// withUnresolvedDeclarations degrades a `safe` answer to `unknown` when an unresolved Compose
// declaration could plausibly be about this very resource.
//
// Narrow on purpose, because the trigger is ordinary rather than exceptional: an `external:`
// resource is never labeled by Compose, a downed project's `default` network no longer exists, and
// a declared-but-unused volume is never created — so a blanket penalty would turn a whole node
// permanently unknown with nothing an operator could do about it, and unknown blocks removal.
//
// One exclusion, and it is the only sound one: a resource something already uses is in use whatever
// any declaration says, which the guard below reads off the verdict. Compose labels are deliberately
// not a second exclusion. By the time this runs, every resource a declaration matched is already
// in-use, so anything reaching here is one nothing matched -- and its labels then prove nothing
// about whether an unresolved key adopted it. A leftover of a currently-declaring project, whose key
// was renamed out of the file and which another project now adopts through `external:`, carries that
// project's labels and is exactly the object at stake. Excluding it would produce the one thing this
// model must never produce: a confident `safe` over a network the fleet routes through.
func withUnresolvedDeclarations(
	verdict Verdict,
	used *consumerIndex,
	scope, agentID string,
	kind resourceKind,
) Verdict {
	if verdict.SafeToRemove != SafetySafe {
		return verdict
	}

	// A swarm-scoped network can be adopted by a project on any node, so any agent's unresolved
	// declaration is a candidate explanation for it.
	reason := used.unmatchedFor(agentID, kind)
	if kind == kindNetwork && scope != dockerLocalScope {
		reason = used.unmatchedAnywhere(kind)
	}

	if reason == "" {
		return verdict
	}

	return Verdict{SafeToRemove: SafetyUnknown, UsedBy: verdict.UsedBy, UnknownReason: reason}
}

// objectVerdicts answers for the cluster-wide objects whose only consumer source is Swarm service
// references: configs and secrets. Those objects are Swarm-only, so a service's declarations are
// the complete answer — including for a service scaled to zero, which still holds them.
//
// Two evidence sources, both from the leader: the service inventory that says what references the
// object, and the object's own inventory, without which the row being examined cannot be trusted to
// still exist.
func objectVerdicts(
	ids []string,
	kind wire.InventoryKind,
	cov *coverage,
	used map[string][]Consumer,
) map[string]Verdict {
	covered := cov.declaredCovered(wire.KindService) && cov.declaredCovered(kind)

	reason := cov.leaderReason[wire.KindService]
	if reason == "" {
		reason = cov.leaderReason[kind]
	}

	verdicts := make(map[string]Verdict, len(ids))
	for _, id := range ids {
		verdicts[id] = verdictFor(used[id], covered, reason)
	}

	return verdicts
}

// volumeVerdicts answers for every known volume, plus the reclaim fields.
//
// A volume is node-scoped, and only containers on its own node can mount it, so its coverage is its
// owning agent's — both that agent's volume inventory (to know the volume still exists) and its
// container inventory (to know what mounts it). Another node being offline says nothing about this
// volume, so requiring fleet-wide coverage here would be strictness with no evidentiary basis.
func (prj *Projector) volumeVerdicts(
	snap *snapshot,
	cov *coverage,
	used *consumerIndex,
	now time.Time,
) map[VolumeKey]VolumeVerdict {
	verdicts := make(map[VolumeKey]VolumeVerdict, len(snap.volumes))

	for idx := range snap.volumes {
		vol := &snap.volumes[idx]
		agentID := vol.AgentID.String
		key := VolumeKey{VolumeName: vol.VolumeName, AgentID: agentID}

		covered := cov.agentKindUsable(agentID, wire.KindVolume) &&
			cov.agentKindUsable(agentID, wire.KindContainer)

		// Same as for a local network: a volume is node-scoped and a Compose project on that node
		// declares it, so a declaration set the agent could not report leaves this unanswerable
		// rather than unused.
		composeUsable, composeReason := cov.composeUsable(agentID)
		covered = covered && composeUsable

		reason := ""

		switch {
		case covered:
		case !composeUsable:
			// Named for what is actually missing: an operator told to check inventory freshness
			// when the gap is a Compose declaration set has been sent to the wrong place.
			reason = composeReason
		default:
			reason = fmt.Sprintf(
				"the owning agent %q has no fresh, complete volume and container inventory",
				agentID,
			)
		}

		verdicts[key] = prj.volumeVerdict(vol, used, key, covered, reason, now)
	}

	return verdicts
}

// volumeVerdict applies the decided reclaim-candidacy algorithm on top of the consumer answer.
//
// A volume is a reclaim candidate only when every one of these holds:
//
//   - the consumer answer is safe. unknown is never a candidate — that is the whole invariant — and
//     neither is in-use.
//   - it is not protected by runhold.prune.protect. An operator's explicit protection outranks any
//     inference Runhold makes.
//   - Runhold has *observed* it for at least resources.reclaim_candidate_after. This is the clause
//     that stops a long-lived, important named volume discovered on this morning's first collection
//     cycle from being reclaimable by lunchtime, when "never seen in use" only means "never seen at
//     all". A missing first_seen_at (a row predating migration 029) fails it, which is fail-closed.
//   - it has gone unused for at least that same threshold — either never observed in use, or last
//     observed longer ago than the threshold.
func (prj *Projector) volumeVerdict(
	vol *db.Volume,
	used *consumerIndex,
	key VolumeKey,
	covered bool,
	reason string,
	now time.Time,
) VolumeVerdict {
	volumeLabels := decodeLabels(vol.Labels)

	verdict := VolumeVerdict{
		Verdict: withUnresolvedDeclarations(
			verdictFor(used.volumes[key], covered, reason),
			used, vol.Scope, key.AgentID, kindVolume,
		),
		LastSeenUsedAt: vol.LastSeenUsedAt.String,
		Protected:      labels.IsProtected(volumeLabels),
	}

	verdict.ReclaimCandidate = verdict.SafeToRemove == SafetySafe &&
		!verdict.Protected &&
		prj.observedLongEnough(vol.FirstSeenAt, now) &&
		prj.unusedLongEnough(vol.LastSeenUsedAt, now)

	return verdict
}

// observedLongEnough reports whether Runhold has known about the volume for at least the reclaim
// threshold. An absent or unparseable first_seen_at is not long enough.
func (prj *Projector) observedLongEnough(firstSeenAt sql.NullString, now time.Time) bool {
	if !firstSeenAt.Valid {
		return false
	}

	seen, err := time.Parse(time.RFC3339, firstSeenAt.String)
	if err != nil {
		return false
	}

	return now.Sub(seen) >= prj.reclaimAfter
}

// unusedLongEnough reports whether the volume has gone unused for at least the reclaim threshold.
// Never observed in use qualifies — but only in combination with observedLongEnough, which is what
// makes "never seen in use" mean something.
//
// An unparseable timestamp does NOT qualify: it cannot establish that the volume has been idle, and
// guessing that it has would be the unsafe direction.
func (prj *Projector) unusedLongEnough(lastSeenUsedAt sql.NullString, now time.Time) bool {
	if !lastSeenUsedAt.Valid {
		return true
	}

	used, err := time.Parse(time.RFC3339, lastSeenUsedAt.String)
	if err != nil {
		return false
	}

	return now.Sub(used) >= prj.reclaimAfter
}

// decodeLabels parses a stored labels JSON object, yielding nil for NULL or malformed content —
// callers only ask membership questions of it, for which nil behaves correctly.
func decodeLabels(raw sql.NullString) map[string]string {
	if !raw.Valid || raw.String == "" {
		return nil
	}

	var lbls map[string]string

	err := json.Unmarshal([]byte(raw.String), &lbls)
	if err != nil {
		return nil
	}

	return lbls
}
