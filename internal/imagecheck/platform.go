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

package imagecheck

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/leinardi/runhold/internal/eventbus"
	"github.com/leinardi/runhold/internal/image"
	"github.com/leinardi/runhold/internal/imagecheck/checkmodel"
	"github.com/leinardi/runhold/internal/labels"
	"github.com/leinardi/runhold/internal/logger"
	"github.com/leinardi/runhold/internal/registry"
)

// Priority levels for statePriority. Higher = more actionable / worse state.
const (
	prioFailure         = 5
	prioUpdateAvailable = 4
	prioMajorAvailable  = 3
	prioCurrent         = 2
	prioMonitor         = 1
	prioPinned          = 0
)

// platformInfo bundles a node's platform with the running digest reported by that node's task.
// The running digest is used for per-platform current/update-available comparison so that
// mixed-architecture services are compared correctly per node rather than against the
// single service-level digest.
type platformInfo struct {
	platform      registry.Platform
	runningDigest string
}

// platformStrings renders a platform set as the "os/arch" strings used as image_checks keys.
func platformStrings(infos []platformInfo) []string {
	platforms := make([]string, 0, len(infos))
	for _, info := range infos {
		platforms = append(platforms, info.platform.String())
	}

	return platforms
}

// resolvePerPlatform resolves and persists a check result for every platform in infos. The
// returned bool reports whether every platform's image_checks row was persisted successfully;
// callers must gate reconciliation on it — reconciling against a resolvedRef whose current-platform
// rows didn't all make it to the DB would let reconciliation delete rows for platforms that are
// actually still current but simply weren't (yet) written.
func (eng *Engine) resolvePerPlatform(
	ctx context.Context,
	target *checkmodel.CheckTarget,
	policy *labels.Policy,
	resolveRef image.Ref,
	infos []platformInfo,
	baseResult *Result,
) (Result, bool) {
	return eng.resolvePlatforms(ctx, &platformPass{
		target:     target,
		policy:     policy,
		resolveRef: resolveRef,
		infos:      infos,
		baseResult: baseResult,
	})
}

// platformPass is one resolvePlatforms call: the target, how it resolves, the platforms to resolve
// it for, and whether a platform the registry failed for may be persisted at all.
type platformPass struct {
	target     *checkmodel.CheckTarget
	policy     *labels.Policy
	resolveRef image.Ref
	infos      []platformInfo
	baseResult *Result
	// keepLastGood is RecheckImage's rule: a platform whose resolution failed persists nothing and
	// announces nothing, so its last good row stands.
	keepLastGood bool
}

// recordPlatform persists one platform's result and announces it, reporting whether the row was
// written. Under keepLastGood a platform the registry failed for is neither persisted nor announced:
// a re-check that learned nothing must not turn the image a refresh just landed into a failure state
// on every surface until the next scan, so the last good row stands and the failure is only logged.
func (eng *Engine) recordPlatform(
	ctx context.Context,
	pass *platformPass,
	platResult *Result,
	platform string,
) bool {
	if pass.keepLastGood && platResult.FailureClass != "" {
		logger.L().Warn("image re-check failed; the last check stands",
			slog.String("image", pass.target.ImageRef),
			slog.String("platform", platform),
			slog.String("failure_class", platResult.FailureClass))

		return false
	}

	persistErr := eng.persistCheck(ctx, platResult, platform)

	eng.bus.Publish(eventbus.Event{
		Type:    eventbus.EventImageCheckCompleted,
		Payload: *platResult,
	})

	if platResult.FailureClass == checkmodel.FailureClassAuth {
		eng.bus.Publish(eventbus.Event{
			Type: eventbus.EventRegistryAuthFailed,
			Payload: map[string]string{
				"imageRef": pass.target.ImageRef,
				"registry": pass.resolveRef.Registry,
			},
		})
	}

	return persistErr == nil
}

