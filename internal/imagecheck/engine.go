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
	CheckedAt     time.Time
	Decision      DecisionClass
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

// platformInfo bundles a node's platform with the running digest reported by that node's task.
// The running digest is used for per-platform current/update-available comparison so that
// mixed-architecture services are compared correctly per node rather than against the
// single service-level digest.
type platformInfo struct {
	platform      registry.Platform
	runningDigest string
}

// Engine resolves remote image digests and computes update states for Swarm services.
type Engine struct {
	queries       *db.Queries
	registry      registry.Client
	bus           *eventbus.Bus
	defaultPolicy labels.UpdatePolicy
}

// New creates an Engine.
// defaultPolicy is the controller-wide fallback for services without a runhold.update label.
// Pass labels.UpdateUnspecified (empty string) for the default behavior.
func New(
	queries *db.Queries,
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
func (eng *Engine) CheckAll(ctx context.Context) (Summary, error) {
	svcs, err := eng.queries.ListServices(ctx)
	if err != nil {
		return Summary{}, fmt.Errorf("list services: %w", err)
	}

	results := make([]Result, len(svcs))

	grp, gCtx := errgroup.WithContext(ctx)
	grp.SetLimit(checkConcurrency)

	for idx := range svcs {
		svcIdx := idx

		grp.Go(func() error {
			res, checkErr := eng.Check(gCtx, &svcs[svcIdx])
			results[svcIdx] = res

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

	// Determine the resolution target first — the label override (runhold.declared-image)
	// or the spec-level DeclaredImageRef can change whether the ref is pinned or floating.
	resolveRef, resolvedRefStr := determineResolveRef(svc, &policy, ref)
	result.ResolvedRef = resolvedRefStr

	defaultPlatStr := defaultPlatformOS + "/" + defaultPlatformArch

	if image.IsDigestPinned(resolveRef) {
		if policy.UpdateSource != labels.SourceLabel {
			result.PolicySource = string(labels.SourceInferred)
		}

		result.UpdateState = StatePinned
		result.Reason = "image is digest-pinned with an immutable reference"
		result.Decision = DecisionForState(result.UpdateState, result.Reason)
		eng.persistCheck(ctx, &result, defaultPlatStr)

		return result, nil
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
		eng.persistCheck(ctx, &result, defaultPlatStr)

		return result, nil
	}

	if policy.Update == labels.UpdateDisabled {
		result.UpdateState = StateMonitor
		result.Reason = reasonUpdateDisabled
		result.Decision = DecisionForState(result.UpdateState, result.Reason)
		eng.persistCheck(ctx, &result, defaultPlatStr)

		return result, nil
	}

	infos, inferErr := eng.inferPlatforms(ctx, svc.ServiceID)
	if inferErr != nil {
		logger.L().Warn("platform inference failed; using default",
			slog.String("service", svc.ServiceID),
			slog.String("err", inferErr.Error()))

		infos = []platformInfo{{
			platform:      registry.Platform{OS: defaultPlatformOS, Arch: defaultPlatformArch},
			runningDigest: svc.ImageDigest.String,
		}}
	}

	return eng.resolvePerPlatform(ctx, svc, &policy, resolveRef, infos, &result)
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

	resolveRef, resolvedRefStr := determineResolveRef(svc, &policy, ref)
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
		eng.persistCheck(ctx, &result, defaultPlatformOS+"/"+defaultPlatformArch)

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

	infos, inferErr := eng.inferPlatforms(ctx, svc.ServiceID)
	if inferErr != nil {
		logger.L().Warn("platform inference failed; using default",
			slog.String("service", svc.ServiceID),
			slog.String("err", inferErr.Error()))

		infos = []platformInfo{{
			platform:      registry.Platform{OS: defaultPlatformOS, Arch: defaultPlatformArch},
			runningDigest: svc.ImageDigest.String,
		}}
	}

	aggregate, resolveErr := eng.resolvePerPlatform(ctx, svc, &policy, resolveRef, infos, &result)
	if resolveErr != nil {
		return aggregate, resolveErr
	}

	// Restore the policy-gate state so RefreshDigest knows which gate was bypassed.
	// Only restore on successful resolution — registry failures keep their failure state.
	if gateState != "" && aggregate.FailureClass == "" {
		aggregate.UpdateState = gateState
	}

	aggregate.Decision = DecisionForState(aggregate.UpdateState, aggregate.Reason)

	return aggregate, nil
}

// determineResolveRef picks the image reference to use for registry digest resolution.
// Priority: runhold.declared-image label > DeclaredImageRef from spec > ImageRef.
// This must be called before any pin/semver checks so that label overrides can affect
// the pin decision (e.g., a semver-pinned ImageRef with a floating declared-image label
// should still be resolved against the floating tag).
func determineResolveRef(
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

func (eng *Engine) resolvePerPlatform(
	ctx context.Context,
	svc *db.Service,
	policy *labels.Policy,
	resolveRef image.Ref,
	infos []platformInfo,
	baseResult *Result,
) (Result, error) {
	aggregate := *baseResult
	aggregate.UpdateState = ""

	for _, info := range infos {
		platResult := *baseResult
		platResult.Platform = info.platform.String()

		remote, resolveErr := eng.registry.ResolveDigest(ctx, resolveRef, info.platform)
		if resolveErr != nil {
			failClass := classifyFailure(resolveErr)
			platResult.FailureClass = failClass
			platResult.FailureDetail = resolveErr.Error()
			platResult.UpdateState = FailureState(failClass)
			platResult.Reason = FailureReason(failClass)
		} else {
			platResult.RemoteDigest = remote.Digest
			platResult.IndexDigest = remote.IndexDigest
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

		eng.persistCheck(ctx, &platResult, info.platform.String())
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
			aggregate.FailureClass = platResult.FailureClass
			aggregate.FailureDetail = platResult.FailureDetail
			aggregate.Reason = platResult.Reason
		}
	}

	aggregate.Decision = DecisionForState(aggregate.UpdateState, aggregate.Reason)

	return aggregate, nil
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

func (eng *Engine) inferPlatforms(ctx context.Context, serviceID string) ([]platformInfo, error) {
	tasks, err := eng.queries.ListCurrentTasksByService(ctx, serviceID)
	if err != nil {
		return nil, fmt.Errorf("list tasks for service %q: %w", serviceID, err)
	}

	seen := make(map[string]struct{})

	var infos []platformInfo

	for idx := range tasks {
		nodeID := tasks[idx].NodeID

		if !nodeID.Valid || nodeID.String == "" {
			continue
		}

		node, nodeErr := eng.queries.GetNodeByID(ctx, nodeID.String)
		if nodeErr != nil {
			continue
		}

		if node.OS == "" || node.Arch == "" {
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
		return nil, fmt.Errorf( //nolint:err113 // dynamic service ID; no static sentinel needed here
			"no running tasks with node platform data for service %q",
			serviceID,
		)
	}

	return infos, nil
}

// statePriority returns a numeric priority so that the worst (most actionable) state wins
// when aggregating results across multiple platforms. Higher = higher priority.
func statePriority(state string) int {
	switch state {
	case StateAuthFailed, StateForbidden, StateRegistryError, StateManifestMismatch:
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

func (eng *Engine) persistCheck(ctx context.Context, result *Result, platform string) {
	nowUnix := result.CheckedAt.Unix()

	params := &db.UpsertImageCheckParams{
		ImageRef:    result.ImageRef,
		Platform:    platform,
		LastCheckAt: nowUnix,
	}

	if result.RemoteDigest != "" {
		params.RemoteDigest = sql.NullString{String: result.RemoteDigest, Valid: true}
		params.LastSuccessAt = sql.NullInt64{Int64: nowUnix, Valid: true}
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
	}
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
	case StateAuthFailed, StateForbidden, StateRegistryError, StateManifestMismatch:
		return DecisionUnknown
	default:
		return DecisionUnknown
	}
}

// FailureReason returns an operator-facing explanation for a classified failure.
func FailureReason(failureClass string) string {
	switch failureClass {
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
