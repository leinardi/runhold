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
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/eventbus"
	"github.com/leinardi/runhold/internal/image"
	"github.com/leinardi/runhold/internal/labels"
	"github.com/leinardi/runhold/internal/logger"
	"github.com/leinardi/runhold/internal/metrics"
	"github.com/leinardi/runhold/internal/registry"
)

// Update-state vocabulary — mirrors the UpdateBadge.vue state set in the frontend.
const (
	StateCurrent          = "current"
	StateUpdateAvailable  = "update-available"
	StatePinned           = "pinned"        // digest-only pin (repo/img@sha256:…) — force refresh not applicable
	StateSemverPinned     = "semver-pinned" // tag-addressable semver pin (img:1.2) — force refresh resolves the tag
	StateMonitor          = "monitor"
	StateAuthFailed       = "auth-failed"
	StateForbidden        = "forbidden"
	StateRegistryError    = "registry-error"
	StateManifestMismatch = "manifest-mismatch"
	// StateNoCredential means the registry rejected an anonymous request and no credential is
	// configured for that host — a configuration gap, distinct from StateAuthFailed (a matched
	// credential that the registry still rejected). See images.md §9.10.2.
	StateNoCredential = "no-credential" //nolint:gosec // state name, not a credential value
)

// reasonUpdateDisabled is the reason string stored when update checks are
// disabled via the runhold.update=disabled label.
const reasonUpdateDisabled = "update checks disabled by runhold.update=disabled label"

// FailureClassDigestOnlyPinned is set by CheckForce when the image ref is a
// digest-only pin (repo/img@sha256:…) with no mutable tag to resolve.
// The caller uses this to return a clean "digest_only_pinned" 409 rather than
// the generic no_remote_digest path.
const FailureClassDigestOnlyPinned = "digest_only_pinned"

// DecisionClass classifies the policy decision for an image check per the §9.6 taxonomy.
type DecisionClass string

const (
	// DecisionApplied means a same-reference digest refresh was dispatched successfully.
	// Set at the action layer (refresh-digest endpoint), not by the check engine.
	DecisionApplied DecisionClass = "applied"
	// DecisionAllowed means auto-refresh is allowed; the update has not yet been executed.
	DecisionAllowed DecisionClass = "allowed"
	// DecisionBlocked means policy prevents the update (e.g. semver-pinned without override).
	DecisionBlocked DecisionClass = "blocked"
	// DecisionInformational means no update action is available (current or monitor-only).
	DecisionInformational DecisionClass = "informational"
	// DecisionUnknown means a registry error prevented a definitive decision.
	DecisionUnknown DecisionClass = "unknown"
	// DecisionSkipped means update checks are explicitly disabled.
	DecisionSkipped DecisionClass = "skipped"
	// DecisionUnsafe means the image is digest-only pinned; force refresh has no target.
	DecisionUnsafe DecisionClass = "unsafe"
)

// Failure class strings returned by classifyFailure and stored in image_update_history.
const (
	failureClassAuth             = "auth"
	failureClassForbidden        = "forbidden"
	failureClassManifestMismatch = "manifest_mismatch"
	failureClassNotFound         = "not_found"
	failureClassRateLimited      = "rate_limited"
	failureClassTLS              = "tls"
	failureClassTransport        = "transport"
	failureClassNoCredential     = "no_credential" //nolint:gosec // failure-class name, not a credential value
)

const (
	defaultPlatformOS   = "linux"
	defaultPlatformArch = "amd64"
	checkConcurrency    = 4
)

// Priority levels for statePriority. Higher = more actionable / worse state.
const (
	prioFailure         = 4
	prioUpdateAvailable = 3
	prioCurrent         = 2
	prioMonitor         = 1
	prioPinned          = 0
)

