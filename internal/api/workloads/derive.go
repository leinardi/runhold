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

package workloads

import (
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/leinardi/runhold/internal/api/releaseview"
	"github.com/leinardi/runhold/internal/api/serviceview"
	"github.com/leinardi/runhold/internal/audit"
	"github.com/leinardi/runhold/internal/composecap"
	"github.com/leinardi/runhold/internal/composeplan"
	"github.com/leinardi/runhold/internal/containerstate"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/image"
	"github.com/leinardi/runhold/internal/imagecheck/checkmodel"
	"github.com/leinardi/runhold/internal/imagestate"
	"github.com/leinardi/runhold/internal/labels"
	"github.com/leinardi/runhold/internal/rollout"
	"github.com/leinardi/runhold/internal/taskfailure"
	"github.com/leinardi/runhold/internal/workloadid"
)

// Workload types.
const (
	typeSwarm      = "swarm"
	typeCompose    = "compose"
	typeStandalone = "standalone"
)

// Aggregate statuses.
//
// Every value here is one the UI's status vocabulary already renders (web/src/lib/statusMap.ts).
// Inventing "partial" or "stopped" would have produced an unlabeled fallback badge, which tells an
// operator less than the status it replaced.
const (
	statusRunning    = "running"
	statusRestarting = "restarting"
	statusPaused     = "paused"
	statusPending    = "pending"
	statusExited     = "exited"
	// statusStopped is a container-backed workload whose every instance was stopped deliberately
	// (exit 137 or 143 with no OOM kill and no Engine error). A Swarm service scaled to zero is
	// scaled-down instead.
	statusStopped = "stopped"
	statusFailed  = "failed"
	// statusComplete is a run-to-completion job whose tasks have all finished: done, not stopped
	// and not failed. Only a Swarm job reaches it.
	statusComplete = "complete"
	// statusUpdatePaused is a Swarm service whose rollout, forward or back, Docker paused. It never
	// completes on its own: it waits for an operator to resume or roll back.
	statusUpdatePaused = "update-paused"
	// statusScaledDown is a replicated Swarm service scaled to zero: none of its tasks exited, an
	// operator asked for none (QA-132). A steady state, never one that needs attention.
	statusScaledDown = "scaled-down"
)

// taskStateComplete is Docker's task state for a task that ran to completion, and the desired
// state Swarm gives every job task.
const taskStateComplete = "complete"

// Image states.
const (
	imageUniform = "uniform"
	imageMixed   = "mixed"
)

// workload is the internal shape the handler serializes. It is deliberately flat: everything a
// caller needs about one deployable unit, resolved at projection time rather than left as an ID the
// client has to join.
type workload struct {
	ID              string
	Type            string
	Name            string
	Project         string
	Status          string
	ReplicasDesired *int64
	ReplicasRunning *int64
	ImageRef        string
	ImageDigest     string
	ImageState      string
	ImageRefs       []string
	ImageDigests    []string
	UpdateState     string
	// RemoteDigest is what the registry last resolved the declared reference to, from the same
	// check row UpdateState is derived from, so the two never describe different checks.
	RemoteDigest string
	// UpdateDecision and UpdateReason explain UpdateState in the badge's own vocabulary — why the
	// state is what it is, and what Runhold would do about it. Without them the list badge loses the
	// tooltip the services endpoint has always carried, which is where "why can't I update this?"
	// gets answered.
	UpdateDecision string
	UpdateReason   string
	// RolloutState is Docker's own swarm rollout status ("updating", "rollback_started"), which is a
	// different question from UpdateState's image freshness. Clients gate overlapping mutations on
	// it, so dropping it here would let an operator restart a service mid-rollout.
	RolloutState string
	Flags        []string
	Nodes        []string
	// nodeIDs are the node IDs behind Nodes, which the node filter matches on: a hostname is what
	// an operator reads, but two nodes can share one, and a node with no row falls back to its ID.
	nodeIDs  []string
	AgentIDs []string
	Stale    bool
	// Health is the worst health verdict over the live instances — unhealthy, starting or healthy —
	// and empty when none of them has a health check.
	Health    string
	CreatedAt string
	// LastActionAt is the newest audit event against the workload or any container backing it,
	// RFC3339 UTC, empty when nothing was ever done to it. Sort key only; not serialized.
	LastActionAt string
	// Group and Description are runhold.group and runhold.description, read straight off the
	// declaration. Runhold displays them and never writes them: the label is the operator's, and
	// grouping a workload differently is an IaC change.
	Group       string
	Description string
	// Protected is true when runhold.prune.protect is set on the workload — on any backing instance
	// for the grouped kinds, since removing the group would take the protected instance with it.
	Protected bool
	// RefreshBlockedReason is non-empty when a digest refresh is unavailable, and says why.
	RefreshBlockedReason string
	// Release is what release detection found for this workload's image, under this workload's own
	// policy — nil when release detection has not answered for it.
	Release *releaseview.ReleaseJSON
	// RefreshCommand is the exact command a refresh would run on this workload's node, empty when
	// there is nothing to show. It exists because the confirmation that authorizes a child process
	// on someone's machine should say what that process is, and the only honest source for it is
	// the node itself — see composecap.Invocation.
	RefreshCommand []string
	// registryHost, anonymouslyResolved and platform are the registry facts a refresh is
	// authorized against, derived once here and carried rather than re-derived by the endpoint:
	// the availability decision and the dispatch binding must rest on the same row of image_checks,
	// or a workload could be offered a refresh the agent then refuses.
	//
	// Unexported: they are inputs to a decision, not part of the projection's contract.
	registryHost        string
	anonymouslyResolved bool
	platform            string
}

