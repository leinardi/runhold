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

// Package maintenance implements the v0.4a scheduled-maintenance engine: same-reference image
// digest refresh and monitor-only image scan, shared between the manual HTTP trigger
// (POST /api/services/{id}/refresh-digest, POST /api/jobs/{name}/run) and the internal scheduler.
package maintenance

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"

	"github.com/leinardi/runhold/internal/audit"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/dispatcher"
	"github.com/leinardi/runhold/internal/eventbus"
	"github.com/leinardi/runhold/internal/image"
	"github.com/leinardi/runhold/internal/imagecheck"
	"github.com/leinardi/runhold/internal/imagecheck/checkmodel"
	"github.com/leinardi/runhold/internal/logger"
	"github.com/leinardi/runhold/internal/metrics"
	"github.com/leinardi/runhold/internal/transport/wire"
)

// DigestRefreshAction is the action a Swarm digest refresh dispatches.
//
// Exported because the HTTP handler that triggers a refresh reports on a dispatch this package
// issues, and has to name it in its log line. Naming the constant rather than repeating the value
// is what keeps the two from drifting: if the refresher ever dispatched something else, the
// handler would follow rather than confidently log an action nobody sent.
const DigestRefreshAction = wire.ActionServiceDigestRefresh

const (
	paramDigest = "digest"

	failureClassNoRemoteDigest = "no_remote_digest"
	failureClassRefreshError   = "refresh_error"
)

// EligibilityClass classifies a service's current eligibility for a same-reference digest
// refresh (maintenance.md §10.3). It replaces the inline eligibility switch that used to live in
// the HTTP handler so both the manual-trigger endpoint and the scheduler share one decision path.
type EligibilityClass string

const (
	// ClassEligible means the service can be refreshed now (state is update-available, or a
	// policy gate — semver-pinned/monitor — was bypassed via override).
	ClassEligible EligibilityClass = "eligible"
	// ClassNotEligible means the service is already current, or in a state no other class names
	// and digest refresh does not act on.
	ClassNotEligible EligibilityClass = "not_eligible"
	// ClassPinned means the reference is pinned — to a digest, or to a semver tag without override
	// — so there is no moving tag for a same-reference refresh to follow. Its own class rather than
	// ClassNotEligible's default, because a run report that read "up to date" for a pinned image
	// would claim a comparison nobody made.
	ClassPinned EligibilityClass = "pinned"
	// ClassPolicyBlocked means the service is monitor-only and override was not requested.
	ClassPolicyBlocked EligibilityClass = "policy_blocked"
	// ClassRegistryFailure means the last check failed for a registry reason (auth, forbidden,
	// generic registry error, or manifest mismatch) — never override-eligible.
	ClassRegistryFailure EligibilityClass = "registry_failure"
	// ClassDigestOnlyPinned means the image reference is digest-pinned with no mutable tag, so a
	// forced refresh has no target to resolve against.
	ClassDigestOnlyPinned EligibilityClass = "digest_only_pinned"
	// ClassNoRemoteDigest means the state would otherwise be eligible, but the registry could not
	// be reached to resolve a remote digest.
	ClassNoRemoteDigest EligibilityClass = "no_remote_digest"
)

// Evaluation is the outcome of classifying a service's digest-refresh eligibility.
type Evaluation struct {
	Check imagecheck.Result
	Class EligibilityClass
}

// Checker is the subset of imagecheck.Engine used by Refresher.
type Checker interface {
	Check(ctx context.Context, svc *db.Service) (imagecheck.Result, error)
	CheckForce(ctx context.Context, svc *db.Service) (imagecheck.Result, error)
	// CheckTargets checks targets of any kind as one sweep (imagecheck.Engine.CheckTargets). The
	// image scan uses it for the workloads that are not Swarm services.
	CheckTargets(
		ctx context.Context,
		targets []checkmodel.CheckTarget,
	) ([]imagecheck.TargetCheck, error)
	// RecheckImage re-resolves a target after a refresh, keeping the last good check for any
	// platform the registry fails for (imagecheck.Engine.RecheckImage).
	RecheckImage(ctx context.Context, target *checkmodel.CheckTarget) (imagecheck.Result, error)
}

// Dispatcher is the subset of dispatcher.Dispatcher used by Refresher.
type Dispatcher interface {
	Run(ctx context.Context, opts *dispatcher.Options) (wire.ActionResultPayload, error)
}