// resolvePlatforms is resolvePerPlatform with every input named.
func (eng *Engine) resolvePlatforms(ctx context.Context, pass *platformPass) (Result, bool) {
	target, policy, resolveRef, infos, baseResult := pass.target, pass.policy, pass.resolveRef,
		pass.infos, pass.baseResult
	aggregate := *baseResult
	aggregate.UpdateState = ""
	allPersisted := true

	for _, info := range infos {
		platResult := *baseResult
		platResult.Platform = info.platform.String()

		remote, resolveErr := eng.registry.ResolveDigest(ctx, resolveRef, info.platform)
		if resolveErr != nil {
			failClass := classifyFailure(resolveErr)
			platResult.FailureClass = failClass
			platResult.FailureDetail = resolveErr.Error()
			platResult.UpdateState = checkmodel.FailureState(failClass)
			platResult.Reason = checkmodel.FailureReason(failClass, resolveRef.Registry)
		} else {
			platResult.RemoteDigest = remote.Digest
			platResult.IndexDigest = remote.IndexDigest
			platResult.Anonymous = remote.Anonymous
			platResult.SizeBytes = remote.SizeBytes
			// Compare against the per-platform running digest from the task; fall back to
			// the service-level digest when no task digest is available.
			runningDigest := info.runningDigest
			if runningDigest == "" {
				runningDigest = target.RunningDigest
			}

			platResult.UpdateState, platResult.Reason = computeState(
				policy,
				runningDigest,
				&remote,
				target.ImageRef,
			)
		}

		if !eng.recordPlatform(ctx, pass, &platResult, info.platform.String()) {
			allPersisted = false
		}

		if statePriority(platResult.UpdateState) > statePriority(aggregate.UpdateState) {
			aggregate.UpdateState = platResult.UpdateState
			aggregate.Platform = platResult.Platform
			aggregate.RemoteDigest = platResult.RemoteDigest
			aggregate.IndexDigest = platResult.IndexDigest
			aggregate.Anonymous = platResult.Anonymous
			// The size belongs to the platform whose digest this aggregate reports, and travels
			// with it for the same reason: reporting one platform's digest beside another's size
			// would describe an image nobody runs.
			aggregate.SizeBytes = platResult.SizeBytes
			aggregate.FailureClass = platResult.FailureClass
			aggregate.FailureDetail = platResult.FailureDetail
			aggregate.Reason = platResult.Reason
		}
	}

	aggregate.Decision = checkmodel.DecisionForState(aggregate.UpdateState, aggregate.Reason)

	return aggregate, allPersisted
}

// inferPlatformsOrDefault resolves the platform set to check a service against, falling back to a
// single default platform when inference fails outright. The returned bool reports whether that
// set is the service's authoritative current platform set — false when inference failed, and also
// when it succeeded but could not resolve every running task. Callers must not reconcile (delete
// cached platform rows) against a set that isn't authoritative.
func (eng *Engine) platformsFor(
	ctx context.Context,
	target *checkmodel.CheckTarget,
) ([]platformInfo, bool) {
	// A target that knows its own platforms is taken at its word: a container runs on exactly one
	// node, whose platform the agent collected with it, and there are no tasks to infer from.
	if len(target.Platforms) > 0 {
		infos := make([]platformInfo, 0, len(target.Platforms))
		for _, supplied := range target.Platforms {
			infos = append(infos, platformInfo{
				platform:      supplied.Platform,
				runningDigest: supplied.RunningDigest,
			})
		}

		return infos, target.PlatformsComplete
	}

	infos, complete, err := eng.inferPlatforms(ctx, target.ID)
	if err != nil {
		logger.L().Warn("platform inference failed; using default",
			slog.String("service", target.ID),
			slog.String("err", err.Error()))

		return []platformInfo{{
			platform:      registry.Platform{OS: defaultPlatformOS, Arch: defaultPlatformArch},
			runningDigest: target.RunningDigest,
		}}, false
	}

	return infos, complete
}