// derive projects one snapshot into the workload list.
func derive(snap *snapshot, lkp *lookups) []workload {
	result := make([]workload, 0, len(snap.services)+len(snap.containers))

	containers, swarmHealth := containerWorkloads(snap, lkp)

	for idx := range snap.services {
		wkl := swarmWorkload(&snap.services[idx], lkp)
		wkl.Health = swarmHealth[snap.services[idx].ServiceID]
		result = append(result, wkl)
	}

	result = append(result, containers...)

	return result
}

// swarmWorkload projects one Swarm service.
func swarmWorkload(svc *db.Service, lkp *lookups) workload {
	tasks := lkp.tasksByService[svc.ServiceID]

	// The image-policy state, not svc.UpdateState — that column is Docker's own rollout status
	// ("updating", "rollback_started"), a different question from whether a newer image exists.
	// Both are surfaced, but conflating them would report a service mid-rollout as having an
	// update available, or a genuinely outdated one as "completed".
	check := imagestate.WorstCheck(
		lkp.checksByRef[imagestate.ResolvedImageRef(svc, lkp.imageDefaults)],
	)
	release := lkp.release(imagestate.ResolvedImageRef(svc, lkp.imageDefaults))
	policyState, _, policyReason := imagestate.Derive(svc, check, release, lkp.imageDefaults)
	releaseView := releaseFor(release, svc.Labels.String, lkp.imageDefaults)

	wkl := workload{
		RemoteDigest: remoteDigestOf(check),
		// Bare, unchanged: every deep link shipped before v0.6 keeps working, which is why only
		// the two derived kinds carry a prefix.
		ID:   workloadid.Swarm(svc.ServiceID),
		Type: typeSwarm,
		Name: svc.Name,
		// The stack namespace is the Swarm analog of a Compose project: the unit an operator
		// deployed together and reasons in. Empty for a service deployed outside a stack.
		Project:      svc.Stack.String,
		Status:       swarmStatus(svc, lkp),
		UpdateState:  policyState,
		RolloutState: svc.UpdateState.String,
		UpdateReason: policyReason,
		Release:      releaseView,
		// Swarm's own Meta.CreatedAt; empty when the reporting agent predates it, never the
		// collection time, which is a different fact.
		CreatedAt: svc.CreatedAt.String,
	}

	if policyState != "" {
		wkl.UpdateDecision = string(checkmodel.DecisionForState(policyState, policyReason))
	}

	if svc.ReplicasDesired.Valid {
		desired := svc.ReplicasDesired.Int64
		wkl.ReplicasDesired = &desired
	}

	if svc.ReplicasRunning.Valid {
		running := svc.ReplicasRunning.Int64
		wkl.ReplicasRunning = &running
	}

	// The images come from the tasks, not the spec: the spec says what was asked for, the tasks say
	// what is running, and a half-finished rollout is exactly when those differ.
	refs := make([]string, 0, len(tasks))
	digests := make([]string, 0, len(tasks))
	containerIDs := make([]string, 0, len(tasks))

	for _, task := range tasks {
		if task.ContainerID.Valid {
			containerIDs = append(containerIDs, task.ContainerID.String)
		}

		refs = append(refs, task.ImageRef)

		if task.ImageDigest.Valid {
			digests = append(digests, task.ImageDigest.String)
		}

		if task.NodeID.Valid {
			wkl.Nodes = appendUnique(wkl.Nodes, lkp.nodeDisplay(task.NodeID.String))
			wkl.nodeIDs = appendUnique(wkl.nodeIDs, task.NodeID.String)
			// The agent on the node running the task, not the one that reported the snapshot: a
			// task's own agent_id is the reporting manager, so using it would call a workload
			// reachable while the machine executing it has no agent connected.
			wkl.AgentIDs = appendUnique(wkl.AgentIDs, lkp.nodeAgent[task.NodeID.String])
		}
	}

	if len(wkl.nodeIDs) == 0 {
		for _, nodeID := range lastAttemptNodeIDs(svc, tasks, lkp) {
			wkl.Nodes = appendUnique(wkl.Nodes, lkp.nodeDisplay(nodeID))
			wkl.nodeIDs = appendUnique(wkl.nodeIDs, nodeID)
		}
	}

	if len(refs) == 0 {
		// A service with no running task still declares an image, and reporting nothing there
		// would read as "no image" rather than "nothing running yet".
		refs = append(refs, svc.ImageRef)

		if svc.ImageDigest.Valid {
			digests = append(digests, svc.ImageDigest.String)
		}
	}

	applyImages(&wkl, refs, digests)

	// Actions on the service itself and on any of its running task containers both count: a restart
	// of one replica is something that was done to this workload.
	wkl.LastActionAt = max(
		lkp.latestAction(audit.TargetService, svc.ServiceID),
		lkp.latestAction(audit.TargetContainer, containerIDs...),
	)

	// svc.AgentID is deliberately not added: like a task's, it names the agent that reported the
	// service, which for a Swarm service is a manager rather than any node running it.
	wkl.Stale = anyAgentOffline(wkl.AgentIDs, lkp)

	svcPolicy := labels.Read(labels.DecodeNullJSON(svc.Labels), labels.Defaults{})
	wkl.Protected = svcPolicy.PruneProtected
	wkl.Group = svcPolicy.Group
	wkl.Description = svcPolicy.Description

	// Docker's own rollout state, not the image-policy one: a rollback is Swarm reporting that it
	// is undoing an update, which is what the badge means. Shared with the services endpoint's
	// forensics panel so the two cannot disagree about whether a service is rolling back.
	wkl.Flags = serviceview.Flags(wkl.Flags, &serviceview.Conditions{
		UpdateState:  wkl.UpdateState,
		Rollback:     rollout.IsRollback(svc),
		Labels:       svc.Labels,
		AgentOffline: anyAgentOffline(wkl.AgentIDs, lkp),
	})
	wkl.RefreshBlockedReason = refreshBlockedReason(&wkl, lkp)

	return wkl
}