// Refresher evaluates and applies same-reference image digest refreshes. It is shared by the
// manual HTTP trigger and the scheduled digest-refresh job so both paths behave identically.
type Refresher struct {
	queries *db.Queries
	checker Checker
	disp    Dispatcher
	bus     *eventbus.Bus
}

// NewRefresher returns a Refresher.
func NewRefresher(
	queries *db.Queries,
	checker Checker,
	disp Dispatcher,
	bus *eventbus.Bus,
) *Refresher {
	return &Refresher{queries: queries, checker: checker, disp: disp, bus: bus}
}

// Evaluate classifies svc's current digest-refresh eligibility. When override is true, policy
// gates (semver-pinned, monitor) are bypassed via CheckForce — this mirrors the
// X-Runhold-Override header on the manual HTTP endpoint. The scheduler never passes override=true:
// scheduled and manual-job runs respect policy gates like any other automated check.
func (ref *Refresher) Evaluate(
	ctx context.Context,
	svc *db.Service,
	override bool,
) (Evaluation, error) {
	var (
		checkResult imagecheck.Result
		err         error
	)

	if override {
		checkResult, err = ref.checker.CheckForce(ctx, svc)
	} else {
		checkResult, err = ref.checker.Check(ctx, svc)
	}

	if err != nil {
		return Evaluation{}, fmt.Errorf("check image %q: %w", svc.ImageRef, err)
	}

	return Evaluation{Check: checkResult, Class: classifyCheck(&checkResult, override)}, nil
}

// ImageEvaluation is one target's answer from EvaluateImages.
type ImageEvaluation struct {
	Evaluation

	// Err is the check's own failure; Evaluation is empty when it is set.
	Err error
}

// EvaluateImages checks targets that are not Swarm services, as one sweep, and classifies each
// answer the way Evaluate classifies a service's, without override: only a service has a refresh
// path that takes one. One answer per target, in order.
func (ref *Refresher) EvaluateImages(
	ctx context.Context,
	targets []checkmodel.CheckTarget,
) ([]ImageEvaluation, error) {
	checks, err := ref.checker.CheckTargets(ctx, targets)
	if err != nil {
		return nil, fmt.Errorf("check images: %w", err)
	}

	evaluations := make([]ImageEvaluation, len(checks))

	for idx := range checks {
		if checks[idx].Err != nil {
			evaluations[idx].Err = fmt.Errorf(
				"check image %q: %w",
				targets[idx].ImageRef,
				checks[idx].Err,
			)

			continue
		}

		evaluations[idx].Evaluation = Evaluation{
			Check: checks[idx].Result,
			Class: classifyCheck(&checks[idx].Result, false),
		}
	}

	return evaluations, nil
}

// classifyCheck is the eligibility one check result gives a target, whatever kind of target it is.
func classifyCheck(checkResult *imagecheck.Result, override bool) EligibilityClass {
	// digest_only_pinned is set by CheckForce when the ref has no mutable tag — check before the
	// update-state switch, which would read its StatePinned as merely pinned.
	if checkResult.FailureClass == checkmodel.FailureClassDigestOnlyPinned {
		return ClassDigestOnlyPinned
	}

	class := classifyUpdateState(checkResult.UpdateState, override)

	if class == ClassEligible && checkResult.RemoteDigest == "" {
		class = ClassNoRemoteDigest
	}

	return class
}

func classifyUpdateState(state string, override bool) EligibilityClass {
	switch state {
	case checkmodel.StateUpdateAvailable:
		return ClassEligible
	case checkmodel.StatePinned:
		return ClassPinned
	case checkmodel.StateSemverPinned:
		if override {
			return ClassEligible
		}

		return ClassPinned
	case checkmodel.StateMonitor:
		if override {
			return ClassEligible
		}

		return ClassPolicyBlocked
	case checkmodel.StateAuthFailed, checkmodel.StateForbidden,
		checkmodel.StateRegistryError, checkmodel.StateManifestMismatch, checkmodel.StateNoCredential:
		return ClassRegistryFailure
	default:
		return ClassNotEligible
	}
}

