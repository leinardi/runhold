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

// Package imagecheck provides a controller-side engine that resolves remote image
// digests and computes the update state for each tracked Swarm service.
package imagecheck

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/eventbus"
	"github.com/leinardi/runhold/internal/image"
	"github.com/leinardi/runhold/internal/imagecheck/checkmodel"
	"github.com/leinardi/runhold/internal/labels"
	"github.com/leinardi/runhold/internal/logger"
	"github.com/leinardi/runhold/internal/metrics"
	"github.com/leinardi/runhold/internal/registry"
)

const (
	defaultPlatformOS   = "linux"
	defaultPlatformArch = "amd64"
	checkConcurrency    = 4
)

// Result is the outcome of checking one target's image.
type Result struct {
	// ServiceID and ServiceName carry the target's identity, which for a Compose workload is its
	// container's rather than a service's. The names are the Swarm-shaped ones this type has always
	// used; Phase 6.8 replaces them with the generic {targetType, targetId, targetName} triple that
	// the history and notification chains also move to.
	ServiceID     string
	ServiceName   string
	ImageRef      string
	ResolvedRef   string // ref actually used for registry resolution (may differ from ImageRef)
	Platform      string
	UpdateState   string
	PolicySource  string
	Reason        string
	RemoteDigest  string
	IndexDigest   string
	FailureClass  string
	FailureDetail string
	// Anonymous is true when a successful resolution (RemoteDigest set) matched no registry
	// credential. Meaningless on a failed check.
	Anonymous bool
	// SizeBytes is the registry-declared download size of this platform's image. Zero means the
	// check did not establish one, which is stored as unknown rather than as zero bytes.
	SizeBytes int64
	CheckedAt time.Time
	Decision  checkmodel.DecisionClass
}

// Summary aggregates the results of a CheckAll sweep.
type Summary struct {
	Checked         int
	Current         int
	UpdateAvailable int
	AuthFailed      int
	Pinned          int
	Monitor         int
	Results         []Result
}

// checkOutcome records what one service check established about its resolved reference: the
// platforms whose image_checks rows it just wrote, and whether that set is trustworthy evidence
// of what the service currently runs. CheckAll unions these across services to decide which
// cached platform rows are genuinely obsolete.
type checkOutcome struct {
	resolvedRef string
	platforms   []string
	// authoritative is false whenever anything left the platform set in doubt: an unparseable
	// image ref, platform inference that could not resolve every current task, or a failed
	// persist. Reconciliation then skips the whole resolved reference rather than deleting rows
	// on partial evidence.
	authoritative bool
}

// Queries is the persistence surface the engine needs. It is declared here, rather than the engine
// taking *db.Queries directly, so tests can interpose on the list-then-delete sequence platform
// reconciliation depends on and exercise a concurrent refresh landing between the two.
// *db.Queries satisfies it as-is.
type Queries interface {
	ListServices(ctx context.Context) ([]db.Service, error)
	// ListContainers supplies the Compose half of the target set. Compose workloads have no Swarm
	// task and no service row, so without this the engine could only ever answer for half of what
	// a v0.6 deployment runs.
	ListContainers(ctx context.Context) ([]db.Container, error)
	ListCurrentTasksByService(ctx context.Context, serviceID string) ([]db.Task, error)
	GetNodeByID(ctx context.Context, nodeID string) (*db.Node, error)
	UpsertImageCheck(ctx context.Context, params *db.UpsertImageCheckParams) error
	ListImageChecksForRef(ctx context.Context, imageRef string) ([]db.ImageCheck, error)
	DeleteImageCheckIfNotRefreshed(
		ctx context.Context,
		imageRef, platform string,
		notRefreshedSince int64,
	) error
	// ReleaseQueries is the release-detection half. It is a named interface of its own because
	// the two answer different questions: nothing on the digest path reads or writes what
	// release detection stores.
	ReleaseQueries
}

// Engine resolves remote image digests and computes update states for Swarm services.
type Engine struct {
	// ReleaseChecker answers the release question for the engine's targets. It is embedded so a
	// caller holding the engine still wires and runs release detection through it (SetTagLister,
	// CheckReleases, ...), while the tag listing, its cache, the version comparison and the
	// release notifications live in a type of their own.
	*ReleaseChecker

	queries  Queries
	registry registry.Client
	bus      *eventbus.Bus
	defaults labels.Defaults
}