// lastAttemptNodeIDs names the nodes of a service's newest placed attempts, for when no live task is
// placed on a node: a failing service's replacement waits unscheduled while the attempt that failed
// ran somewhere, and the detail page lists that node, so the card reading "—" would contradict it.
//
// Only placed attempts compete for a slot. The waiting replacement shares the failed attempt's slot
// and is newer, so letting it in would win the slot with no node and name nothing. A service that
// no longer wants anything running (scaled to zero, its tasks shut down) names nothing either: the
// nodes its retired tasks ran on are history, not where it is.
//
// Only the nodes fall back. AgentIDs stay with the live tasks, because they decide whether an action
// can reach the workload now, and an agent on the node of an attempt that has ended answers nothing.
func lastAttemptNodeIDs(svc *db.Service, live []*db.Task, lkp *lookups) []string {
	wantsToRun := len(live) > 0 || (svc.ReplicasDesired.Valid && svc.ReplicasDesired.Int64 > 0)
	if !wantsToRun {
		return nil
	}

	var placed []*db.Task

	for _, task := range lkp.allTasksByService[svc.ServiceID] {
		if task.NodeID.String != "" {
			placed = append(placed, task)
		}
	}

	var nodeIDs []string
	for _, task := range newestAttempts(placed, isGlobalMode(svc)) {
		nodeIDs = appendUnique(nodeIDs, task.NodeID.String)
	}

	return nodeIDs
}

// containerWorkloads projects the containers that are workloads in their own right, and returns the
// health of each Swarm service's live task containers by service id.
//
// A container backing a Swarm task is an instance of a service already listed, and a Compose
// one-off is a command invocation rather than a deployment; listing either would double-count what
// is deployed and offer actions against the wrong thing. A task container's health is still its
// service's to report: Docker runs the check in the container, and the service has no verdict of
// its own.
func containerWorkloads(
	snap *snapshot,
	lkp *lookups,
) (result []workload, swarmHealth map[string]string) {
	groups := map[string]*group{}
	order := []string{}
	result = []workload{}
	swarmHealth = map[string]string{}

	for idx := range snap.containers {
		cont := &snap.containers[idx]

		if cont.SwarmServiceID.Valid && cont.SwarmServiceID.String != "" {
			serviceID := cont.SwarmServiceID.String
			swarmHealth[serviceID] = containerstate.WorseHealth(
				swarmHealth[serviceID],
				containerstate.LiveHealth(cont),
			)

			continue
		}

		if cont.SwarmTaskID.Valid && cont.SwarmTaskID.String != "" {
			continue
		}

		if isComposeOneOff(labels.DecodeNullJSON(cont.Labels)) {
			continue
		}

		// Both labels or neither: the project label alone does not mean Compose owns the
		// container — anything can set it — so a project-label-only container is standalone.
		if !isComposeService(cont) {
			solo := &group{workload: standaloneWorkload(cont)}
			solo.add(cont, lkp)
			result = append(result, solo.finish(lkp))

			continue
		}

		key := composeKey(cont)

		grp, seen := groups[key]
		if !seen {
			grp = &group{
				workload: newComposeWorkload(cont),
				// The group is keyed by agent, so every instance in it shares this one. Kept
				// explicitly rather than read back off AgentIDs, because orphan classification is
				// per node and must not be asked of whichever agent happened to land first in a
				// list that other code is free to reorder.
				composeAgentID: cont.AgentID.String,
			}
			groups[key] = grp
			order = append(order, key)
		}

		grp.add(cont, lkp)
	}

	// Insertion order, so the projection is deterministic before sorting is applied.
	for _, key := range order {
		result = append(result, groups[key].finish(lkp))
	}

	return result, swarmHealth
}

func newComposeWorkload(cont *db.Container) workload {
	return workload{
		ID: workloadid.Compose(
			cont.AgentID.String,
			cont.ComposeProject.String,
			cont.ComposeService.String,
		),
		Type:      typeCompose,
		Name:      cont.ComposeService.String,
		Project:   cont.ComposeProject.String,
		CreatedAt: containerCreatedAt(cont),
	}
}

// containerCreatedAt is when Docker created the container, not when Runhold last collected it.
// collected_at changes on every cycle, which would make it useless as a creation time and would
// collapse a sort by it into "everything in this snapshot is equal".
func containerCreatedAt(cont *db.Container) string {
	if cont.CreatedAt.Valid {
		return cont.CreatedAt.String
	}

	return ""
}

