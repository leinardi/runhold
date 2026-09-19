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
	"database/sql"
	"errors"
	"log/slog"
	"time"

	"github.com/leinardi/runhold/internal/audit"
	"github.com/leinardi/runhold/internal/dispatcher"
	"github.com/leinardi/runhold/internal/imagecheck/checkmodel"
	"github.com/leinardi/runhold/internal/logger"
)

// skipAuditAction is recorded when a scheduled run decides, before dispatching anything, not to
// refresh a target. Its target types are service and compose_service, both already allowed by the
// audit table's CHECK.
const skipAuditAction = "refresh.skipped"

// runIdentity is who a run is acting as. It travels with the target evaluators because a skip they
// decide on is an audit event, and an audit row has to say what triggered it and on whose behalf.
type runIdentity struct {
	Trigger audit.Trigger
	Actor   string
}

// refreshSkip is one target's decision not to refresh, in the closed vocabulary the console renders
// a phrase from. detail is the sentence the run report already carries; it goes to error_details,
// where free text belongs and is redacted.
type refreshSkip struct {
	phase  audit.ReasonPhase
	reason audit.ReasonSlug
	detail string
}

// noteRefreshSkip records a skip when it is new information about this target, and stays silent
// when it is not.
//
// The rule is state change, not occurrence. A registry that keeps answering 401, or a tag that
// stays pinned, is decided again on every scan tick — auditing each one would add hundreds of rows
// a tick that all say the same thing, and the log would stop being readable exactly where it
// matters. So a row is written only when the last thing recorded about this target is not already
// this same skip. Comparing against the last event of any kind, rather than the last skip, is what
// makes the recovery visible: once the target actually refreshes, that refresh is the newest record
// and the next skip is new information again.
//
// A dry run writes nothing at all: a preview is not an event.
func (rn *Runner) noteRefreshSkip(
	ctx context.Context,
	identity runIdentity,
	ref TargetRef,
	nodeID string,
	dryRun bool,
	skip refreshSkip,
) {
	if rn.auditor == nil || rn.queries == nil || dryRun {
		return
	}

	outcome := &audit.Outcome{
		Kind:   audit.KindReason,
		Reason: &audit.ReasonOutcome{Phase: skip.phase, Reason: skip.reason},
	}

	// Checked before the row is written, not after. An outcome that does not validate is stored as
	// NULL and a trigger outside the CHECK fails the insert — and since the deduper compares against
	// the last recorded skip, either one would make every scan tick write the row again: an
	// unrenderable skip would become the one thing in the log that never stops repeating.
	if !outcome.Valid() || !identity.Trigger.Valid() {
		logger.L().Warn("skip refresh skip audit: event would not validate",
			slog.String("target_id", ref.ID),
			slog.String("phase", string(skip.phase)),
			slog.String("reason", string(skip.reason)),
			slog.String("trigger", string(identity.Trigger)))

		return
	}

	if rn.skipAlreadyRecorded(ctx, ref, skip) {
		return
	}

	runID, _ := audit.RunIDFromContext(ctx)
	now := time.Now().UTC()

	err := rn.auditor.Record(ctx, &audit.Event{
		RunID:      runID,
		Trigger:    identity.Trigger,
		Actor:      identity.Actor,
		TargetType: ref.Type,
		TargetID:   ref.ID,
		TargetName: ref.Name,
		NodeID:     nodeID,
		Action:     skipAuditAction,
		// The run reached a decision and carried it out: not refreshing is what happened, not a
		// failure to do so.
		Result:       audit.ResultSuccess,
		ErrorDetails: skip.detail,
		Outcome:      outcome,
		StartedAt:    now,
		EndedAt:      now,
	})
	if err != nil {
		logger.L().Warn("record refresh skip audit",
			slog.String("target_id", ref.ID),
			slog.String("reason", string(skip.reason)),
			slog.String("err", err.Error()))
	}
}

