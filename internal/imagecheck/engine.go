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
	"regexp"
	"sort"
	"strings"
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
	// StateMajorAvailable means the running reference is current on its own tag and a newer major
	// release of the image exists. It is informational and nothing more: adopting a new major is
	// an IaC change, and Runhold never makes one. Minor and patch releases never change the update
	// state at all — they are reported beside it, in the release object.
	StateMajorAvailable = "major-available"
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
	prioFailure         = 5
	prioUpdateAvailable = 4
	prioMajorAvailable  = 3
	prioCurrent         = 2
	prioMonitor         = 1
	prioPinned          = 0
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

// TargetPlatform is one platform a target runs on, with the digest it is running there.
type TargetPlatform struct {
	Platform      registry.Platform
	RunningDigest string
}

// CheckTarget is anything whose image can be checked against a registry.
//
// An image check is about an image reference, a declared override, a label set and a platform set.
// None of those is peculiar to a Swarm service, but the engine used to be typed on one — so a
// Compose service, which has all four and no Swarm task to infer platforms from, had no way in.
// Both paths now build one of these; what differs is where the platform set comes from.
type CheckTarget struct {
	// ID identifies the target in results, events and logs. A Swarm service's is its service ID.
	ID string
	// Name is the display name carried through to the result.
	Name string
	// ImageRef is the reference the target declares.
	ImageRef string
	// RunningDigest is the digest the target is running, empty when unknown. It is the fallback
	// comparison when a platform carries no digest of its own.
	RunningDigest string
	// DeclaredRef is the spec-level declared-image override, empty when none. The
	// runhold.declared-image label still outranks it.
	DeclaredRef string
	// Labels is the target's label set as stored, read for the runhold.* update policy.
	Labels string

	// Platforms, when non-empty, is the platform set to check and is used exactly as given: the
	// target knows what it runs. Empty means the engine infers the set from the target's current
	// Swarm tasks, which only a Swarm service has.
	Platforms []TargetPlatform
	// PlatformsComplete says whether a supplied Platforms set covers everything the target runs.
	// It gates reconciliation: a set that is not the whole truth still checks and persists, but it
	// cannot be used to decide that some other platform's row is obsolete.
	PlatformsComplete bool
}

// TargetFromService builds the target for a Swarm service. Its platform set is left empty, so the
// engine infers it from the service's running tasks and the nodes hosting them.
func TargetFromService(svc *db.Service) CheckTarget {
	return CheckTarget{
		ID:            svc.ServiceID,
		Name:          svc.Name,
		ImageRef:      svc.ImageRef,
		RunningDigest: svc.ImageDigest.String,
		DeclaredRef:   svc.DeclaredImageRef.String,
		Labels:        svc.Labels.String,
	}
}

// TargetFromContainer builds the target for one container -- a Compose instance or a standalone.
//
// The platform comes from the container itself rather than from inference: a container runs on
// exactly one node, whose OS and architecture the agent collected alongside it, so there is nothing
// to infer and no task to infer it from. A container whose platform was not collected supplies no
// platform set at all — the engine then falls back to the default platform, and the set is not
// authoritative, which is what keeps reconciliation from deleting a row on a guess.
func TargetFromContainer(cont *db.Container) CheckTarget {
	target := CheckTarget{
		ID:            cont.ContainerID,
		Name:          cont.Name,
		ImageRef:      cont.ImageRef,
		RunningDigest: cont.ImageDigest.String,
		Labels:        cont.Labels.String,
	}

	if cont.PlatformOS.Valid && cont.PlatformArch.Valid &&
		cont.PlatformOS.String != "" && cont.PlatformArch.String != "" {
		target.Platforms = []TargetPlatform{{
			Platform: registry.Platform{
				OS:   cont.PlatformOS.String,
				Arch: cont.PlatformArch.String,
			},
			RunningDigest: cont.ImageDigest.String,
		}}
		// One container is one platform, and it is the whole truth about this target — but not
		// about the image_checks rows for its reference, which a Swarm service may share. Nothing
		// reconciles from a supplied set for that reason; see checkTarget.
		target.PlatformsComplete = true
	}

	return target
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
	queries         Queries
	registry        registry.Client
	tagLister       registry.TagLister
	releaseInterval time.Duration
	bus             *eventbus.Bus
	defaults        labels.Defaults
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
		queries:  queries,
		registry: regClient,
		bus:      bus,
		defaults: defaults,
	}
}