func standaloneWorkload(cont *db.Container) workload {
	return workload{
		ID:        workloadid.Standalone(cont.AgentID.String, cont.ContainerID),
		Type:      typeStandalone,
		Name:      cont.Name,
		CreatedAt: containerCreatedAt(cont),
	}
}

// group accumulates the containers backing one workload.
//
// The per-instance state lives here rather than on the workload itself because it is scaffolding:
// counts and image lists that exist only long enough to decide the aggregate answers, and would be
// meaningless in the response.
type group struct {
	workload workload
	refs     []string
	digests  []string
	running  int64
	total    int64
	failed   bool
	unmanage bool
	// stopped counts the instances that ended the way a deliberate stop ends one
	// (containerstate.Stopped), which is what tells a group someone stopped from one that finished.
	stopped int64
	// labels is the label set of the first instance folded in, read for the runhold.* image policy.
	// One instance's is enough: they are the project's declaration, identical across replicas, and
	// a group whose instances disagreed about their image is already reported as mixed.
	labels string
	// composeAgentID is the node this Compose service runs on, empty for every other kind. It is
	// what orphan classification is asked against: one agent's configured projects say nothing
	// about another's.
	composeAgentID string
	// platformSeen is whether any instance has been folded in yet, so the first one's platform is
	// adopted rather than compared against a zero value that would read as a disagreement.
	platformSeen bool
	// states counts the Docker container states in play. The aggregate needs them individually:
	// containers.status is Docker's State verbatim, and collapsing everything that is not running
	// into one answer would report a crash-looping container exactly as it reports one an operator
	// deliberately stopped.
	states map[string]int64
	// containerIDs are the instances folded in, whose audit rows count towards the workload's
	// last action.
	containerIDs []string
}

// add folds one container into the group.
func (g *group) add(cont *db.Container, lkp *lookups) {
	g.total++
	g.refs = append(g.refs, cont.ImageRef)
	g.containerIDs = append(g.containerIDs, cont.ContainerID)

	if g.labels == "" && cont.Labels.Valid {
		g.labels = cont.Labels.String
	}

	// Bare, like a service's and a task's: a container's digest comes from its image's RepoDigests,
	// and the repository prefix would make two containers on the same image read as mixed.
	if digest := image.DigestOf(cont.ImageDigest.String); digest != "" {
		g.digests = append(g.digests, digest)
	}

	if g.states == nil {
		g.states = map[string]int64{}
	}

	g.states[cont.Status]++
	g.workload.Health = containerstate.WorseHealth(
		g.workload.Health,
		containerstate.LiveHealth(cont),
	)

	// The same reading the containers list gives the instance, so an OOM kill or an error exit is
	// failed on both. A Compose or standalone container has no task to consult.
	switch containerstate.Classify(cont, "", "") {
	case containerstate.Running:
		g.running++
	case containerstate.Failed:
		g.failed = true
	case containerstate.Stopped:
		g.stopped++
	case containerstate.Restarting, containerstate.Paused, containerstate.Pending,
		containerstate.Complete, containerstate.Replaced:
	}

	lbls := labels.DecodeNullJSON(cont.Labels)

	if !labels.Read(lbls, labels.Defaults{}).Managed {
		g.unmanage = true
	}

	if labels.IsProtected(lbls) {
		g.workload.Protected = true
	}

	if cont.NodeID.Valid && cont.NodeID.String != "" {
		g.workload.Nodes = appendUnique(g.workload.Nodes, lkp.nodeDisplay(cont.NodeID.String))
		g.workload.nodeIDs = appendUnique(g.workload.nodeIDs, cont.NodeID.String)
	}

	if cont.AgentID.Valid {
		g.workload.AgentIDs = appendUnique(g.workload.AgentIDs, cont.AgentID.String)
	}

	g.foldPlatform(cont)
}

// foldPlatform keeps the platform the instances agree on, and empties it when they do not.
//
// An image check is keyed by (reference, platform), so the wrong platform's row answers a different
// question than the one being asked: whether *this* workload's image moved, and whether the check
// that decided it needed a credential. A group whose instances straddle platforms — possible under
// emulation — has no single answer, and an empty value is what says so.
func (g *group) foldPlatform(cont *db.Container) {
	platform := ""
	if cont.PlatformOS.Valid && cont.PlatformArch.Valid &&
		cont.PlatformOS.String != "" && cont.PlatformArch.String != "" {
		platform = cont.PlatformOS.String + "/" + cont.PlatformArch.String
	}

	if g.platformSeen && g.workload.platform != platform {
		g.workload.platform = ""

		return
	}

	g.platformSeen = true
	g.workload.platform = platform
}