// inferPlatforms derives the platform set a service currently runs on from its running tasks and
// the nodes hosting them.
//
// The returned bool reports whether every current task was resolved to a platform. A task with no
// node ID, a node lookup that failed, or a node whose OS/arch has not been collected yet is
// skipped — the platform set is then a subset of what the service actually runs, not the whole
// truth. Callers may still check the platforms that were resolved, but reconciliation must never
// delete rows against an incomplete set: the very task that could not be resolved may be the only
// thing keeping some platform's row current, and deleting it would discard live state.
func (eng *Engine) inferPlatforms(
	ctx context.Context,
	serviceID string,
) (infos []platformInfo, complete bool, err error) {
	tasks, err := eng.queries.ListCurrentTasksByService(ctx, serviceID)
	if err != nil {
		return nil, false, fmt.Errorf("list tasks for service %q: %w", serviceID, err)
	}

	seen := make(map[string]struct{})
	complete = true

	for idx := range tasks {
		nodeID := tasks[idx].NodeID

		if !nodeID.Valid || nodeID.String == "" {
			complete = false

			continue
		}

		node, nodeErr := eng.queries.GetNodeByID(ctx, nodeID.String)
		if nodeErr != nil {
			complete = false

			continue
		}

		if node.OS == "" || node.Arch == "" {
			complete = false

			continue
		}

		// Normalised before it is keyed: a node reporting x86_64 and one reporting amd64 run the
		// same platform, and only the OCI spelling matches a manifest in the index.
		platform := registry.NormalizePlatform(node.OS, node.Arch)

		key := platform.String()
		if _, dup := seen[key]; dup {
			continue
		}

		seen[key] = struct{}{}

		infos = append(infos, platformInfo{
			platform:      platform,
			runningDigest: tasks[idx].ImageDigest.String,
		})
	}

	if len(infos) == 0 {
		return nil, false, fmt.Errorf( //nolint:err113 // dynamic service ID; no static sentinel needed here
			"no running tasks with node platform data for service %q",
			serviceID,
		)
	}

	return infos, complete, nil
}

// statePriority returns a numeric priority so that the worst (most actionable) state wins
// when aggregating results across multiple platforms. Higher = higher priority.
func statePriority(state string) int {
	switch state {
	case checkmodel.StateAuthFailed,
		checkmodel.StateForbidden,
		checkmodel.StateRegistryError,
		checkmodel.StateManifestMismatch,
		checkmodel.StateNoCredential:
		return prioFailure
	case checkmodel.StateUpdateAvailable:
		return prioUpdateAvailable
	case checkmodel.StateMajorAvailable:
		// Above current, because there is something to tell the operator; below
		// update-available, because that one has an action behind it and this one does not.
		return prioMajorAvailable
	case checkmodel.StateCurrent:
		return prioCurrent
	case checkmodel.StateMonitor:
		return prioMonitor
	case checkmodel.StatePinned, checkmodel.StateSemverPinned:
		return prioPinned
	default:
		return -1
	}
}

// platformUnion is the union of every tracked service's currently-running platforms for one
// resolved reference, plus whether that union is known complete. Reconciliation must never delete
// rows against an incomplete union — an omitted platform would look obsolete when it's actually
// still in use by a service discovery simply failed to observe.
type platformUnion struct {
	platforms map[string]struct{}
	complete  bool
}

// platformGroupsFromOutcomes unions, per resolved reference, the platforms each service check
// actually persisted during a CheckAll sweep. A single non-authoritative outcome marks the whole
// reference incomplete: platforms are shared state, so one service whose current set is in doubt
// makes every deletion for that reference unsafe.
func platformGroupsFromOutcomes(outcomes []checkOutcome) map[string]*platformUnion {
	groups := make(map[string]*platformUnion)

	for idx := range outcomes {
		outcome := &outcomes[idx]
		if outcome.resolvedRef == "" {
			continue
		}

		group, ok := groups[outcome.resolvedRef]
		if !ok {
			group = &platformUnion{platforms: make(map[string]struct{}), complete: true}
			groups[outcome.resolvedRef] = group
		}

		if !outcome.authoritative {
			group.complete = false
		}

		for _, platform := range outcome.platforms {
			group.platforms[platform] = struct{}{}
		}
	}

	return groups
}

