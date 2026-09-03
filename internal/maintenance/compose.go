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

package maintenance

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"time"

	"github.com/leinardi/runhold/internal/audit"
	"github.com/leinardi/runhold/internal/composecap"
	"github.com/leinardi/runhold/internal/composeplan"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/dispatcher"
	"github.com/leinardi/runhold/internal/imagecheck"
	"github.com/leinardi/runhold/internal/imagestate"
	"github.com/leinardi/runhold/internal/labels"
	"github.com/leinardi/runhold/internal/logger"
	"github.com/leinardi/runhold/internal/transport/wire"
	"github.com/leinardi/runhold/internal/workloadid"
)

// composeTarget is one Compose workload the scheduler may act on: the running instances of one
// service, on the one node that owns them.
type composeTarget struct {
	agentID   string
	project   string
	service   string
	id        string
	instances []*db.Container
	// imageRef and imageDigest are what every instance runs. A group that disagreed about either is
	// not refreshable at all — there is no single digest to move — and is reported as such.
	imageRef    string
	imageDigest string
	platform    string
	mixed       bool
	// stopped is how many of the service's containers are not running. `up` would *start* those
	// rather than refresh them, which is a deployment rather than a digest refresh — and the agent
	// refuses the whole operation when it sees one.
	stopped int
	labels  string
}

// composeTargets groups this fleet's Compose containers into candidate workloads.
//
// Grouped by (agent, project, service) because that is what a Compose workload is: two nodes each
// running a project called "media" are running two unrelated projects, and acting on one because
// the other is eligible would refresh a deployment nobody asked about.
func composeTargets(containers []db.Container) []composeTarget {
	type key struct{ agentID, project, service string }

	backing := map[key][]*db.Container{}

	var order []key

	// One pass. Grouping used to re-scan the whole container slice per candidate, which is fine for
	// a handful of services and quadratic for a fleet — and this runs both per scheduled run and
	// per jobs-list request.
	for idx := range containers {
		cont := &containers[idx]

		if !cont.AgentID.Valid || cont.ComposeProject.String == "" ||
			cont.ComposeService.String == "" {
			continue
		}

		if !composeplan.IsBacking(cont) {
			continue
		}

		candidate := key{
			cont.AgentID.String,
			cont.ComposeProject.String,
			cont.ComposeService.String,
		}

		if _, seen := backing[candidate]; !seen {
			order = append(order, candidate)
		}

		backing[candidate] = append(backing[candidate], cont)
	}

	targets := make([]composeTarget, 0, len(order))

	for _, candidate := range order {
		target := composeTarget{
			agentID: candidate.agentID,
			project: candidate.project,
			service: candidate.service,
			id: workloadid.Compose(
				candidate.agentID, candidate.project, candidate.service),
		}

		// Two sets, and the difference between them is deliberate. The instances are what `up` is
		// pinned to, so they are the *running* ones. The fold is over every container backing the
		// service, stopped ones included, because that is what the projection reports mixed images,
		// platform and policy labels from — and a scheduler judging those from a narrower set would
		// dispatch a workload the console shows as refresh-blocked.
		target.instances = runningInstances(backing[candidate])
		target.fold(backing[candidate])

		targets = append(targets, target)
	}

	sort.Slice(targets, func(first, second int) bool {
		return targets[first].id < targets[second].id
	})

	return targets
}

// fold reduces the service's containers to what they agree on.
func (t *composeTarget) fold(backing []*db.Container) {
	t.stopped = len(backing) - len(t.instances)

	for _, cont := range backing {
		platform := ""
		if cont.PlatformOS.Valid && cont.PlatformArch.Valid {
			platform = cont.PlatformOS.String + "/" + cont.PlatformArch.String
		}

		digest := ""
		if cont.ImageDigest.Valid {
			digest = cont.ImageDigest.String
		}

		// Labels are adopted from whichever container has them rather than from the first one
		// listed: they are the project's declaration and identical across a service's containers,
		// but the engine reports none for some, and a seed with none would leave the policy — a
		// semver pin, `runhold.update=disabled`, a declared-image override — unread.
		if t.labels == "" && cont.Labels.Valid {
			t.labels = cont.Labels.String
		}

		if t.imageRef == "" {
			t.imageRef, t.imageDigest, t.platform = cont.ImageRef, digest, platform

			continue
		}

		if t.imageRef != cont.ImageRef || t.imageDigest != digest {
			t.mixed = true
		}

		if t.platform != platform {
			t.platform = ""
		}
	}
}