// finish computes the fields that only make sense once every instance has been folded in.
func (g *group) finish(lkp *lookups) workload {
	total, running := g.total, g.running
	g.workload.ReplicasDesired = &total
	g.workload.ReplicasRunning = &running

	g.workload.Status = g.status()

	// One instance's labels, for the same reason applyUpdateState reads them there: these are the
	// declaration's, identical across replicas of the same service.
	grpPolicy := labels.Read(labels.DecodeJSON(g.labels), labels.Defaults{})
	g.workload.Group = grpPolicy.Group
	g.workload.Description = grpPolicy.Description

	applyImages(&g.workload, g.refs, g.digests)
	g.applyUpdateState(lkp)

	g.workload.Stale = anyAgentOffline(g.workload.AgentIDs, lkp)

	// A standalone workload's own audit key is its container, already among containerIDs. A Compose
	// refresh is recorded against the workload id itself (refresh.go), so that key counts too.
	g.workload.LastActionAt = lkp.latestAction(audit.TargetContainer, g.containerIDs...)
	if g.workload.Type == typeCompose {
		g.workload.LastActionAt = max(
			g.workload.LastActionAt,
			lkp.latestAction(audit.TargetComposeService, g.workload.ID),
		)
	}

	if g.unmanage {
		g.workload.Flags = appendUnique(g.workload.Flags, "unmanaged-resource")
	}

	if g.workload.Stale {
		g.workload.Flags = appendUnique(g.workload.Flags, "agent-offline")
	}

	// Only the configured project model can settle this; every unprovable case answers false. See
	// consumers.ComposeAuthority.
	if lkp.composeAuthority.OrphanedComposeContainer(
		g.composeAgentID,
		g.workload.Project,
		g.workload.Name,
	) {
		g.workload.Flags = appendUnique(g.workload.Flags, "orphaned-compose-container")
	}

	g.applyRegistryFacts(lkp)

	g.workload.RefreshBlockedReason = refreshBlockedReason(&g.workload, lkp)

	if g.workload.RefreshBlockedReason == "" && g.workload.Type == typeCompose {
		g.workload.RefreshCommand = composeRefreshCommand(&g.workload, lkp, running)
	}

	return g.workload
}

// applyRegistryFacts records which registry this workload pulls from, and whether the check that
// last resolved its image needed a credential.
//
// Both come from the same image_checks row the update state was derived from — resolved reference,
// this workload's platform, and only a check that actually succeeded, since `anonymous` says
// nothing after a failed one. A row from another platform would answer a different question than
// the one being asked, and answering it would either send the agent to pull without a credential it
// needs or demand one for an image that resolves without.
func (g *group) applyRegistryFacts(lkp *lookups) {
	if g.workload.ImageState != imageUniform || g.workload.ImageRef == "" {
		return
	}

	target := checkmodel.CheckTarget{
		ID:            g.workload.ID,
		Name:          g.workload.Name,
		ImageRef:      g.workload.ImageRef,
		RunningDigest: g.workload.ImageDigest,
		Labels:        g.labels,
	}

	resolved := imagestate.ResolvedRefForTarget(&target, lkp.imageDefaults)

	// The checks are the resolved reference's; the host is the running one's. A declared-image
	// override can point the check at another registry entirely, but the pull contacts the registry
	// the container's own image names — and that is the credential decision the agent re-derives.
	facts, ok := composeplan.RegistryFacts(
		lkp.checksByRef[resolved], g.workload.ImageRef, g.workload.platform)
	if !ok {
		return
	}

	g.workload.registryHost = facts.RegistryHost
	g.workload.anonymouslyResolved = facts.AnonymouslyResolved
}

// applyUpdateState reads the image status for a container-backed workload from the same cached
// checks a Swarm service reads, keyed the same way.
//
// Only when every instance runs one image: a mixed group has no single reference to be current or
// outdated against, and answering for one of them would be a confident answer to a question with no
// answer -- which is why applyImages already blocks refresh in that case.
//
// A standalone container is answered too: it runs a reference of its own, and a floating tag on it
// can fall behind the registry exactly as a service's can. What it does not get is a refresh action
// -- knowing an image moved is not the same as having somewhere to apply it.
func (g *group) applyUpdateState(lkp *lookups) {
	if g.workload.ImageState != imageUniform || g.workload.ImageRef == "" {
		return
	}

	target := checkmodel.CheckTarget{
		ID:            g.workload.ID,
		Name:          g.workload.Name,
		ImageRef:      g.workload.ImageRef,
		RunningDigest: g.workload.ImageDigest,
		Labels:        g.labels,
	}

	// One resolution, two lookups: the check row and the release row are keyed the same way, and
	// resolving twice would be two chances to disagree about which reference this workload is.
	resolvedRef := imagestate.ResolvedRefForTarget(&target, lkp.imageDefaults)
	check := imagestate.WorstCheck(lkp.checksByRef[resolvedRef])
	release := lkp.release(resolvedRef)

	state, _, reason := imagestate.DeriveForTarget(&target, check, release, lkp.imageDefaults)

	g.workload.UpdateState = state
	g.workload.UpdateReason = reason
	g.workload.RemoteDigest = remoteDigestOf(check)
	g.workload.Release = releaseFor(release, target.Labels, lkp.imageDefaults)

	if state != "" {
		g.workload.UpdateDecision = string(checkmodel.DecisionForState(state, reason))
	}

	if state == checkmodel.StateUpdateAvailable {
		g.workload.Flags = appendUnique(g.workload.Flags, "image-digest-drift")
	}
}

// remoteDigestOf is the digest a check row resolved, empty when it resolved none.
func remoteDigestOf(check *db.ImageCheck) string {
	if check == nil || !check.RemoteDigest.Valid {
		return ""
	}

	return check.RemoteDigest.String
}