// New creates an Engine.
// defaults are the controller-wide fallbacks for targets carrying no runhold.* policy labels:
// the update policy, and the release-detection policy release checks read.  The zero value means
// "no configured defaults", which leaves each policy at its own built-in default.
func New(
	queries Queries,
	regClient registry.Client,
	bus *eventbus.Bus,
	defaults labels.Defaults,
) *Engine {
	return &Engine{
		ReleaseChecker: newReleaseChecker(queries, bus, defaults),
		queries:        queries,
		registry:       regClient,
		bus:            bus,
		defaults:       defaults,
	}
}

// Defaults returns the controller-wide label defaults configured for this engine.
// Every caller that resolves a target's policy reads them from here, so the config keys behind
// them apply the same way wherever a policy is decided.
func (eng *Engine) Defaults() labels.Defaults {
	return eng.defaults
}

// CheckAll checks every tracked service concurrently and returns an aggregate summary.
// Individual registry failures are captured in Result.FailureClass and do not abort the sweep.
//
// Platform reconciliation is deliberately not done inline per service (unlike Check/CheckForce):
// with many services sharing a resolved reference, each one reconciling independently would
// re-list every service and re-infer its platforms to find siblings — O(N) work per service,
// O(N²) for the sweep. Instead each worker reports the platforms it actually persisted, those are
// unioned per resolved reference once the sweep finishes, and each distinct reference is reconciled
// exactly once. Building the union from what the workers really wrote — rather than from a platform
// snapshot taken before they ran — keeps reconciliation consistent with the rows now in the table
// even if inventory shifted mid-sweep.
func (eng *Engine) CheckAll(ctx context.Context) (Summary, error) {
	svcs, err := eng.queries.ListServices(ctx)
	if err != nil {
		return Summary{}, fmt.Errorf("list services: %w", err)
	}

	targets := make([]checkmodel.CheckTarget, 0, len(svcs))
	for idx := range svcs {
		targets = append(targets, checkmodel.TargetFromService(&svcs[idx]))
	}

	// Compose workloads are checked in the same sweep, from the same table image_checks is keyed
	// by. Leaving them out would mean a Compose service never has an image status at all, which is
	// the whole reason the engine stopped being typed on a Swarm service.
	targets = append(targets, containerTargets(ctx, eng.queries, eng.defaults)...)

	results, _, err := eng.sweep(ctx, targets, true)
	if err != nil {
		return Summary{}, err
	}

	sum := Summary{Checked: len(results), Results: results}

	for idx := range results {
		switch results[idx].UpdateState {
		case checkmodel.StateCurrent:
			sum.Current++
		case checkmodel.StateUpdateAvailable:
			sum.UpdateAvailable++
		case checkmodel.StateAuthFailed:
			sum.AuthFailed++
		case checkmodel.StatePinned, checkmodel.StateSemverPinned:
			sum.Pinned++
		case checkmodel.StateMonitor:
			sum.Monitor++
		}
	}

	return sum, nil
}

// CheckTargets checks the given targets as one sweep and answers one result per target, in order.
//
// It is CheckAll for a caller that chose the targets itself — the image scan, for the workloads
// that are not Swarm services — with CheckAll's two economies. Targets that ask the same question
// are checked once: the same resolved reference, platform set and policy, and the same running
// digests, since the answer compares those too. A registry that is refusing is then asked once
// per question rather than once per container, which is where amplification hurts, because the
// registry client caches successes but not failures. And nothing is reconciled: inline per target
// would re-list the fleet for every one, and after the sweep the platforms these targets run are
// not every platform their references are checked for. Obsolete rows wait for CheckAll.
//
// A target whose check failed outright carries the error beside its result.
func (eng *Engine) CheckTargets(
	ctx context.Context,
	targets []checkmodel.CheckTarget,
) ([]TargetCheck, error) {
	var (
		unique []checkmodel.CheckTarget
		byKey  = make(map[string]int, len(targets))
		index  = make([]int, len(targets))
	)

	for idx := range targets {
		key := questionKey(&targets[idx], eng.defaults)

		first, seen := byKey[key]
		if !seen {
			first = len(unique)
			byKey[key] = first

			unique = append(unique, targets[idx])
		}

		index[idx] = first
	}

	results, errs, err := eng.sweep(ctx, unique, false)
	if err != nil {
		return nil, err
	}

	checks := make([]TargetCheck, len(targets))

	for idx := range targets {
		result := results[index[idx]]
		result.ServiceID = targets[idx].ID
		result.ServiceName = targets[idx].Name

		checks[idx] = TargetCheck{Result: result, Err: errs[index[idx]]}
	}

	return checks, nil
}