// Result is the outcome of checking one service's image.
type Result struct {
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
	CheckedAt time.Time
	Decision  DecisionClass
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

// platformInfo bundles a node's platform with the running digest reported by that node's task.
// The running digest is used for per-platform current/update-available comparison so that
// mixed-architecture services are compared correctly per node rather than against the
// single service-level digest.
type platformInfo struct {
	platform      registry.Platform
	runningDigest string
}

// Queries is the persistence surface the engine needs. It is declared here, rather than the engine
// taking *db.Queries directly, so tests can interpose on the list-then-delete sequence platform
// reconciliation depends on and exercise a concurrent refresh landing between the two.
// *db.Queries satisfies it as-is.
type Queries interface {
	ListServices(ctx context.Context) ([]db.Service, error)
	ListCurrentTasksByService(ctx context.Context, serviceID string) ([]db.Task, error)
	GetNodeByID(ctx context.Context, nodeID string) (*db.Node, error)
	UpsertImageCheck(ctx context.Context, params *db.UpsertImageCheckParams) error
	ListImageChecksForRef(ctx context.Context, imageRef string) ([]db.ImageCheck, error)
	DeleteImageCheckIfNotRefreshed(
		ctx context.Context,
		imageRef, platform string,
		notRefreshedSince int64,
	) error
}

// Engine resolves remote image digests and computes update states for Swarm services.
type Engine struct {
	queries       Queries
	registry      registry.Client
	bus           *eventbus.Bus
	defaultPolicy labels.UpdatePolicy
}

// New creates an Engine.
// defaultPolicy is the controller-wide fallback for services without a runhold.update label.
// Pass labels.UpdateUnspecified (empty string) for the default behavior.
func New(
	queries Queries,
	regClient registry.Client,
	bus *eventbus.Bus,
	defaultPolicy labels.UpdatePolicy,
) *Engine {
	return &Engine{
		queries:       queries,
		registry:      regClient,
		bus:           bus,
		defaultPolicy: defaultPolicy,
	}
}

// Defaults returns the controller-wide label defaults configured for this engine.
func (eng *Engine) Defaults() labels.Defaults {
	return labels.Defaults{Update: eng.defaultPolicy}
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

	// Captured before any check runs: reconciliation only deletes rows last written before the
	// sweep began, so a row written while it was running — by one of these workers, or by a
	// concurrent Check for a service this snapshot never saw — is never taken for a leftover.
	sweepStart := time.Now().UTC().Unix()

	results := make([]Result, len(svcs))
	outcomes := make([]checkOutcome, len(svcs))

	grp, gCtx := errgroup.WithContext(ctx)
	grp.SetLimit(checkConcurrency)

	for idx := range svcs {
		svcIdx := idx

		grp.Go(func() error {
			res, outcome, checkErr := eng.checkService(gCtx, &svcs[svcIdx], false)
			results[svcIdx] = res
			outcomes[svcIdx] = outcome

			if checkErr != nil {
				logger.L().Warn("image check failed",
					slog.String("service", svcs[svcIdx].ServiceID),
					slog.String("err", checkErr.Error()))
			}

			return nil
		})
	}

	waitErr := grp.Wait()
	if waitErr != nil {
		return Summary{}, fmt.Errorf("wait for check group: %w", waitErr)
	}

	for resolvedRef, group := range platformGroupsFromOutcomes(outcomes) {
		eng.reconcilePlatformGroup(ctx, resolvedRef, group, sweepStart)
	}

	sum := Summary{Checked: len(results), Results: results}

	for idx := range results {
		switch results[idx].UpdateState {
		case StateCurrent:
			sum.Current++
		case StateUpdateAvailable:
			sum.UpdateAvailable++
		case StateAuthFailed:
			sum.AuthFailed++
		case StatePinned, StateSemverPinned:
			sum.Pinned++
		case StateMonitor:
			sum.Monitor++
		}
	}

	return sum, nil
}

// CheckByRef checks all tracked services whose ImageRef matches the given ref.
// Registry errors are captured per-result; the returned error covers infrastructure failures.
func (eng *Engine) CheckByRef(ctx context.Context, imageRef string) ([]Result, error) {
	svcs, err := eng.queries.ListServices(ctx)
	if err != nil {
		return nil, fmt.Errorf("list services: %w", err)
	}

	var results []Result

	for idx := range svcs {
		if svcs[idx].ImageRef != imageRef {
			continue
		}

		res, checkErr := eng.Check(ctx, &svcs[idx])
		if checkErr != nil {
			logger.L().Warn("image check by ref failed",
				slog.String("service", svcs[idx].ServiceID),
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
	result, _, err := eng.checkService(ctx, svc, true)

	return result, err
}

// CheckForce resolves the remote digest for one service, bypassing the digest-pinned,
// semver-pinned, and runhold.update=disabled early exits that Check uses. Called by
// RefreshDigest when X-Runhold-Override is set so that force refresh actually reaches
// the registry. The aggregate Result.UpdateState is restored to the policy-gate state
// (StatePinned or StateMonitor) after resolution so the caller knows which gate was
// bypassed; per-platform image_checks rows record the live registry comparison result.
func (eng *Engine) CheckForce(ctx context.Context, svc *db.Service) (Result, error) {
	metrics.RecordImageScan()

	result := Result{
		ServiceID:   svc.ServiceID,
		ServiceName: svc.Name,
		ImageRef:    svc.ImageRef,
		ResolvedRef: svc.ImageRef,
		CheckedAt:   time.Now().UTC(),
	}

	ref, parseErr := image.Parse(svc.ImageRef)
	if parseErr != nil {
		return result, fmt.Errorf("parse image ref %q: %w", svc.ImageRef, parseErr)
	}

	lblMap := parseLabels(svc.Labels)
	policy := labels.Read(lblMap, eng.Defaults())
	result.PolicySource = string(policy.UpdateSource)

	resolveRef, resolvedRefStr := DetermineResolveRef(svc, &policy, ref)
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

		result.UpdateState = StatePinned
		result.FailureClass = FailureClassDigestOnlyPinned
		result.Reason = "image is digest-pinned with no mutable tag; force refresh has no target"
		result.Decision = DecisionUnsafe
		_ = eng.persistCheck(ctx, &result, defaultPlatformOS+"/"+defaultPlatformArch)

		return result, nil

	case image.IsDigestPinned(resolveRef):
		// Swarm-resolved tag@sha256:old ref — has a mutable tag; proceed to resolution.
		if policy.UpdateSource != labels.SourceLabel {
			result.PolicySource = string(labels.SourceInferred)
		}

		gateState = StatePinned
		result.Reason = "image is digest-pinned with an immutable reference"

	case image.IsSemverPinned(resolveRef):
		if policy.UpdateSource != labels.SourceLabel {
			result.PolicySource = string(labels.SourceInferred)
		}

		gateState = StateSemverPinned
		result.Reason = fmt.Sprintf(
			"%q is a semver-pinned tag; same-reference digest refresh not applicable",
			resolveRef.Tag,
		)

	case policy.Update == labels.UpdateDisabled:
		gateState = StateMonitor
		result.Reason = reasonUpdateDisabled
	}

	infos, platformsAuthoritative := eng.inferPlatformsOrDefault(ctx, svc)

	aggregate, allPersisted := eng.resolvePerPlatform(ctx, svc, &policy, resolveRef, infos, &result)

	if platformsAuthoritative && allPersisted {
		eng.reconcilePlatforms(
			ctx,
			svc.ServiceID,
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

	aggregate.Decision = DecisionForState(aggregate.UpdateState, aggregate.Reason)

	return aggregate, nil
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
func (eng *Engine) checkService(
	ctx context.Context,
	svc *db.Service,
	reconcileInline bool,
) (Result, checkOutcome, error) {
	metrics.RecordImageScan()

	result := Result{
		ServiceID:   svc.ServiceID,
		ServiceName: svc.Name,
		ImageRef:    svc.ImageRef,
		ResolvedRef: svc.ImageRef,
		CheckedAt:   time.Now().UTC(),
	}

	ref, parseErr := image.Parse(svc.ImageRef)
	if parseErr != nil {
		return result,
			checkOutcome{resolvedRef: result.ResolvedRef},
			fmt.Errorf("parse image ref %q: %w", svc.ImageRef, parseErr)
	}

	lblMap := parseLabels(svc.Labels)
	policy := labels.Read(lblMap, eng.Defaults())
	result.PolicySource = string(policy.UpdateSource)

	// Determine the resolution target first — the label override (runhold.declared-image)
	// or the spec-level DeclaredImageRef can change whether the ref is pinned or floating.
	resolveRef, resolvedRefStr := DetermineResolveRef(svc, &policy, ref)
	result.ResolvedRef = resolvedRefStr

	defaultPlatStr := defaultPlatformOS + "/" + defaultPlatformArch

	if image.IsDigestPinned(resolveRef) {
		if policy.UpdateSource != labels.SourceLabel {
			result.PolicySource = string(labels.SourceInferred)
		}

		result.UpdateState = StatePinned
		result.Reason = "image is digest-pinned with an immutable reference"
		result.Decision = DecisionForState(result.UpdateState, result.Reason)

		outcome := eng.gatedOutcome(ctx, &result, defaultPlatStr)

		return result, outcome, nil
	}

	if image.IsSemverPinned(resolveRef) {
		if policy.UpdateSource != labels.SourceLabel {
			result.PolicySource = string(labels.SourceInferred)
		}

		result.UpdateState = StateSemverPinned
		result.Reason = fmt.Sprintf(
			"%q is a semver-pinned tag; same-reference digest refresh not applicable",
			resolveRef.Tag,
		)
		result.Decision = DecisionForState(result.UpdateState, result.Reason)

		outcome := eng.gatedOutcome(ctx, &result, defaultPlatStr)

		return result, outcome, nil
	}

	if policy.Update == labels.UpdateDisabled {
		result.UpdateState = StateMonitor
		result.Reason = reasonUpdateDisabled
		result.Decision = DecisionForState(result.UpdateState, result.Reason)

		outcome := eng.gatedOutcome(ctx, &result, defaultPlatStr)

		return result, outcome, nil
	}

	infos, platformsAuthoritative := eng.inferPlatformsOrDefault(ctx, svc)

	checkResult, allPersisted := eng.resolvePerPlatform(
		ctx,
		svc,
		&policy,
		resolveRef,
		infos,
		&result,
	)

	outcome := checkOutcome{
		resolvedRef:   checkResult.ResolvedRef,
		platforms:     platformStrings(infos),
		authoritative: platformsAuthoritative && allPersisted,
	}

	if reconcileInline && outcome.authoritative {
		eng.reconcilePlatforms(
			ctx,
			svc.ServiceID,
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

// platformStrings renders a platform set as the "os/arch" strings used as image_checks keys.
func platformStrings(infos []platformInfo) []string {
	platforms := make([]string, 0, len(infos))
	for _, info := range infos {
		platforms = append(platforms, info.platform.String())
	}

	return platforms
}

// DetermineResolveRef picks the image reference to use for registry digest resolution.
// Priority: runhold.declared-image label > DeclaredImageRef from spec > ImageRef.
// This must be called before any pin/semver checks so that label overrides can affect
// the pin decision (e.g., a semver-pinned ImageRef with a floating declared-image label
// should still be resolved against the floating tag).
//
// Exported so API handlers reconstructing display state from cached check data (services and
// images handlers) can derive the same registry host actually used for resolution — svc.ImageRef
// alone can name the wrong host when a declared-image override points somewhere else, which would
// otherwise make a no-credential failure's host-naming message misleading.
func DetermineResolveRef(
	svc *db.Service,
	policy *labels.Policy,
	defaultRef image.Ref,
) (resolveRef image.Ref, resolvedRefStr string) {
	if policy.DeclaredImage != "" {
		labelRef, parseErr := image.Parse(policy.DeclaredImage)
		if parseErr == nil {
			return labelRef, policy.DeclaredImage
		}

		logger.L().
			Warn("runhold.declared-image label could not be parsed; falling back to ImageRef",
				slog.String("service", svc.ServiceID),
				slog.String("declared", policy.DeclaredImage),
				slog.String("err", parseErr.Error()))
	}

	if svc.DeclaredImageRef.Valid && svc.DeclaredImageRef.String != "" {
		declaredRef, parseErr := image.Parse(svc.DeclaredImageRef.String)
		if parseErr == nil {
			return declaredRef, svc.DeclaredImageRef.String
		}
	}

	return defaultRef, svc.ImageRef
}

// resolvePerPlatform resolves and persists a check result for every platform in infos. The
// returned bool reports whether every platform's image_checks row was persisted successfully;
// callers must gate reconciliation on it — reconciling against a resolvedRef whose current-platform
// rows didn't all make it to the DB would let reconciliation delete rows for platforms that are
// actually still current but simply weren't (yet) written.
func (eng *Engine) resolvePerPlatform(
	ctx context.Context,
	svc *db.Service,
	policy *labels.Policy,
	resolveRef image.Ref,
	infos []platformInfo,
	baseResult *Result,
) (Result, bool) {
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
			platResult.UpdateState = FailureState(failClass)
			platResult.Reason = FailureReason(failClass, resolveRef.Registry)
		} else {
			platResult.RemoteDigest = remote.Digest
			platResult.IndexDigest = remote.IndexDigest
			platResult.Anonymous = remote.Anonymous
			// Compare against the per-platform running digest from the task; fall back to
			// the service-level digest when no task digest is available.
			runningDigest := info.runningDigest
			if runningDigest == "" {
				runningDigest = svc.ImageDigest.String
			}

			platResult.UpdateState, platResult.Reason = computeState(
				policy,
				runningDigest,
				remote.Digest,
				svc.ImageRef,
			)
		}

		persistErr := eng.persistCheck(ctx, &platResult, info.platform.String())
		if persistErr != nil {
			allPersisted = false
		}

		eng.bus.Publish(eventbus.Event{
			Type:    eventbus.EventImageCheckCompleted,
			Payload: platResult,
		})

		if platResult.FailureClass == failureClassAuth {
			eng.bus.Publish(eventbus.Event{
				Type: eventbus.EventRegistryAuthFailed,
				Payload: map[string]string{
					"imageRef": svc.ImageRef,
					"registry": resolveRef.Registry,
				},
			})
		}

		if statePriority(platResult.UpdateState) > statePriority(aggregate.UpdateState) {
			aggregate.UpdateState = platResult.UpdateState
			aggregate.Platform = platResult.Platform
			aggregate.RemoteDigest = platResult.RemoteDigest
			aggregate.IndexDigest = platResult.IndexDigest
			aggregate.Anonymous = platResult.Anonymous
			aggregate.FailureClass = platResult.FailureClass
			aggregate.FailureDetail = platResult.FailureDetail
			aggregate.Reason = platResult.Reason
		}
	}

	aggregate.Decision = DecisionForState(aggregate.UpdateState, aggregate.Reason)

	return aggregate, allPersisted
}

func computeState(
	policy *labels.Policy,
	runningDigest, remoteDigest, imageRef string,
) (updateState, reason string) {
	if policy.Update == labels.UpdateMonitorOnly {
		return StateMonitor, "monitor-only policy; showing status without updating"
	}

	if runningDigest != "" && runningDigest == remoteDigest {
		return StateCurrent, "running digest matches remote digest; image is up to date"
	}

	return StateUpdateAvailable, fmt.Sprintf(
		"%q is a floating tag; remote digest differs from running digest",
		imageRef,
	)
}

// inferPlatformsOrDefault resolves the platform set to check a service against, falling back to a
// single default platform when inference fails outright. The returned bool reports whether that
// set is the service's authoritative current platform set — false when inference failed, and also
// when it succeeded but could not resolve every running task. Callers must not reconcile (delete
// cached platform rows) against a set that isn't authoritative.
func (eng *Engine) inferPlatformsOrDefault(
	ctx context.Context,
	svc *db.Service,
) ([]platformInfo, bool) {
	infos, complete, err := eng.inferPlatforms(ctx, svc.ServiceID)
	if err != nil {
		logger.L().Warn("platform inference failed; using default",
			slog.String("service", svc.ServiceID),
			slog.String("err", err.Error()))

		return []platformInfo{{
			platform:      registry.Platform{OS: defaultPlatformOS, Arch: defaultPlatformArch},
			runningDigest: svc.ImageDigest.String,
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

		key := node.OS + "/" + node.Arch
		if _, dup := seen[key]; dup {
			continue
		}

		seen[key] = struct{}{}

		infos = append(infos, platformInfo{
			platform:      registry.Platform{OS: node.OS, Arch: node.Arch},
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
	case StateAuthFailed,
		StateForbidden,
		StateRegistryError,
		StateManifestMismatch,
		StateNoCredential:
		return prioFailure
	case StateUpdateAvailable:
		return prioUpdateAvailable
	case StateCurrent:
		return prioCurrent
	case StateMonitor:
		return prioMonitor
	case StatePinned, StateSemverPinned:
		return prioPinned
	default:
		return -1
	}
}

// persistCheck keys the image_checks row by result.ResolvedRef, not result.ImageRef: ResolvedRef
// is what was actually resolved and checked against the registry (DetermineResolveRef — a
// runhold.declared-image label or DeclaredImageRef spec override can point a service's declared
// ImageRef at a different image entirely). Two services that happen to declare the same ImageRef
// but carry different overrides must not collapse onto one cached row — that would let one
// service's credentialed/anonymous/failure state silently overwrite the other's. ResolvedRef
// always falls back to ImageRef when no override applies, so unoverridden services key exactly
// as before.
// persistCheck returns the upsert error (in addition to logging it) so callers that reconcile
// obsolete image_checks rows immediately afterward can skip reconciliation when persistence
// failed — a failed upsert must never be treated as evidence that a platform is no longer current.
func (eng *Engine) persistCheck(ctx context.Context, result *Result, platform string) error {
	nowUnix := result.CheckedAt.Unix()

	params := &db.UpsertImageCheckParams{
		ImageRef:    result.ResolvedRef,
		Platform:    platform,
		LastCheckAt: nowUnix,
	}

	if result.RemoteDigest != "" {
		params.RemoteDigest = sql.NullString{String: result.RemoteDigest, Valid: true}
		params.LastSuccessAt = sql.NullInt64{Int64: nowUnix, Valid: true}
		params.Anonymous = result.Anonymous
	}

	if result.IndexDigest != "" {
		params.IndexDigest = sql.NullString{String: result.IndexDigest, Valid: true}
	}

	if result.FailureClass != "" {
		params.FailureClass = sql.NullString{String: result.FailureClass, Valid: true}
		params.FailureDetail = sql.NullString{String: result.FailureDetail, Valid: true}
	}

	upsertErr := eng.queries.UpsertImageCheck(ctx, params)
	if upsertErr != nil {
		logger.L().Warn("persist image check failed",
			slog.String("image", result.ImageRef),
			slog.String("err", upsertErr.Error()))

		return fmt.Errorf("persist image check: %w", upsertErr)
	}

	return nil
}

// reconcilePlatforms deletes any image_checks row for resolvedRef whose platform is not among
// infos — the platforms this scan actually just checked — unioned with the platforms of every
// other service that currently resolves to the same resolvedRef. image_checks rows are keyed by
// (resolvedRef, platform) only, with no per-service ownership, so two services that happen to
// share a resolved reference (same image, or one service's runhold.declared-image override
// pointing at what another already runs) read and write the same rows. Reconciling against only
// the calling service's own platform set would let each service's check delete the other's
// still-current platform row — e.g. service A on amd64 and service B on arm64 sharing one
// resolved ref would each see the other's platform as "not among infos" and delete it. Without
// this reconciliation entirely, a platform a service no longer runs (e.g. after migrating fully
// off arm64 to amd64) keeps whatever it last recorded forever: nothing ever updates or removes
// that row, so a stale failure on a now-irrelevant platform would permanently outrank the active
// platform's current, genuinely up-to-date success (worstCheck/applyCheckData always let any
// recorded failure win). Called only when infos came from a real inferPlatforms success — never
// its single-default-platform fallback, which is a guess made when the true current platform set
// could not be determined and must not be treated as authoritative for deciding what to delete.
// notRefreshedSince is the moment this check began: rows refreshed at or after it — by this very
// check, or by another one running concurrently — are never deleted. See
// deleteObsoletePlatformRows.
func (eng *Engine) reconcilePlatforms(
	ctx context.Context,
	excludeServiceID string,
	resolvedRef string,
	infos []platformInfo,
	notRefreshedSince int64,
) {
	current := make(map[string]struct{}, len(infos))
	for _, info := range infos {
		current[info.platform.String()] = struct{}{}
	}

	shared, complete := eng.sharedResolvedRefPlatforms(ctx, excludeServiceID, resolvedRef)
	if !complete {
		// A ListServices failure, or an inference failure for a sibling that genuinely shares
		// resolvedRef, means the discovered platform set is missing evidence — not "empty by
		// fact". Treating that as authoritative would delete rows for platforms that are
		// actually still current. Skip this cycle entirely; a later, complete scan will catch up.
		logger.L().Warn("skipping platform reconciliation: sibling platform discovery incomplete",
			slog.String("image", resolvedRef))

		return
	}

	for platform := range shared {
		current[platform] = struct{}{}
	}

	eng.deleteObsoletePlatformRows(ctx, resolvedRef, current, notRefreshedSince)
}

// deleteObsoletePlatformRows removes every image_checks row for resolvedRef whose platform is not
// in current, skipping any row refreshed at or after notRefreshedSince — the moment the calling
// operation began.
//
// The staleness predicate is evaluated inside the DELETE rather than against the listed rows: the
// list is a snapshot, and a check running alongside this one can refresh a row after it was listed
// and judged obsolete. Filtering in Go would decide on that stale snapshot and then delete
// unconditionally, discarding the fresh state; letting SQLite re-check last_check_at as part of the
// delete makes the decision and the delete a single atomic step.
//
// last_check_at has one-second granularity, so a row written in the same second the operation
// started is treated as fresh and kept — erring toward keeping live state rather than deleting it.
func (eng *Engine) deleteObsoletePlatformRows(
	ctx context.Context,
	resolvedRef string,
	current map[string]struct{},
	notRefreshedSince int64,
) {
	existing, err := eng.queries.ListImageChecksForRef(ctx, resolvedRef)
	if err != nil {
		logger.L().Warn("list image checks for platform reconciliation failed",
			slog.String("image", resolvedRef),
			slog.String("err", err.Error()))

		return
	}

	for idx := range existing {
		platform := existing[idx].Platform

		_, stillCurrent := current[platform]
		if stillCurrent {
			continue
		}

		delErr := eng.queries.DeleteImageCheckIfNotRefreshed(
			ctx,
			resolvedRef,
			platform,
			notRefreshedSince,
		)
		if delErr != nil {
			logger.L().Warn("delete obsolete platform check failed",
				slog.String("image", resolvedRef),
				slog.String("platform", platform),
				slog.String("err", delErr.Error()))
		}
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

// reconcilePlatformGroup deletes any image_checks row for resolvedRef whose platform is not in
// group.platforms — the union of the platforms every service sharing that reference just wrote,
// assembled by platformGroupsFromOutcomes. Skips deletion entirely when group.complete is false,
// so incomplete platform discovery (a service whose platforms couldn't be fully inferred, or one
// that failed to persist its current-platform rows) is never treated as authoritative.
//
// notRefreshedSince fences the sweep against checks racing alongside it: only rows last written
// before the sweep began can be deleted, so a row a concurrent Check persisted mid-sweep — for a
// service that wasn't in this sweep's snapshot, and therefore contributed nothing to the union —
// survives instead of being deleted as an apparent leftover.
func (eng *Engine) reconcilePlatformGroup(
	ctx context.Context,
	resolvedRef string,
	group *platformUnion,
	notRefreshedSince int64,
) {
	if !group.complete {
		logger.L().Warn("skipping platform reconciliation: platform discovery incomplete",
			slog.String("image", resolvedRef))

		return
	}

	eng.deleteObsoletePlatformRows(ctx, resolvedRef, group.platforms, notRefreshedSince)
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

	complete := true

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

		lblMap := parseLabels(other.Labels)
		policy := labels.Read(lblMap, eng.Defaults())

		otherResolveRef, otherResolvedRef := DetermineResolveRef(other, &policy, ref)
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

func parseLabels(raw sql.NullString) map[string]string {
	if !raw.Valid || raw.String == "" {
		return nil
	}

	var lblMap map[string]string

	jsonErr := json.Unmarshal([]byte(raw.String), &lblMap)
	if jsonErr != nil {
		return nil
	}

	return lblMap
}

func classifyFailure(err error) string {
	switch {
	case errors.Is(err, registry.ErrNoCredential):
		return failureClassNoCredential
	case errors.Is(err, registry.ErrAuthFailed):
		return failureClassAuth
	case errors.Is(err, registry.ErrForbidden):
		return failureClassForbidden
	case errors.Is(err, registry.ErrNotFound):
		return failureClassNotFound
	case errors.Is(err, registry.ErrRateLimited):
		return failureClassRateLimited
	case errors.Is(err, registry.ErrTLS):
		return failureClassTLS
	case errors.Is(err, registry.ErrManifestMismatch):
		return failureClassManifestMismatch
	default:
		return failureClassTransport
	}
}

// FailureState maps a classified failure class to an update-state constant.
func FailureState(failureClass string) string {
	switch failureClass {
	case failureClassNoCredential:
		return StateNoCredential
	case failureClassAuth:
		return StateAuthFailed
	case failureClassForbidden:
		return StateForbidden
	case failureClassManifestMismatch:
		return StateManifestMismatch
	default: // not_found, rate_limited, tls, transport
		return StateRegistryError
	}
}

// DecisionForState derives the DecisionClass from an update state and reason string.
// Callers outside this package (e.g., API handlers) use this to populate the decision
// field on list responses derived from cached check data.
// Note: DecisionApplied is never returned here — it is set by the action layer (refresh-digest)
// on history entries where the dispatch succeeded.
func DecisionForState(state, reason string) DecisionClass {
	switch state {
	case StateCurrent:
		return DecisionInformational
	case StateUpdateAvailable:
		return DecisionAllowed
	case StatePinned:
		return DecisionUnsafe
	case StateSemverPinned:
		return DecisionBlocked
	case StateMonitor:
		if reason == reasonUpdateDisabled {
			return DecisionSkipped
		}

		return DecisionInformational
	case StateAuthFailed,
		StateForbidden,
		StateRegistryError,
		StateManifestMismatch,
		StateNoCredential:
		return DecisionUnknown
	default:
		return DecisionUnknown
	}
}

// FailureReason returns an operator-facing explanation for a classified failure. host names the
// registry the check was resolved against; it is only used by the no_credential class, whose
// message must name the host so the fix is obvious without cross-referencing anything else
// (images.md §9.10.2).
func FailureReason(failureClass, host string) string {
	switch failureClass {
	case failureClassNoCredential:
		return fmt.Sprintf("no credential configured for %q", host)
	case failureClassAuth:
		return "registry auth failed (401)"
	case failureClassForbidden:
		return "registry token lacks pull permission (403)"
	case failureClassNotFound:
		return "repository or tag not found in registry (404)"
	case failureClassRateLimited:
		return "registry rate limit reached (429)"
	case failureClassTLS:
		return "registry certificate not trusted (TLS error)"
	case failureClassManifestMismatch:
		return "no image found for this node's platform"
	default:
		return "registry connection failed"
	}
}