// status is the aggregate over the group's instances.
//
// Each answer is a distinct thing an operator would do something different about, which is why the
// non-running states are not collapsed together: a crash-looping container needs looking at, a
// paused one is waiting for someone, and an exited one may be exactly where it was left. Reporting
// all three as "exited" would say the opposite of what is happening in two of the three cases.
//
// "Exited" rather than "failed" when nothing runs: a project an operator stopped on purpose is not
// a problem to surface, and calling it failed would park it in the needs-attention list until
// someone started it again.
func (g *group) status() string {
	switch {
	case g.failed:
		return statusFailed
	case g.total == 0:
		return statusExited
	case g.states[statusRestarting] > 0:
		// Restarting outranks everything short of dead: a container Docker keeps restarting is the
		// most common shape of "something is wrong here", and it must not hide behind the state of
		// its healthier siblings.
		return statusRestarting
	case g.states[statusPaused] == g.total:
		return statusPaused
	case g.running == 0 && g.states[statusExited] < g.total:
		// Nothing running, and not everything has exited — containers created but not started, or
		// on their way out. Pending says "in between", which is what this is.
		return statusPending
	case g.running == 0 && g.stopped == g.total:
		// Every instance was stopped deliberately. A mix of stopped and finished instances stays
		// exited: neither word alone describes it.
		return statusStopped
	case g.running == 0:
		return statusExited
	case g.running < g.total:
		return statusPending
	default:
		return statusRunning
	}
}

// swarmStatus reports a service's aggregate state from its replica counts.
//
// A service with no desired replicas is stopped rather than failed: scaling to zero is a normal
// thing to do, and calling it a failure would put it in the operator's needs-attention list forever.
func swarmStatus(svc *db.Service, lkp *lookups) string {
	// A job is read from its newest attempts, whatever their desired state: Swarm moves a failed
	// job task to desired shutdown, so the live set never holds the evidence of how a job ended.
	if isJobMode(svc) {
		return jobStatus(svc, lkp.allTasksByService[svc.ServiceID])
	}

	// A paused rollout outranks its tasks: the failed tasks are usually why Docker paused it, and
	// reading the service as failed would hide the one action that unblocks it.
	if svc.UpdateState.String == rolloutPaused || svc.UpdateState.String == rolloutRollbackPaused {
		return statusUpdatePaused
	}

	// The live set: a shutdown task that failed days ago says nothing about the service running
	// now.
	live := lkp.tasksByService[svc.ServiceID]
	for _, task := range live {
		if task.CurrentState == "failed" {
			return statusFailed
		}
	}

	running := svc.ReplicasRunning.Int64
	// A global service's desired count is the daemon's — one task per eligible node — so it is
	// read like a replicated one's.
	desired := svc.ReplicasDesired.Int64

	switch {
	case desired == 0 && running > 0:
		// No count to compare against: an inventory that did not carry the daemon's task counts,
		// or a scale-down still draining. What runs is running.
		return statusRunning
	case desired == 0:
		return zeroDesiredStatus(svc)
	case running == 0 && startingUp(live) &&
		!failedRecently(lkp.allTasksByService[svc.ServiceID], lkp.now):
		// Every task is still on its way — waiting for a node, a pull, a start. That is pending,
		// not failed, until a task fails: then the service is failing to start, which the
		// problems feed reports under the same window.
		return statusPending
	case running == 0:
		return statusFailed
	case running < desired:
		return statusPending
	default:
		return statusRunning
	}
}

// zeroDesiredStatus reads a service that desires nothing and runs nothing.
//
// A replicated one was scaled to zero deliberately: a state an operator chose, not a failure, and
// not an exit either, since no task exited (QA-132). A global one has no node eligible for it:
// nothing failed, but nobody chose zero either, so it stays exited.
func zeroDesiredStatus(svc *db.Service) string {
	if isGlobalMode(svc) {
		return statusExited
	}

	return statusScaledDown
}

// startingUp reports whether a service has live tasks and every one is still before running.
func startingUp(live []*db.Task) bool {
	if len(live) == 0 {
		return false
	}

	for _, task := range live {
		if !preRunningStates[task.CurrentState] {
			return false
		}
	}

	return true
}

// preRunningStates are Swarm's task states between being created and running.
var preRunningStates = map[string]bool{
	"new": true, "pending": true, "assigned": true, "accepted": true,
	"ready": true, "preparing": true, "starting": true,
}

// failedRecently reports whether any of a long-running service's tasks failed or was rejected
// inside the crash-loop window (taskfailure.Window).
func failedRecently(tasks []*db.Task, now time.Time) bool {
	for _, task := range tasks {
		if taskfailure.IsFailure(task) && taskfailure.FinishedRecently(task, now) {
			return true
		}
	}

	return false
}

// jobStatus reports a run-to-completion job's state from the newest attempt in each slot (a
// replicated job) or on each node (a global job). Its replica counts cannot answer: a finished job
// runs nothing by design, and reading that as "running < desired" would report every completed job
// as failed.
//
// An attempt that failed or was rejected makes the job failed for as long as Swarm retains it, with
// no window: a job's outcome is terminal and does not expire. A retry is a newer attempt in the
// same slot, so a job that failed once and then succeeded reads complete.
func jobStatus(svc *db.Service, tasks []*db.Task) string {
	newest := newestAttempts(tasks, isGlobalMode(svc))

	var complete, starting int

	running := false

	for _, task := range newest {
		switch {
		case taskfailure.IsFailure(task):
			return statusFailed
		case task.CurrentState == statusRunning:
			running = true
		case task.CurrentState == taskStateComplete:
			complete++
		case preRunningStates[task.CurrentState]:
			starting++
		}
	}

	switch {
	case len(newest) == 0:
		// Its tasks have aged out of Swarm's history: nothing runs, and nothing says it failed.
		return statusExited
	case running:
		return statusRunning
	case complete == len(newest):
		return statusComplete
	case starting > 0:
		return statusPending
	default:
		// Shut down or orphaned before finishing, and not failed: it ended without completing.
		return statusExited
	}
}