// runningInstances is the subset `up` is pinned to: what is actually running now.
func runningInstances(backing []*db.Container) []*db.Container {
	instances := make([]*db.Container, 0, len(backing))

	for _, cont := range backing {
		if composeplan.IsInstance(cont) {
			instances = append(instances, cont)
		}
	}

	return instances
}

// evaluateComposeTargets runs the Compose half of a digest-refresh job.
//
// Sequential rather than concurrent, unlike the Swarm half: a Compose refresh is a child process on
// a node that may run for minutes and holds that node's Compose CLI while it does, so firing several
// at once would put an agent under a load nobody asked for. The job's concurrency setting is about
// registry checks, not about how many `compose up` runs one node should host at a time.
func (rn *Runner) evaluateComposeTargets(
	ctx context.Context,
	job *JobDefinition,
	dryRun bool,
	actor string,
) ([]TargetResult, RunSummary, error) {
	inputs, err := rn.composeInputs(ctx)
	if err != nil {
		return nil, RunSummary{}, err
	}

	var (
		results []TargetResult
		summary RunSummary
	)

	for idx := range inputs.targets {
		if ctx.Err() != nil {
			// One refresh can take minutes, so a long fleet outlives more than one cron tick. The
			// job lock already keeps the next tick from overlapping this run; stopping here keeps a
			// canceled controller from dispatching into its own shutdown.
			break
		}

		target := &inputs.targets[idx]

		if !matchesLabels(parseJSONLabels(target.labels),
			job.Targets.ComposeContainers.IncludeLabels,
			job.Targets.ComposeContainers.ExcludeLabels) {
			continue
		}

		result := rn.evaluateComposeTarget(ctx, inputs, target, dryRun, actor)

		results = append(results, result)
		summary.Scanned++

		switch result.Result {
		case resultUpdated, resultWouldRefresh:
			summary.Updated++
		case resultSkipped:
			summary.Skipped++
		case resultFailed:
			summary.Failed++
		}
	}

	//nolint:nilerr // the loop's ctx check is a stopping condition, not an error this run reports:
	// what it evaluated before the cancellation is still what it did.
	return results, summary, nil
}

// composeInputs is everything the Compose half reads, fetched once per run rather than per target.
type composeInputs struct {
	targets       []composeTarget
	capabilities  map[string]*composecap.Capability
	reportSession map[string]string
	protocol      map[string]int
	checksByRef   map[string][]db.ImageCheck
	defaults      labels.Defaults
}

func (rn *Runner) composeInputs(ctx context.Context) (*composeInputs, error) {
	containers, err := rn.queries.ListContainers(ctx)
	if err != nil {
		return nil, fmt.Errorf("list containers: %w", err)
	}

	agents, err := rn.queries.ListAgents(ctx)
	if err != nil {
		return nil, fmt.Errorf("list agents: %w", err)
	}

	checks, err := rn.queries.ListImageChecks(ctx)
	if err != nil {
		return nil, fmt.Errorf("list image checks: %w", err)
	}

	inputs := &composeInputs{
		targets:       composeTargets(containers),
		capabilities:  composeplan.Capabilities(agents),
		reportSession: make(map[string]string, len(agents)),
		protocol:      make(map[string]int, len(agents)),
		checksByRef:   make(map[string][]db.ImageCheck, len(checks)),
		defaults:      rn.imageDefaults(),
	}

	for idx := range agents {
		inputs.protocol[agents[idx].AgentID] = agents[idx].ProtocolVersion

		if agents[idx].ComposeCapabilitySession.Valid {
			inputs.reportSession[agents[idx].AgentID] = agents[idx].ComposeCapabilitySession.String
		}
	}

	for idx := range checks {
		inputs.checksByRef[checks[idx].ImageRef] = append(
			inputs.checksByRef[checks[idx].ImageRef], checks[idx])
	}

	return inputs, nil
}