// ApplyResult carries the outcome of Apply.
type ApplyResult struct {
	// Outcome is one of the durable vocabulary's five values — see outcome.go.
	Outcome string
	Result  wire.ActionResultPayload
	// NewDigest is set only for `applied`. Empty for every other outcome, including `timeout`,
	// where the digest may well have landed: reporting one there would turn "may have" into a
	// record saying it did.
	NewDigest string
}

// Apply dispatches the same-reference digest refresh to the owning agent and records the
// attempt. Callers must only invoke Apply when eval.Class == ClassEligible (Evaluate never
// returns ClassEligible with an empty RemoteDigest — that case is reclassified as
// ClassNoRemoteDigest, which callers should treat as a skip, not an apply).
func (ref *Refresher) Apply(
	ctx context.Context,
	svc *db.Service,
	eval *Evaluation,
	actor string,
) (ApplyResult, error) {
	oldDigest := sql.NullString{}
	if svc.ImageDigest.Valid {
		oldDigest = svc.ImageDigest
	}

	startedAt := time.Now().UTC()
	prevState := buildRefreshPrevState(svc)

	result, err := ref.disp.Run(ctx, &dispatcher.Options{
		AgentID:    svc.AgentID.String,
		Action:     DigestRefreshAction,
		TargetID:   svc.ServiceID,
		TargetType: audit.TargetService,
		TargetName: svc.Name,
		PrevState:  prevState,
		Params:     map[string]string{paramDigest: eval.Check.RemoteDigest},
		// A Swarm refresh answers with a bare success, so what it did is what this run asked for:
		// the reference now resolves to the checked digest. Supplied as a static outcome rather
		// than built from the answer, and discarded by the dispatcher on a timeout or a failure,
		// where the move can no longer be claimed.
		Outcome: audit.DigestRefresh(
			audit.DigestRefreshed, oldDigest.String, eval.Check.RemoteDigest, nil),
	})

	outcome := OutcomeOfDispatch(result, err)
	failureDetail := ""
	newDigest := sql.NullString{String: eval.Check.RemoteDigest, Valid: true}

	if outcome != OutcomeApplied {
		// The digest is only recorded when the refresh is known to have landed it. A timeout is the
		// case this guards: the mutation may well have taken effect, and writing the digest anyway
		// would turn "may have" into a record saying it did.
		newDigest = sql.NullString{}

		switch {
		case err != nil:
			failureDetail = err.Error()
		case result.Error != nil:
			failureDetail = result.Error.Message
		}
	}

	metrics.RecordDigestRefresh(NeedsAttention(outcome))

	histFailureClass := sql.NullString{}

	if NeedsAttention(outcome) {
		cls := failureClassRefreshError
		if eval.Check.FailureClass != "" {
			cls = eval.Check.FailureClass
		}

		histFailureClass = sql.NullString{String: cls, Valid: true}
	}

	// A history-insert failure is logged but never fails the request: the refresh itself already
	// succeeded or failed independently of whether its record was persisted.
	target := ServiceTarget(svc)

	histErr := ref.queries.InsertImageUpdateRun(ctx, &db.InsertImageUpdateRunParams{
		ID:            uuid.New().String(),
		TargetType:    string(target.Type),
		TargetID:      target.ID,
		TargetName:    sql.NullString{String: target.Name, Valid: target.Name != ""},
		ImageRef:      svc.ImageRef,
		OldDigest:     oldDigest,
		NewDigest:     newDigest,
		Outcome:       outcome,
		FailureClass:  histFailureClass,
		FailureDetail: sql.NullString{String: failureDetail, Valid: failureDetail != ""},
		Actor:         actor,
		StartedAt:     startedAt.Unix(),
		FinishedAt:    sql.NullInt64{Int64: time.Now().UTC().Unix(), Valid: true},
	})
	if histErr != nil {
		logger.L().Warn("record refresh history",
			slog.String("service", svc.ServiceID),
			slog.String("err", histErr.Error()))
	}

	ref.publishOutcome(target, svc.ImageRef, outcome, actor)

	applyResult := ApplyResult{Outcome: outcome, Result: result}
	if outcome == OutcomeApplied {
		applyResult.NewDigest = eval.Check.RemoteDigest
	}

	if err != nil {
		return applyResult, fmt.Errorf(
			"dispatch digest refresh for service %q: %w",
			svc.ServiceID,
			err,
		)
	}

	return applyResult, nil
}