// newestAttempts is the newest task per slot, or per node for a global job.
//
// A replicated job's slot is read even when it is stored as unset: Swarm numbers a job's slots from
// 0, inventory stores slot 0 as NULL, and the common one-completion job runs every attempt in that
// slot. Treating a NULL as "no slot" would make each attempt its own, so a retry that succeeded
// would never replace the failure before it. A global-job task with no node is its own attempt.
func newestAttempts(tasks []*db.Task, byNode bool) []*db.Task {
	newest := map[string]*db.Task{}

	var order []string

	for _, task := range tasks {
		key := fmt.Sprintf("slot:%d", task.Slot.Int64)

		if byNode {
			key = "task:" + task.TaskID
			if task.NodeID.String != "" {
				key = "node:" + task.NodeID.String
			}
		}

		current, seen := newest[key]
		if !seen {
			order = append(order, key)
		}

		if !seen || newerAttempt(task, current) {
			newest[key] = task
		}
	}

	attempts := make([]*db.Task, 0, len(order))
	for _, key := range order {
		attempts = append(attempts, newest[key])
	}

	return attempts
}

// newerAttempt reports whether candidate was created after current. Swarm creates each attempt as a
// new task, so creation time orders them. A tie at the stored second is broken by the row ID, which
// is the order Runhold first saw the tasks in — not by the raft version, which an older task keeps
// raising with every status update after its replacement exists.
func newerAttempt(candidate, current *db.Task) bool {
	candidateAt, candidateOK := parseTaskTime(candidate.CreatedAt.String)
	currentAt, currentOK := parseTaskTime(current.CreatedAt.String)

	switch {
	case candidateOK && currentOK && !candidateAt.Equal(currentAt):
		return candidateAt.After(currentAt)
	case candidateOK != currentOK:
		return candidateOK
	default:
		return candidate.ID > current.ID
	}
}

func parseTaskTime(value string) (time.Time, bool) {
	parsed, err := time.Parse(time.RFC3339, value)

	return parsed, err == nil
}

// isJobMode reports whether a service runs to completion rather than staying up.
func isJobMode(svc *db.Service) bool {
	return strings.HasSuffix(svc.Mode, "-job")
}

// isGlobalMode reports whether a service runs one task per node rather than a replica count.
func isGlobalMode(svc *db.Service) bool {
	return strings.HasPrefix(svc.Mode, "global")
}

// applyImages reports either the one image every instance runs, or the fact that they disagree.
//
// A single imageRef cannot describe a group running two of them, and picking one — the first, the
// most common — would be a confident answer to a question with no answer. `mixed` says so, lists
// what is actually running, and blocks the refresh that would otherwise have no defined target.
func applyImages(wkl *workload, refs, digests []string) {
	uniqueRefs := uniqueSorted(refs)
	uniqueDigests := uniqueSorted(digests)

	if len(uniqueRefs) <= 1 && len(uniqueDigests) <= 1 {
		wkl.ImageState = imageUniform

		if len(uniqueRefs) == 1 {
			wkl.ImageRef = uniqueRefs[0]
		}

		if len(uniqueDigests) == 1 {
			wkl.ImageDigest = uniqueDigests[0]
		}

		return
	}

	wkl.ImageState = imageMixed
	wkl.ImageRefs = uniqueRefs
	wkl.ImageDigests = uniqueDigests
	wkl.Flags = appendUnique(wkl.Flags, "image-digest-drift")
}

// refreshBlockedReason states why a digest refresh is unavailable, or empty when it is available.
//
// The API shows it as a sentence of its own (QA-131), while the causes stay lower-case because
// maintenance embeds the same composecap reasons mid-line ("skipped: ..."). Capitalising here,
// once, covers the literals below, composecap's generated reasons and an agent's own alike.
func refreshBlockedReason(wkl *workload, lkp *lookups) string {
	return sentenceCase(refreshBlockedCause(wkl, lkp))
}

// sentenceCase upper-cases a reason's first letter and leaves the rest as written: a registry
// host or a quoted name later in the sentence keeps its own case.
func sentenceCase(reason string) string {
	first, size := utf8.DecodeRuneInString(reason)
	if size == 0 {
		return reason
	}

	return string(unicode.ToUpper(first)) + reason[size:]
}