// evaluateComposeTarget decides one Compose workload's fate, and dispatches when it may.
//
// Every refusal is a recorded skip with its reason rather than a silent omission: a scheduled run
// that quietly passed over half the fleet would look identical to one where everything was already
// current.
func (rn *Runner) evaluateComposeTarget(
	ctx context.Context,
	inputs *composeInputs,
	target *composeTarget,
	dryRun bool,
	actor string,
) TargetResult {
	start := time.Now()

	line := newTargetResult(TargetRef{
		Type: audit.TargetComposeService,
		ID:   target.id,
		Name: target.project + "/" + target.service,
	}, target.imageRef)

	line.OldDigest = target.imageDigest

	finish := func(result, detail string) TargetResult {
		line.Result = result
		line.Detail = detail
		line.DurationMS = time.Since(start).Milliseconds()

		return line
	}

	if target.mixed {
		return finish(resultSkipped,
			"skipped: the instances run different images; there is no single digest to refresh")
	}

	if target.stopped > 0 {
		// `up` would start a stopped instance rather than refresh it, so the agent refuses the whole
		// operation when it sees one. Said here, with the reason, rather than dispatched and refused.
		return finish(resultSkipped,
			"skipped: not every instance is running, and a refresh must not start one")
	}

	state, reason := composeImageState(inputs, target)
	if state != imagecheck.StateUpdateAvailable {
		return finish(resultSkipped, "skipped: "+skipReason(state, reason))
	}

	// The checks are the resolved reference's; the host is the running one's. See RegistryFacts:
	// the pull contacts the registry the container's own image names, whatever a declared-image
	// override pointed the check at.
	facts, ok := composeplan.RegistryFacts(
		inputs.checksByRef[composeResolvedRef(inputs, target)],
		target.imageRef,
		target.platform,
	)
	if !ok || target.platform == "" {
		return finish(resultSkipped,
			"skipped: the engine did not report one platform and registry for this workload")
	}

	availability, availabilityReason := composecap.TargetAvailability(
		composecap.Query{
			ProtocolVersion: inputs.protocol[target.agentID],
			Capability:      inputs.capabilities[target.agentID],
			ReportSession:   inputs.reportSession[target.agentID],
			CurrentSession:  rn.currentSession(target.agentID),
			ProjectName:     target.project,
		},
		composecap.Target{
			RegistryHost:        facts.RegistryHost,
			AnonymouslyResolved: facts.AnonymouslyResolved,
		},
	)
	if availability != composecap.AvailabilityEligible {
		return finish(
			resultSkipped,
			"skipped: "+availabilityDetail(availability, availabilityReason),
		)
	}

	// A quarantined target's last mutation may still be running on the node, so the next tick must
	// not fire a second `compose up` alongside it. The scheduler is the most likely source of that:
	// it retries on a timer with no human in the loop.
	if quarantine, blocked := rn.quarantineReason(
		ctx, string(audit.TargetComposeService), target.id,
	); blocked {
		return finish(resultSkipped, quarantineSkipDetail(quarantine))
	}

	if dryRun {
		return finish(resultWouldRefresh, "would refresh to the digest the tag now resolves to")
	}

	return rn.applyComposeTarget(ctx, target, facts, actor, finish)
}

// applyComposeTarget dispatches the refresh and records what it did.
func (rn *Runner) applyComposeTarget(
	ctx context.Context,
	target *composeTarget,
	facts composeplan.Facts,
	actor string,
	finish func(result, detail string) TargetResult,
) TargetResult {
	startedAt := time.Now().UTC()

	result, err := rn.refresher.dispatchCompose(ctx, &dispatcher.Options{
		AgentID:    target.agentID,
		Action:     wire.ActionComposeDigestRefresh,
		TargetID:   target.id,
		TargetType: audit.TargetComposeService,
		TargetName: target.project + "/" + target.service,
		NodeID:     nodeOf(target.instances[0]),
		ComposeRefresh: &wire.ComposeRefreshRequest{
			Version: wire.ComposeRefreshRequestVersion,
			Project: target.project,
			Service: target.service,
			Binding: composeplan.Binding(target.instances[0], facts),
		},
		Timeout:                   dispatcher.ComposeRefreshTimeout,
		QuarantineOnIndeterminate: true,
	})

	recordErr := rn.refresher.RecordDispatch(ctx, &DispatchRecord{
		Target: TargetRef{
			Type: audit.TargetComposeService,
			ID:   target.id,
			Name: target.project + "/" + target.service,
		},
		ImageRef:  target.imageRef,
		OldDigest: target.imageDigest,
		Actor:     actor,
		StartedAt: startedAt,
		Result:    result,
		Err:       err,
	})
	if recordErr != nil {
		logger.L().Warn("record compose refresh history",
			slog.String("target_id", target.id),
			slog.String("err", recordErr.Error()))
	}

	outcome := OutcomeOfDispatch(result, err)

	switch {
	case errors.Is(err, dispatcher.ErrTargetBusy),
		errors.Is(err, dispatcher.ErrTargetQuarantined):
		// The target became blocked between resolution and dispatch. Nothing was dispatched, so
		// this is a skip, not a failure — reporting it as failed would page someone over a working
		// guard.
		return finish(resultSkipped, "skipped: "+err.Error())
	case NeedsAttention(outcome):
		return finish(resultFailed, composeAttentionDetail(outcome, result))
	case outcome == OutcomeSkipped:
		// Two very different skips share this outcome, and the report has to say which: the agent
		// found nothing to do, or it refused to run at all. Calling a refusal "already current"
		// would describe a workload that may be arbitrarily stale as up to date — and would
		// contradict the history row this same operation just wrote.
		return finish(resultSkipped, composeSkipDetail(result.ComposeRefresh))
	default:
		line := finish(resultUpdated, "refreshed to new digest")
		if compose := result.ComposeRefresh; compose != nil {
			line.NewDigest = compose.Digest
		}

		return line
	}
}