// DispatchRecord is one dispatched refresh, as its caller observed it.
//
// It exists so a caller that dispatches its own action — a Compose refresh, whose binding, timeout
// and quarantine policy are nothing like a Swarm service update's — still records the attempt the
// way every other refresh is recorded. The alternative is a second history writer, which is how
// two surfaces end up disagreeing about the same operation.
type DispatchRecord struct {
	// Target is what was refreshed.
	Target TargetRef
	// ImageRef and OldDigest are what the target ran before the dispatch.
	ImageRef  string
	OldDigest string
	Actor     string
	// StartedAt is when the dispatch began, captured by the caller before it. Taken from the
	// caller rather than from the clock here because this runs after the operation ends, and for
	// the one action that routinely takes minutes a start time read at the end would record every
	// refresh as instantaneous.
	StartedAt time.Time
	// Result and Err are how the dispatch ended: both, because a timeout is an error whose result
	// is empty and an agent-reported failure is a result with no error, and the outcome vocabulary
	// distinguishes them.
	Result wire.ActionResultPayload
	Err    error
}

// RecordDispatch writes the history row and announcement for a refresh someone else dispatched.
//
// The outcome comes from the same mapping the Swarm path uses, so an unresolved outcome is
// `timeout` here too rather than a failure claiming the refresh did not happen. The digest is
// recorded only when the agent observed one: history says what is running, never what was expected.
func (ref *Refresher) RecordDispatch(ctx context.Context, record *DispatchRecord) error {
	outcome := OutcomeOfDispatch(record.Result, record.Err)

	// Both digests bare: the agent reports a container's digest as the repo digest it read from
	// RepoDigests, and history compares and renders them against the bare digests every other
	// refresh records.
	newDigest := sql.NullString{}

	if compose := record.Result.ComposeRefresh; compose != nil {
		if digest := image.DigestOf(compose.Digest); digest != "" {
			newDigest = sql.NullString{String: digest, Valid: true}
		}
	}

	oldDigest := image.DigestOf(record.OldDigest)

	detail := dispatchDetail(record)

	startedAt := record.StartedAt
	if startedAt.IsZero() {
		startedAt = time.Now().UTC()
	}

	metrics.RecordDigestRefresh(NeedsAttention(outcome))

	err := ref.queries.InsertImageUpdateRun(ctx, &db.InsertImageUpdateRunParams{
		ID:            uuid.New().String(),
		TargetType:    string(record.Target.Type),
		TargetID:      record.Target.ID,
		TargetName:    sql.NullString{String: record.Target.Name, Valid: record.Target.Name != ""},
		ImageRef:      record.ImageRef,
		OldDigest:     sql.NullString{String: oldDigest, Valid: oldDigest != ""},
		NewDigest:     newDigest,
		Outcome:       outcome,
		FailureClass:  dispatchFailureClass(record, outcome),
		FailureDetail: sql.NullString{String: detail, Valid: detail != ""},
		Actor:         record.Actor,
		StartedAt:     startedAt.UTC().Unix(),
		FinishedAt:    sql.NullInt64{Int64: time.Now().UTC().Unix(), Valid: true},
	})
	if err != nil {
		return fmt.Errorf("record image update run: %w", err)
	}

	ref.publishOutcome(record.Target, record.ImageRef, outcome, record.Actor)

	return nil
}

// dispatchDetail is the sentence the history row carries, built only from closed vocabularies and
// error text Runhold produced — never from the Compose CLI's own output, which never leaves the
// agent.
func dispatchDetail(record *DispatchRecord) string {
	if compose := record.Result.ComposeRefresh; compose != nil {
		switch {
		case compose.Refusal != "" && compose.Detail != "":
			return compose.Refusal + ": " + compose.Detail
		case compose.Refusal != "":
			return compose.Refusal
		case compose.Cause != "":
			return compose.Cause
		}
	}

	if record.Err != nil {
		return record.Err.Error()
	}

	if record.Result.Error != nil {
		return record.Result.Error.Message
	}

	return ""
}

// dispatchFailureClass classifies an outcome that needs looking at, from the agent's own fixed
// classification where there is one.
func dispatchFailureClass(record *DispatchRecord, outcome string) sql.NullString {
	if !NeedsAttention(outcome) {
		return sql.NullString{}
	}

	class := failureClassRefreshError
	if compose := record.Result.ComposeRefresh; compose != nil && compose.Failure != "" {
		class = compose.Failure
	}

	return sql.NullString{String: class, Valid: true}
}