func refreshBlockedCause(wkl *workload, lkp *lookups) string {
	switch {
	case wkl.Type != typeSwarm && wkl.Type != typeCompose:
		// A standalone container has no declared image to refresh against: nothing owns it, so
		// there is no declaration for a re-resolved digest to land in. Answered before any pin,
		// because unpinning it would not make a refresh possible (QA-98).
		return "unavailable — nothing declares a standalone container"
	case wkl.ImageState == imageMixed:
		return "the backing instances run different images; there is no single current digest to refresh"
	case wkl.Stale:
		return "an agent backing this workload is offline"
	case wkl.UpdateState == checkmodel.StatePinned:
		return "the image is digest-pinned; there is no mutable tag to re-resolve"
	case wkl.UpdateState == checkmodel.StateSemverPinned:
		return "the image is semver-pinned; a refresh needs an explicit override"
	case wkl.UpdateState == checkmodel.StateMonitor:
		return "this workload is monitor-only; Runhold reports its state without updating it"
	case wkl.UpdateState == checkmodel.StateMajorAvailable:
		// Not a refusal to do something possible: the workload is already current on its own
		// reference, and the newer major is a different reference. Only the deployment that
		// declares the image can move to it.
		return "already current on its reference; the newer major is informational — " +
			"adopting it is an IaC change"
	case wkl.Type == typeCompose:
		return composeRefreshBlockedReason(wkl, lkp)
	default:
		return ""
	}
}

// releaseFor projects a release row under the workload's own policy, which is what decides whether
// this workload is told about the release at all: the row is shared by everything running the
// reference, and they can disagree about wanting release detection.
func releaseFor(
	row *db.ImageReleaseCheck,
	rawLabels string,
	defaults labels.Defaults,
) *releaseview.ReleaseJSON {
	if row == nil {
		return nil
	}

	view := releaseview.Build(row, labels.Read(labels.DecodeJSON(rawLabels), defaults))

	return &view
}

// composeRefreshBlockedReason answers for a Compose workload, from what its own node reported.
//
// Capability is the agent's statement about itself, and the three ways it can be absent are three
// different answers rather than one: an agent too old to report is a permanent, actionable state
// (upgrade it), an agent that has not reported yet is transient and resolves on its own, and an
// agent that reported and said no has a reason worth showing. Collapsing them would tell an
// operator to fix something that is about to fix itself, or leave them waiting on something that
// never will.
func composeRefreshBlockedReason(wkl *workload, lkp *lookups) string {
	if len(wkl.AgentIDs) != 1 {
		// A Compose workload is scoped to one node by construction (see workloadid.Compose), so
		// this is a projection that no longer describes one workload rather than a state to act on.
		return "this workload's instances are not all on one node"
	}

	if wkl.registryHost == "" {
		// Permanent, and said as such: an image reference nothing can parse a registry out of will
		// not start working, and routing it through the capability answer would report it as
		// "waiting for the agent" forever.
		return "this workload's image reference names no usable registry"
	}

	availability, reason := composecap.TargetAvailability(
		lkp.composeQuery(wkl.AgentIDs[0], wkl.Project),
		composecap.Target{
			RegistryHost:        wkl.registryHost,
			AnonymouslyResolved: wkl.anonymouslyResolved,
		},
	)

	switch availability {
	case composecap.AvailabilityEligible:
		return ""
	case composecap.AvailabilityIneligible:
		if reason != "" {
			return reason
		}

		return "this node cannot refresh this Compose project"
	case composecap.AvailabilityUnsupported:
		return "this node's agent predates Compose refresh; upgrade the agent"
	case composecap.AvailabilityNotReported:
		return "this node's agent has not reported its Compose capability yet"
	default:
		return "this node's agent has not reported its Compose capability yet"
	}
}

// composeRefreshCommand is what a refresh of this workload would run.
//
// Rendered from the invocation its own node reported, through composecli's own argv builder — the
// same code the child process is started with — so the confirmation dialog and the operation cannot
// describe different things. The instance count is what is running now, which is what the refresh
// pins the service to.
func composeRefreshCommand(wkl *workload, lkp *lookups, running int64) []string {
	if len(wkl.AgentIDs) != 1 || running < 1 {
		return nil
	}

	return composeplan.Command(
		composeplan.ProjectInvocation(lkp.composeCapability[wkl.AgentIDs[0]], wkl.Project),
		wkl.Project,
		wkl.Name,
		int(running),
	)
}

func isComposeService(cont *db.Container) bool {
	return cont.ComposeProject.Valid && cont.ComposeProject.String != "" &&
		cont.ComposeService.Valid && cont.ComposeService.String != ""
}

// composeKey groups the containers of one Compose service during derivation.
//
// It is not the id a client sees: this is an internal grouping key, and it includes the agent
// because two nodes each running a project called "media" are running two unrelated projects.
func composeKey(cont *db.Container) string {
	return cont.AgentID.String + "\x00" + cont.ComposeProject.String + "\x00" +
		cont.ComposeService.String
}

func (l *lookups) nodeDisplay(nodeID string) string {
	if name, ok := l.nodeName[nodeID]; ok && name != "" {
		return name
	}

	return nodeID
}

func anyAgentOffline(agentIDs []string, lkp *lookups) bool {
	for _, agentID := range agentIDs {
		if lkp.agentStatus[agentID] == "offline" {
			return true
		}
	}

	return false
}

func appendUnique(values []string, value string) []string {
	if value == "" {
		return values
	}

	if slices.Contains(values, value) {
		return values
	}

	return append(values, value)
}

func uniqueSorted(values []string) []string {
	seen := make(map[string]bool, len(values))
	result := make([]string, 0, len(values))

	for _, value := range values {
		if value == "" || seen[value] {
			continue
		}

		seen[value] = true

		result = append(result, value)
	}

	sort.Strings(result)

	return result
}