// composeAttentionDetail says what happened to a refresh that needs looking at, from the agent's own
// closed vocabulary — never from CLI output, which never leaves the node.
func composeAttentionDetail(outcome string, result wire.ActionResultPayload) string {
	if compose := result.ComposeRefresh; compose != nil && compose.Cause != "" {
		return outcome + ": " + compose.Cause
	}

	switch outcome {
	case OutcomeTimeout:
		return "outcome unknown: the refresh may or may not have taken effect"
	case OutcomePartial:
		return "partially applied: some instances refreshed and some did not"
	default:
		return "the refresh did not happen"
	}
}

// composeImageState is what the image policy says about this workload, read the same way every
// other surface reads it.
func composeImageState(
	inputs *composeInputs,
	target *composeTarget,
) (state, reason string) {
	checkTarget := composeCheckTarget(target)

	check := imagestate.WorstCheck(
		inputs.checksByRef[imagestate.ResolvedRefForTarget(&checkTarget, inputs.defaults)])

	// No release row: a refresh evaluation is a digest question. Whether a newer major exists
	// changes nothing it decides — Runhold cannot adopt one — and reading it here would put an
	// informational state on a record about a mutation.
	state, _, reason = imagestate.DeriveForTarget(&checkTarget, check, nil, inputs.defaults)

	return state, reason
}

func composeResolvedRef(inputs *composeInputs, target *composeTarget) string {
	checkTarget := composeCheckTarget(target)

	return imagestate.ResolvedRefForTarget(&checkTarget, inputs.defaults)
}

func composeCheckTarget(target *composeTarget) imagecheck.CheckTarget {
	return imagecheck.CheckTarget{
		ID:            target.id,
		Name:          target.project + "/" + target.service,
		ImageRef:      target.imageRef,
		RunningDigest: target.imageDigest,
		Labels:        target.labels,
	}
}

// skipReason turns an image state into the sentence a run report carries.
func skipReason(state, reason string) string {
	if reason != "" {
		return reason
	}

	if state == "" {
		return "no image check has resolved this workload's image yet"
	}

	return "image state is " + state
}

// availabilityDetail turns a capability answer into the sentence a run report carries.
func availabilityDetail(availability composecap.Availability, reason string) string {
	switch availability {
	case composecap.AvailabilityIneligible:
		if reason != "" {
			return reason
		}

		return "this node cannot refresh this Compose project"
	case composecap.AvailabilityUnsupported:
		return "this node's agent predates Compose refresh; upgrade the agent"
	case composecap.AvailabilityNotReported:
		return "this node's agent has not reported its Compose capability yet"
	case composecap.AvailabilityEligible:
		// Never reached: the caller only asks when the answer was not eligible. Answered honestly
		// anyway, so a future caller that asks unconditionally cannot be told the opposite.
		return "this node can refresh this Compose project"
	default:
		return "this node's agent has not reported its Compose capability yet"
	}
}

func nodeOf(cont *db.Container) string {
	if cont.NodeID.Valid {
		return cont.NodeID.String
	}

	return ""
}

func parseJSONLabels(raw string) map[string]string {
	if raw == "" {
		return nil
	}

	var lbls map[string]string

	_ = json.Unmarshal([]byte(raw), &lbls)

	return lbls
}