// TargetCheck is one target's answer from CheckTargets.
type TargetCheck struct {
	Result Result
	// Err is the check's own failure, nil when it produced an answer — a registry error is an
	// answer, recorded in Result.
	Err error
}

// CheckByRef checks everything tracked whose ImageRef has the given ref's base reference -- Swarm
// services and Compose workloads alike. Registry errors are captured per-result; the returned error covers
// infrastructure failures.
//
// Both kinds, because this backs the per-image check on the Images tab and an image that only a
// Compose project runs would otherwise answer with nothing at all: the button would appear to work
// and do nothing.
func (eng *Engine) CheckByRef(ctx context.Context, imageRef string) ([]Result, error) {
	svcs, err := eng.queries.ListServices(ctx)
	if err != nil {
		return nil, fmt.Errorf("list services: %w", err)
	}

	targets := make([]checkmodel.CheckTarget, 0, len(svcs))

	for idx := range svcs {
		targets = append(targets, checkmodel.TargetFromService(&svcs[idx]))
	}

	targets = append(targets, containerTargets(ctx, eng.queries, eng.defaults)...)

	// One image is every spelling of its base reference — the Images tab's row — so a service whose
	// spec pins tag@digest is checked with the containers running the tag. Each target still checks
	// its own reference.
	row := image.BaseRefOf(imageRef)

	var results []Result

	for idx := range targets {
		if image.BaseRefOf(targets[idx].ImageRef) != row {
			continue
		}

		res, checkErr := eng.CheckImage(ctx, &targets[idx])
		if checkErr != nil {
			logger.L().Warn("image check by ref failed",
				slog.String("target", targets[idx].ID),
				slog.String("err", checkErr.Error()))
		}

		results = append(results, res)
	}

	return results, nil
}

// Check resolves the remote digest for one service and computes its update state.
// Registry errors are recorded in Result.FailureClass; the returned error covers
// infrastructure failures (e.g., DB unavailable, unparseable image ref).
func (eng *Engine) Check(ctx context.Context, svc *db.Service) (Result, error) {
	target := checkmodel.TargetFromService(svc)

	return eng.CheckImage(ctx, &target)
}

// CheckImage is Check for any target, Swarm service or not. Both paths run the same code from here
// down; what a Compose target brings instead of tasks is its own platform set.
func (eng *Engine) CheckImage(ctx context.Context, target *checkmodel.CheckTarget) (Result, error) {
	result, _, err := eng.checkTarget(ctx, target, checkOptions{reconcileInline: true})

	return result, err
}

// RecheckImage re-resolves a target's reference after a refresh changed what it runs, so the cached
// check holds the registry's current answer for the image that is now running.
//
// It is CheckImage with one difference, and the difference is why it exists: a platform the
// registry could not answer for this time persists nothing, so its last good row stands. A refresh
// that succeeded has just landed an image; a registry that is down a moment later must not make that
// image read as a registry failure everywhere until the next scan. Nothing is reconciled either —
// a re-check is one target's answer, not a sweep's account of every platform.
func (eng *Engine) RecheckImage(
	ctx context.Context,
	target *checkmodel.CheckTarget,
) (Result, error) {
	result, _, err := eng.checkTarget(ctx, target, checkOptions{keepLastGood: true})

	return result, err
}

// checkOptions is how one checkTarget call persists what it learns.
type checkOptions struct {
	// reconcileInline deletes the resolved reference's obsolete platform rows right after the
	// check, when the platform set it checked is authoritative.
	reconcileInline bool
	// keepLastGood persists nothing for a platform the registry failed for (RecheckImage).
	keepLastGood bool
}