// skipAlreadyRecorded reports whether the newest audit event about this target is already this same
// skip, phase and reason both.
//
// A query failure answers false: a duplicate row is a smaller loss than a skip nobody recorded.
func (rn *Runner) skipAlreadyRecorded(
	ctx context.Context,
	ref TargetRef,
	skip refreshSkip,
) bool {
	last, err := rn.queries.GetLastAuditEventForTarget(ctx, string(ref.Type), ref.ID)
	if err != nil {
		if !errors.Is(err, sql.ErrNoRows) {
			logger.L().Warn("read last audit event for refresh skip",
				slog.String("target_id", ref.ID), slog.String("err", err.Error()))
		}

		// Nothing recorded about this target yet, or the read failed: either way this skip is not
		// known to be already on the record.
		return false
	}

	if last.Action != skipAuditAction || !last.Outcome.Valid {
		return false
	}

	outcome, ok := audit.ParseOutcome([]byte(last.Outcome.String))
	if !ok || outcome.Reason == nil {
		return false
	}

	// Phase as well as reason: the same slug can be decided in more than one phase — an image
	// state is a preflight answer on one path and a policy answer on another — and a target that
	// moved between them changed what the log has to say about it.
	return outcome.Reason.Reason == skip.reason && outcome.Reason.Phase == skip.phase
}

// composeTargetRef is one Compose workload's audit identity, spelled once so the report line, the
// dispatch record and a skip row cannot disagree about what they are about.
func composeTargetRef(target *composeTarget) TargetRef {
	return TargetRef{
		Type: audit.TargetComposeService,
		ID:   target.id,
		Name: target.project + "/" + target.service,
	}
}

// composeNode is the node a Compose workload runs on, or empty when it has no instance to ask.
//
// A target with no instances is not expected here — composeTargets builds them from containers —
// but a skip row is written on paths that exist precisely because the fleet is in an odd shape, and
// an index panic there would take down the run it was reporting on.
func composeNode(target *composeTarget) string {
	if len(target.instances) == 0 {
		return ""
	}

	return nodeOf(target.instances[0])
}

// busySkipReason names which of the two lease refusals happened.
func busySkipReason(err error) audit.ReasonSlug {
	if errors.Is(err, dispatcher.ErrTargetQuarantined) {
		return audit.ReasonQuarantined
	}

	return audit.ReasonTargetBusy
}

// reasonForImageState maps an image-check state onto the closed reason vocabulary.
//
// The state slug is what is stored, never registryFailureDetail's sentence: for a missing
// credential that function returns the engine's own failure text verbatim, which is arbitrary prose
// that can name a registry URL.
func reasonForImageState(state string) audit.ReasonSlug {
	switch state {
	case checkmodel.StateCurrent:
		return audit.ReasonCurrent
	case checkmodel.StateUpdateAvailable:
		return audit.ReasonUpdateAvailable
	case checkmodel.StatePinned:
		return audit.ReasonPinned
	case checkmodel.StateSemverPinned:
		return audit.ReasonSemverPinned
	case checkmodel.StateMonitor:
		return audit.ReasonMonitor
	case checkmodel.StateAuthFailed:
		return audit.ReasonAuthFailed
	case checkmodel.StateForbidden:
		return audit.ReasonForbidden
	case checkmodel.StateRegistryError:
		return audit.ReasonRegistryError
	case checkmodel.StateManifestMismatch:
		return audit.ReasonManifestMismatch
	case checkmodel.StateMajorAvailable:
		return audit.ReasonMajorAvailable
	case checkmodel.StateNoCredential:
		return audit.ReasonNoCredentialSet
	case "":
		// No check has resolved this image yet, so there is no state to report.
		return audit.ReasonNoImageCheck
	default:
		// A check answered with a state this build has no name for. Saying so is honest; reporting
		// it as "no check yet" would not be.
		return audit.ReasonUnknownImageState
	}
}