// addComposePlatforms unions the platforms of every Compose target that resolves to resolvedRef,
// and reports whether that set is trustworthy.
//
// Without this, reconciliation is asymmetric: a Compose target never deletes anything, but a
// service sharing its resolved reference would delete the Compose rows, because they sit outside a
// union computed from services alone. The status of a Compose workload would then vanish on every
// sweep and come back on the next one.
//
// A container whose platform was never collected makes the union untrustworthy rather than absent:
// the row it wrote is under the default platform, and it cannot be told apart from a row nothing
// owns any more.
func (eng *Engine) addComposePlatforms(
	ctx context.Context,
	resolvedRef string,
	shared map[string]struct{},
) bool {
	containers, err := eng.queries.ListContainers(ctx)
	if err != nil {
		logger.L().Warn("list containers for platform reconciliation failed",
			slog.String("image", resolvedRef),
			slog.String("err", err.Error()))

		return false
	}

	complete := true

	for idx := range containers {
		cont := &containers[idx]

		if !checkableContainer(cont) {
			continue
		}

		target := checkmodel.TargetFromContainer(cont)

		parsed, parseErr := image.Parse(target.ImageRef)
		if parseErr != nil {
			if target.ImageRef == resolvedRef {
				complete = false
			}

			continue
		}

		policy := labels.Read(labels.DecodeNullJSONStrict(cont.Labels), eng.Defaults())

		otherResolveRef, otherResolvedRef := checkmodel.DetermineResolveRefForTarget(
			&target,
			&policy,
			parsed,
		)
		if otherResolvedRef != resolvedRef {
			continue
		}

		// A policy-gated target records one default-platform row whatever it runs on, exactly as a
		// gated service does.
		if isPolicyGated(otherResolveRef, &policy) {
			shared[defaultPlatformOS+"/"+defaultPlatformArch] = struct{}{}

			continue
		}

		if len(target.Platforms) == 0 || !target.PlatformsComplete {
			// The row it wrote is under the default platform, and the set is a guess: keep the
			// platform, and say the union cannot be trusted for deletions.
			shared[defaultPlatformOS+"/"+defaultPlatformArch] = struct{}{}
			complete = false

			continue
		}

		for _, supplied := range target.Platforms {
			shared[supplied.Platform.String()] = struct{}{}
		}
	}

	return complete
}

// sharedResolvedRefPlatforms returns the union of currently-running platforms for every tracked
// service other than excludeServiceID whose resolved reference matches resolvedRef. Used by
// reconcilePlatforms so a service's reconciliation never deletes an image_checks row that another
// service still depends on. Errors and per-service inference failures are skipped rather than
// aborting the whole scan — a service reconcilePlatforms can't see is treated the same as a
// service that genuinely doesn't share this resolvedRef, which only makes reconciliation more
// conservative (skips a delete), never destructive.
// The returned bool reports whether discovery was complete: false means either ListServices
// failed, or some sibling that genuinely shares resolvedRef couldn't have its platforms inferred —
// in both cases the caller must not trust shared as an exhaustive list of currently-used platforms.
func (eng *Engine) sharedResolvedRefPlatforms(
	ctx context.Context,
	excludeServiceID string,
	resolvedRef string,
) (map[string]struct{}, bool) {
	shared := make(map[string]struct{})

	svcs, err := eng.queries.ListServices(ctx)
	if err != nil {
		logger.L().Warn("list services for platform reconciliation failed",
			slog.String("image", resolvedRef),
			slog.String("err", err.Error()))

		return shared, false
	}

	complete := eng.addComposePlatforms(ctx, resolvedRef, shared)

	for idx := range svcs {
		other := &svcs[idx]
		if other.ServiceID == excludeServiceID {
			continue
		}

		ref, parseErr := image.Parse(other.ImageRef)
		if parseErr != nil {
			// An unparseable ref can still name this resolved reference verbatim, and its
			// resolution target can't be derived — don't claim a complete picture.
			if other.ImageRef == resolvedRef {
				complete = false
			}

			continue
		}

		lblMap := labels.DecodeNullJSONStrict(other.Labels)
		policy := labels.Read(lblMap, eng.Defaults())

		otherResolveRef, otherResolvedRef := checkmodel.DetermineResolveRef(other, &policy, ref)
		if otherResolvedRef != resolvedRef {
			continue
		}

		// A policy-gated sibling records exactly one default-platform row no matter which
		// platforms it runs on, so that row — not its running platform set — is what it
		// contributes. Using its inferred platforms here would leave the row it actually wrote
		// outside the union and delete it.
		if isPolicyGated(otherResolveRef, &policy) {
			shared[defaultPlatformOS+"/"+defaultPlatformArch] = struct{}{}

			continue
		}

		otherInfos, otherComplete, inferErr := eng.inferPlatforms(ctx, other.ServiceID)
		if inferErr != nil || !otherComplete {
			complete = false
		}

		if inferErr != nil {
			continue
		}

		for _, info := range otherInfos {
			shared[info.platform.String()] = struct{}{}
		}
	}

	return shared, complete
}