// CheckForce resolves the remote digest for one service, bypassing the digest-pinned,
// semver-pinned, and runhold.update=disabled early exits that Check uses. Called by
// RefreshDigest when X-Runhold-Override is set so that force refresh actually reaches
// the registry. The aggregate Result.UpdateState is restored to the policy-gate state
// (StatePinned or StateMonitor) after resolution so the caller knows which gate was
// bypassed; per-platform image_checks rows record the live registry comparison result.
func (eng *Engine) CheckForce(ctx context.Context, svc *db.Service) (Result, error) {
	target := checkmodel.TargetFromService(svc)

	return eng.CheckImageForce(ctx, &target)
}

// CheckImageForce is CheckForce for any target.
func (eng *Engine) CheckImageForce(
	ctx context.Context,
	target *checkmodel.CheckTarget,
) (Result, error) {
	metrics.RecordImageScan()

	result := Result{
		ServiceID:   target.ID,
		ServiceName: target.Name,
		ImageRef:    target.ImageRef,
		ResolvedRef: target.ImageRef,
		CheckedAt:   time.Now().UTC(),
	}

	ref, parseErr := image.Parse(target.ImageRef)
	if parseErr != nil {
		return result, fmt.Errorf("parse image ref %q: %w", target.ImageRef, parseErr)
	}

	lblMap := labels.DecodeJSONStrict(target.Labels)
	policy := labels.Read(lblMap, eng.Defaults())
	result.PolicySource = string(policy.UpdateSource)

	resolveRef, resolvedRefStr := checkmodel.DetermineResolveRefForTarget(target, &policy, ref)
	result.ResolvedRef = resolvedRefStr

	// Note the policy gate that would normally short-circuit this service, so it can
	// be restored on the aggregate after resolution.
	var gateState string

	switch {
	case image.IsDigestPinned(resolveRef) && !resolveRef.HasTag:
		// Digest-only ref (repo/img@sha256:abc) — no mutable tag to resolve against.
		// Return early with a distinct failure class; the caller surfaces a clean error.
		if policy.UpdateSource != labels.SourceLabel {
			result.PolicySource = string(labels.SourceInferred)
		}

		result.UpdateState = checkmodel.StatePinned
		result.FailureClass = checkmodel.FailureClassDigestOnlyPinned
		result.Reason = "image is digest-pinned with no mutable tag; force refresh has no target"
		result.Decision = checkmodel.DecisionUnsafe
		_ = eng.persistCheck(ctx, &result, defaultPlatformOS+"/"+defaultPlatformArch)

		return result, nil

	case image.IsDigestPinned(resolveRef):
		// Swarm-resolved tag@sha256:old ref — has a mutable tag; proceed to resolution.
		if policy.UpdateSource != labels.SourceLabel {
			result.PolicySource = string(labels.SourceInferred)
		}

		gateState = checkmodel.StatePinned
		result.Reason = "image is digest-pinned with an immutable reference"

	// Before the semver pin, as checkService orders it: the gate restored afterwards is the one
	// the scheduled check reports.
	case policy.Update == labels.UpdateDisabled:
		gateState = checkmodel.StateMonitor
		result.Reason = checkmodel.ReasonUpdateDisabled

	case image.IsSemverPinned(resolveRef):
		if policy.UpdateSource != labels.SourceLabel {
			result.PolicySource = string(labels.SourceInferred)
		}

		gateState = checkmodel.StateSemverPinned
		result.Reason = fmt.Sprintf(
			"%q is a semver-pinned tag; same-reference digest refresh not applicable",
			resolveRef.Tag,
		)
	}

	infos, platformsAuthoritative := eng.platformsFor(ctx, target)

	aggregate, allPersisted := eng.resolvePerPlatform(
		ctx,
		target,
		&policy,
		resolveRef,
		infos,
		&result,
	)

	if platformsAuthoritative && allPersisted {
		eng.reconcilePlatforms(
			ctx,
			target.ID,
			aggregate.ResolvedRef,
			infos,
			result.CheckedAt.Unix(),
		)
	}

	// Restore the policy-gate state so RefreshDigest knows which gate was bypassed.
	// Only restore on successful resolution — registry failures keep their failure state.
	if gateState != "" && aggregate.FailureClass == "" {
		aggregate.UpdateState = gateState
	}

	aggregate.Decision = checkmodel.DecisionForState(aggregate.UpdateState, aggregate.Reason)

	return aggregate, nil
}