// SetTagLister installs the tag lister release detection reads repositories
// with.  It is a setter rather than a constructor argument because tag listing
// is optional: an engine without one still performs every digest check, which
// is the part a same-reference refresh depends on.
//
// It must be called during wiring, before the engine is handed to anything that
// runs checks — the handlers, the scan runner, the startup sweep.  The field is
// unsynchronized on purpose: an engine whose lister can change while a sweep is
// reading it has a race, and the fix for that is to finish wiring first, not to
// make the swap atomic.
func (eng *Engine) SetTagLister(lister registry.TagLister) {
	eng.tagLister = lister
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

	targets := make([]CheckTarget, 0, len(svcs))
	for idx := range svcs {
		targets = append(targets, TargetFromService(&svcs[idx]))
	}

	// Compose workloads are checked in the same sweep, from the same table image_checks is keyed
	// by. Leaving them out would mean a Compose service never has an image status at all, which is
	// the whole reason the engine stopped being typed on a Swarm service.
	targets = append(targets, eng.containerTargets(ctx)...)

	// Captured before any check runs: reconciliation only deletes rows last written before the
	// sweep began, so a row written while it was running — by one of these workers, or by a
	// concurrent Check for a service this snapshot never saw — is never taken for a leftover.
	sweepStart := time.Now().UTC().Unix()

	results := make([]Result, len(targets))
	outcomes := make([]checkOutcome, len(targets))

	grp, gCtx := errgroup.WithContext(ctx)
	grp.SetLimit(checkConcurrency)

	for idx := range targets {
		targetIdx := idx

		grp.Go(func() error {
			res, outcome, checkErr := eng.checkTarget(gCtx, &targets[targetIdx], false)
			results[targetIdx] = res
			outcomes[targetIdx] = outcome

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

// CheckByRef checks everything tracked whose ImageRef matches the given ref -- Swarm services and
// Compose workloads alike. Registry errors are captured per-result; the returned error covers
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

	targets := make([]CheckTarget, 0, len(svcs))

	for idx := range svcs {
		targets = append(targets, TargetFromService(&svcs[idx]))
	}

	targets = append(targets, eng.containerTargets(ctx)...)

	var results []Result

	for idx := range targets {
		if targets[idx].ImageRef != imageRef {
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
	target := TargetFromService(svc)

	return eng.CheckImage(ctx, &target)
}

// CheckImage is Check for any target, Swarm service or not. Both paths run the same code from here
// down; what a Compose target brings instead of tasks is its own platform set.
func (eng *Engine) CheckImage(ctx context.Context, target *CheckTarget) (Result, error) {
	result, _, err := eng.checkTarget(ctx, target, true)

	return result, err
}

// CheckForce resolves the remote digest for one service, bypassing the digest-pinned,
// semver-pinned, and runhold.update=disabled early exits that Check uses. Called by
// RefreshDigest when X-Runhold-Override is set so that force refresh actually reaches
// the registry. The aggregate Result.UpdateState is restored to the policy-gate state
// (StatePinned or StateMonitor) after resolution so the caller knows which gate was
// bypassed; per-platform image_checks rows record the live registry comparison result.
func (eng *Engine) CheckForce(ctx context.Context, svc *db.Service) (Result, error) {
	target := TargetFromService(svc)

	return eng.CheckImageForce(ctx, &target)
}

// CheckImageForce is CheckForce for any target.
func (eng *Engine) CheckImageForce(ctx context.Context, target *CheckTarget) (Result, error) {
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

	lblMap := parseLabels(sql.NullString{String: target.Labels, Valid: target.Labels != ""})
	policy := labels.Read(lblMap, eng.Defaults())
	result.PolicySource = string(policy.UpdateSource)

	resolveRef, resolvedRefStr := DetermineResolveRefForTarget(target, &policy, ref)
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

	aggregate.Decision = DecisionForState(aggregate.UpdateState, aggregate.Reason)

	return aggregate, nil
}

// containerTargets builds one target per distinct container image, platform and update policy.
//
// Deduplicated, because image_checks is keyed by (reference, platform): a project with six replicas
// of one image would otherwise write the same row six times, count six checks in the sweep summary,
// and — since the registry client caches successes but not failures — make six real attempts
// against a registry that is rate-limiting or refusing credentials, which is exactly the case where
// amplification hurts.
//
// The key is the *resolved* reference, the platform, and only the runhold.* labels, because those
// are the three things that decide what gets asked and what gets written. Every other label differs
// per container by construction — Compose stamps a container number and a config hash on each one —
// so keying on the whole label set would dedupe nothing at all.
//
// Skipped: one-off containers, which `docker compose run` leaves behind and nobody deployed, and
// containers backed by a Swarm task, which the service path already answers for — the workloads
// projection draws the same line for the same reason.
//
// A list failure yields no Compose targets rather than aborting the sweep. Half a sweep is worse
// than a Swarm-only one: the services still get checked, and the next sweep retries.
func (eng *Engine) containerTargets(ctx context.Context) []CheckTarget {
	containers, err := eng.queries.ListContainers(ctx)
	if err != nil {
		logger.L().Warn("list containers for image checks failed",
			slog.String("err", err.Error()))

		return nil
	}

	var (
		targets []CheckTarget
		seen    = make(map[string]bool, len(containers))
	)

	for idx := range containers {
		cont := &containers[idx]
		if !checkableContainer(cont) {
			continue
		}

		target := TargetFromContainer(cont)

		key := eng.targetKey(&target)
		if seen[key] {
			continue
		}

		seen[key] = true

		targets = append(targets, target)
	}

	return targets
}

// checkableContainer reports whether a container's image is this path's to answer for.
//
// Compose instances and standalone containers both are: each declares an image reference of its
// own, and a floating tag on either can fall behind the registry. A Swarm task's container is not —
// its service already answers, and checking it here would count the same image twice — and neither
// is a `docker compose run` leftover, which is not part of what anybody deployed. The workloads
// projection draws exactly these lines, for the same reasons.
func checkableContainer(cont *db.Container) bool {
	if cont.SwarmServiceID.Valid && cont.SwarmServiceID.String != "" {
		return false
	}

	if cont.SwarmTaskID.Valid && cont.SwarmTaskID.String != "" {
		return false
	}

	if namesNoRepository(cont) {
		return false
	}

	return !isComposeOneOff(cont)
}

// bareImageID matches a reference that is an image ID rather than a name, with or without its
// algorithm prefix and at either the short or the full length Docker prints.
var bareImageID = regexp.MustCompile(`^(sha256:)?[0-9a-f]{12,64}$`)

// namesNoRepository reports whether a container's reference names no image anyone could pull.
//
// Docker reports the image *ID* in a container's summary whenever its image no longer resolves to a
// repository tag -- the ordinary state after a rebuild or a re-pull that untags the old image. That
// string parses, and parses badly: `sha256:<hex>` has no slash, so the reference grammar reads
// `sha256` as the repository and the hex as a tag, and normalization turns it into
// `docker.io/library/sha256:<hex>`. It is not digest-pinned either, so no policy gate stops it.
// Checking it would ask Docker Hub about a repository that does not exist, on every sweep, and then
// show the 404 as a registry failure on a container that is perfectly healthy.
//
// An image nobody can name is not a check that can succeed. Answering nothing is the honest result;
// answering with a fabricated question is a confidently wrong one.
func namesNoRepository(cont *db.Container) bool {
	if cont.ImageID.Valid && cont.ImageID.String != "" && cont.ImageRef == cont.ImageID.String {
		return true
	}

	return bareImageID.MatchString(cont.ImageRef)
}

// targetKey renders what makes two targets the same question.
//
// A reference that will not parse keys on itself rather than being dropped: the check then fails
// the way a service's does, with a result and a logged reason, instead of the container quietly
// vanishing from image status with nothing to tell an operator why.
func (eng *Engine) targetKey(target *CheckTarget) string {
	parsed, err := image.Parse(target.ImageRef)
	if err != nil {
		return target.ImageRef + "\x00" + platformKey(target)
	}

	policy := labels.Read(
		parseLabels(sql.NullString{String: target.Labels, Valid: target.Labels != ""}),
		eng.Defaults(),
	)

	_, resolvedRef := DetermineResolveRefForTarget(target, &policy, parsed)

	return resolvedRef + "\x00" + platformKey(target) + "\x00" + policyKey(&policy)
}

// policyKey renders the update policy, which is the rest of what decides the answer: two containers
// of one image under different runhold.* labels are two questions, not one.
func policyKey(policy *labels.Policy) string {
	return string(policy.Update) + "\x00" + policy.DeclaredImage
}

// composeOneOffLabel marks a container `docker compose run` created rather than one the project
// declares.
const composeOneOffLabel = "com.docker.compose.oneoff"

func isComposeOneOff(cont *db.Container) bool {
	value := parseLabels(cont.Labels)[composeOneOffLabel]

	return strings.EqualFold(value, "true")
}

// platformKey renders a target's platform set for deduplication. An empty set is its own key: two
// containers whose platform was never collected ask the same question, and both fall back to the
// default platform.
func platformKey(target *CheckTarget) string {
	parts := make([]string, 0, len(target.Platforms))
	for _, supplied := range target.Platforms {
		parts = append(parts, supplied.Platform.String())
	}

	sort.Strings(parts)

	return strings.Join(parts, ",")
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
	target *CheckTarget,
	reconcileInline bool,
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

	lblMap := parseLabels(sql.NullString{String: target.Labels, Valid: target.Labels != ""})
	policy := labels.Read(lblMap, eng.Defaults())
	result.PolicySource = string(policy.UpdateSource)

	// Determine the resolution target first — the label override (runhold.declared-image)
	// or the spec-level DeclaredImageRef can change whether the ref is pinned or floating.
	resolveRef, resolvedRefStr := DetermineResolveRefForTarget(target, &policy, ref)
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

	infos, platformsAuthoritative := eng.platformsFor(ctx, target)

	checkResult, allPersisted := eng.resolvePerPlatform(
		ctx,
		target,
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
	target := TargetFromService(svc)

	return DetermineResolveRefForTarget(&target, policy, defaultRef)
}

// DetermineResolveRefForTarget is DetermineResolveRef for any target. The precedence is the
// target's own: a runhold.declared-image label outranks a spec-level declared reference, which
// outranks what the target runs.
func DetermineResolveRefForTarget(
	target *CheckTarget,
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
				slog.String("target", target.ID),
				slog.String("declared", policy.DeclaredImage),
				slog.String("err", parseErr.Error()))
	}

	if target.DeclaredRef != "" {
		declaredRef, parseErr := image.Parse(target.DeclaredRef)
		if parseErr == nil {
			return declaredRef, target.DeclaredRef
		}
	}

	return defaultRef, target.ImageRef
}

// resolvePerPlatform resolves and persists a check result for every platform in infos. The
// returned bool reports whether every platform's image_checks row was persisted successfully;
// callers must gate reconciliation on it — reconciling against a resolvedRef whose current-platform
// rows didn't all make it to the DB would let reconciliation delete rows for platforms that are
// actually still current but simply weren't (yet) written.
func (eng *Engine) resolvePerPlatform(
	ctx context.Context,
	target *CheckTarget,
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
				remote.Digest,
				target.ImageRef,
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
					"imageRef": target.ImageRef,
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
			// The size belongs to the platform whose digest this aggregate reports, and travels
			// with it for the same reason: reporting one platform's digest beside another's size
			// would describe an image nobody runs.
			aggregate.SizeBytes = platResult.SizeBytes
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
func (eng *Engine) platformsFor(
	ctx context.Context,
	target *CheckTarget,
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
	case StateMajorAvailable:
		// Above current, because there is something to tell the operator; below
		// update-available, because that one has an action behind it and this one does not.
		return prioMajorAvailable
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

	// A size only ever accompanies a resolution that succeeded, and zero there means the manifest
	// could not be read for it — so it is left unset, and the upsert decides what the row keeps:
	// the stored size survives while the digest is unchanged, and is cleared when this check
	// resolved a different one, which the stored size no longer describes.
	if result.SizeBytes > 0 {
		params.SizeBytes = sql.NullInt64{Int64: result.SizeBytes, Valid: true}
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

		target := TargetFromContainer(cont)

		parsed, parseErr := image.Parse(target.ImageRef)
		if parseErr != nil {
			if target.ImageRef == resolvedRef {
				complete = false
			}

			continue
		}

		policy := labels.Read(parseLabels(cont.Labels), eng.Defaults())

		otherResolveRef, otherResolvedRef := DetermineResolveRefForTarget(&target, &policy, parsed)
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

// FailureState maps a classified failure class to an update-state constant. Anything it does not
// recognize reads as a registry error, which is a serviceable state to display and not a claim that
// a registry failed — a caller acting on that distinction wants FailureStateOK.
func FailureState(failureClass string) string {
	state, _ := FailureStateOK(failureClass)

	return state
}

// FailureStateOK is FailureState plus whether the class is one classifyFailure actually assigns —
// that is, whether it describes a failed registry round trip at all.
//
// The two exist separately because neither column that stores a failure class holds only those.
// image_checks.failure_class also carries FailureClassDigestOnlyPinned, which describes the
// reference rather than any failure to reach the registry; image_update_history.failure_class also
// carries the refresh layer's own outcomes (`refresh_error`, `no_remote_digest`, a Compose failure
// string). FailureState maps both kinds to StateRegistryError, which is right for a caller that
// only needs a state to display and wrong for one deciding whether a registry is failing. The
// second kind of caller uses FailureStateOK and skips what it cannot map.
func FailureStateOK(failureClass string) (state string, ok bool) {
	switch failureClass {
	case failureClassNoCredential:
		return StateNoCredential, true
	case failureClassAuth:
		return StateAuthFailed, true
	case failureClassForbidden:
		return StateForbidden, true
	case failureClassManifestMismatch:
		return StateManifestMismatch, true
	case failureClassNotFound, failureClassRateLimited, failureClassTLS, failureClassTransport:
		return StateRegistryError, true
	default:
		return StateRegistryError, false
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
	case StateMajorAvailable:
		// Informational by construction: the workload is current on its own reference, and the
		// newer major is a different reference that only an IaC change can adopt.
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