// RecordSkip records a digest-refresh attempt that could not proceed because the registry was
// unreachable (eval.Class == ClassNoRemoteDigest). Unlike Apply, it never dispatches to an agent.
func (ref *Refresher) RecordSkip(
	ctx context.Context,
	svc *db.Service,
	eval *Evaluation,
	actor string,
) error {
	oldDigest := sql.NullString{}
	if svc.ImageDigest.Valid {
		oldDigest = svc.ImageDigest
	}

	startedAt := time.Now().UTC()

	failClass := failureClassNoRemoteDigest
	if eval.Check.FailureClass != "" {
		failClass = eval.Check.FailureClass
	}

	target := ServiceTarget(svc)

	err := ref.queries.InsertImageUpdateRun(ctx, &db.InsertImageUpdateRunParams{
		ID:           uuid.New().String(),
		TargetType:   string(target.Type),
		TargetID:     target.ID,
		TargetName:   sql.NullString{String: target.Name, Valid: target.Name != ""},
		ImageRef:     svc.ImageRef,
		OldDigest:    oldDigest,
		Outcome:      OutcomeSkipped,
		FailureClass: sql.NullString{String: failClass, Valid: true},
		FailureDetail: sql.NullString{
			String: "registry unreachable; remote digest could not be resolved",
			Valid:  true,
		},
		Actor:      actor,
		StartedAt:  startedAt.Unix(),
		FinishedAt: sql.NullInt64{Int64: time.Now().UTC().Unix(), Valid: true},
	})
	if err != nil {
		return fmt.Errorf("record image update run: %w", err)
	}

	return nil
}

func (ref *Refresher) publishOutcome(
	target TargetRef,
	imageRef, outcome, actor string,
) {
	if ref.bus == nil {
		return
	}

	// One event per outcome family: anything that needs an operator's attention — a failure, a
	// half-landed refresh, one nobody can account for — announces itself as a failure, and the
	// outcome travels in the payload so a subscriber that cares which it was can tell.
	evtType := eventbus.EventDigestRefreshApplied

	switch {
	case NeedsAttention(outcome):
		evtType = eventbus.EventDigestRefreshFailed
	case outcome == OutcomeSkipped:
		evtType = eventbus.EventDigestRefreshSkipped
	}

	payload := map[string]string{
		"targetType": string(target.Type),
		"targetId":   target.ID,
		"targetName": target.Name,
		"imageRef":   imageRef,
		"outcome":    outcome,
		"actor":      actor,
	}

	// `serviceId` stays on the payload for the targets that have one. Every existing subscriber —
	// the browser event stream, the timeline, the tests — keys off it, and a Swarm refresh losing
	// its service ID would break them all to no purpose. A Compose target simply has none, which
	// is why the generic triple is beside it rather than instead of it.
	if serviceID := target.ServiceID(); serviceID != "" {
		payload["serviceId"] = serviceID
	}

	ref.bus.Publish(eventbus.Event{Type: evtType, Payload: payload})
}

// buildRefreshPrevState captures the service's image fields for audit.
func buildRefreshPrevState(svc *db.Service) string {
	type prevState struct {
		Name        string `json:"name"`
		ImageRef    string `json:"imageRef"`
		ImageDigest string `json:"imageDigest,omitempty"`
	}

	digest := ""
	if svc.ImageDigest.Valid {
		digest = svc.ImageDigest.String
	}

	data, err := json.Marshal(prevState{
		Name:        svc.Name,
		ImageRef:    svc.ImageRef,
		ImageDigest: digest,
	})
	if err != nil {
		return ""
	}

	return string(data)
}

// dispatchCompose sends a Compose refresh through the same dispatcher every other mutation uses.
//
// It lives on the Refresher because that is what holds the dispatcher: the runner's Compose half
// decides *whether* to refresh, and this is the one place a refresh is actually sent from, so both
// halves of the product dispatch the same way.
func (ref *Refresher) dispatchCompose(
	ctx context.Context,
	opts *dispatcher.Options,
) (wire.ActionResultPayload, error) {
	//nolint:wrapcheck // the caller classifies this error; wrapping would hide ErrTargetBusy
	return ref.disp.Run(ctx, opts)
}