// sweep checks every target concurrently and answers each target's result and its own check error.
// A whole sweep — every target tracked, as CheckAll's is — then reconciles platform rows once per
// resolved reference (see CheckAll for why never inline).
func (eng *Engine) sweep(
	ctx context.Context,
	targets []checkmodel.CheckTarget,
	whole bool,
) ([]Result, []error, error) {
	// Captured before any check runs: reconciliation only deletes rows last written before the
	// sweep began, so a row written while it was running — by one of these workers, or by a
	// concurrent Check for a service this snapshot never saw — is never taken for a leftover.
	sweepStart := time.Now().UTC().Unix()

	results := make([]Result, len(targets))
	errs := make([]error, len(targets))
	outcomes := make([]checkOutcome, len(targets))

	grp, gCtx := errgroup.WithContext(ctx)
	grp.SetLimit(checkConcurrency)

	for idx := range targets {
		targetIdx := idx

		grp.Go(func() error {
			res, outcome, checkErr := eng.checkTarget(gCtx, &targets[targetIdx], checkOptions{})
			results[targetIdx] = res
			outcomes[targetIdx] = outcome
			errs[targetIdx] = checkErr

			if checkErr != nil {
				logger.L().Warn("image check failed",
					slog.String("target", targets[targetIdx].ID),
					slog.String("err", checkErr.Error()))
			}

			return nil
		})
	}

	waitErr := grp.Wait()
	if waitErr != nil {
		return nil, nil, fmt.Errorf("wait for check group: %w", waitErr)
	}

	// Only a sweep over everything tracked may judge a row obsolete: the union is the platforms
	// *these* targets run, and a target this sweep never saw — a Swarm service sharing the reference
	// on another platform — would lose its row to a sweep that had not asked about it.
	if !whole {
		return results, errs, nil
	}

	for resolvedRef, group := range platformGroupsFromOutcomes(outcomes) {
		eng.reconcilePlatformGroup(ctx, resolvedRef, group, sweepStart)
	}

	return results, errs, nil
}

// checkService is the shared implementation behind Check and CheckAll's per-service worker. When
// reconcileInline is true (the Check path) it reconciles this service's resolved reference
// on-demand, on the spot, looking up sibling services as needed. When false (the CheckAll path)
// reconciliation is skipped entirely — CheckAll unions the returned outcomes and reconciles each
// distinct resolved reference once, after every worker has finished.
//
// The returned checkOutcome reports the platforms whose image_checks rows this check actually
// wrote, which is what makes reconciliation safe for policy-gated services: a pinned, semver-pinned
// or update-disabled service records a single default-platform row regardless of what it runs on,
// so reporting its inferred running platforms instead would leave the row it just wrote outside
// the union and get it deleted immediately.
func (eng *Engine) checkTarget(
	ctx context.Context,
	target *checkmodel.CheckTarget,
	opts checkOptions,
) (Result, checkOutcome, error) {
	metrics.RecordImageScan()

	result := Result{
		ServiceID:   target.ID,
		ServiceName: target.Name,
		ImageRef:    target.ImageRef,
		ResolvedRef: target.ImageRef,
		CheckedAt:   time.Now().UTC(),
	}

	ref, parseErr := image.Parse(target.ImageRef)
	if parseErr != nil {
		return result,
			checkOutcome{resolvedRef: result.ResolvedRef},
			fmt.Errorf("parse image ref %q: %w", target.ImageRef, parseErr)
	}

	lblMap := labels.DecodeJSONStrict(target.Labels)
	policy := labels.Read(lblMap, eng.Defaults())
	result.PolicySource = string(policy.UpdateSource)

	// Determine the resolution target first — the label override (runhold.declared-image)
	// or the spec-level DeclaredImageRef can change whether the ref is pinned or floating.
	resolveRef, resolvedRefStr := checkmodel.DetermineResolveRefForTarget(target, &policy, ref)
	result.ResolvedRef = resolvedRefStr

	defaultPlatStr := defaultPlatformOS + "/" + defaultPlatformArch

	if image.IsDigestPinned(resolveRef) {
		if policy.UpdateSource != labels.SourceLabel {
			result.PolicySource = string(labels.SourceInferred)
		}

		result.UpdateState = checkmodel.StatePinned
		result.Reason = "image is digest-pinned with an immutable reference"
		result.Decision = checkmodel.DecisionForState(result.UpdateState, result.Reason)

		outcome := eng.gatedOutcome(ctx, &result, defaultPlatStr)

		return result, outcome, nil
	}

	// runhold.update=disabled outranks a semver-pinned tag (labels.md precedence): the operator
	// asked for no checks at all, and a pin reading would hide that the label is in force.
	if policy.Update == labels.UpdateDisabled {
		result.UpdateState = checkmodel.StateMonitor
		result.Reason = checkmodel.ReasonUpdateDisabled
		result.Decision = checkmodel.DecisionForState(result.UpdateState, result.Reason)

		outcome := eng.gatedOutcome(ctx, &result, defaultPlatStr)

		return result, outcome, nil
	}

	if image.IsSemverPinned(resolveRef) {
		if policy.UpdateSource != labels.SourceLabel {
			result.PolicySource = string(labels.SourceInferred)
		}

		result.UpdateState = checkmodel.StateSemverPinned
		result.Reason = fmt.Sprintf(
			"%q is a semver-pinned tag; same-reference digest refresh not applicable",
			resolveRef.Tag,
		)
		result.Decision = checkmodel.DecisionForState(result.UpdateState, result.Reason)

		outcome := eng.gatedOutcome(ctx, &result, defaultPlatStr)

		return result, outcome, nil
	}

	infos, platformsAuthoritative := eng.platformsFor(ctx, target)

	checkResult, allPersisted := eng.resolvePlatforms(ctx, &platformPass{
		target:       target,
		policy:       &policy,
		resolveRef:   resolveRef,
		infos:        infos,
		baseResult:   &result,
		keepLastGood: opts.keepLastGood,
	})

	outcome := checkOutcome{
		resolvedRef:   checkResult.ResolvedRef,
		platforms:     platformStrings(infos),
		authoritative: platformsAuthoritative && allPersisted,
	}

	if opts.reconcileInline && outcome.authoritative {
		eng.reconcilePlatforms(
			ctx,
			target.ID,
			checkResult.ResolvedRef,
			infos,
			result.CheckedAt.Unix(),
		)
	}

	return checkResult, outcome, nil
}

// gatedOutcome persists the single default-platform row a policy-gated service records and reports
// that platform — the one actually written — as the service's contribution to its resolved
// reference's platform union.
func (eng *Engine) gatedOutcome(
	ctx context.Context,
	result *Result,
	platform string,
) checkOutcome {
	persistErr := eng.persistCheck(ctx, result, platform)

	return checkOutcome{
		resolvedRef:   result.ResolvedRef,
		platforms:     []string{platform},
		authoritative: persistErr == nil,
	}
}

// isPolicyGated reports whether a service short-circuits before per-platform resolution and
// therefore records a single default-platform row. It must stay in step with checkService's three
// early-return gates (digest-pinned, semver-pinned, runhold.update=disabled), which keep their own
// branches there only because each reports a different state and reason.
func isPolicyGated(resolveRef image.Ref, policy *labels.Policy) bool {
	return image.IsDigestPinned(resolveRef) ||
		image.IsSemverPinned(resolveRef) ||
		policy.Update == labels.UpdateDisabled
}

func computeState(
	policy *labels.Policy,
	runningDigest string,
	remote *registry.RemoteDigest,
	imageRef string,
) (updateState, reason string) {
	if policy.Update == labels.UpdateMonitorOnly {
		return checkmodel.StateMonitor, "monitor-only policy; showing status without updating"
	}

	if checkmodel.RunningIsCurrent(runningDigest, remote.Digest, remote.IndexDigest) {
		return checkmodel.StateCurrent, "running digest matches the remote platform or index digest; image is up to date"
	}

	return checkmodel.StateUpdateAvailable, fmt.Sprintf(
		"%q is a floating tag; remote digest differs from running digest",
		imageRef,
	)
}
