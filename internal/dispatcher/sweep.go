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

package dispatcher

import (
	"context"
	"log/slog"
	"time"

	"github.com/leinardi/runhold/internal/audit"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/logger"
)

const (
	// IntentExpiry is how old an in-flight intent may get before the sweep settles it.
	//
	// Comfortably beyond the longest action budget, so an operation that is merely slow settles
	// itself: reaching this age means the controller that owned the operation died before it could
	// record an outcome, and no live caller can still be waiting.
	IntentExpiry = 15 * time.Minute

	// SweepInterval is how often orphaned intents are looked for. Frequent enough that a target
	// does not stay leased for long after a crash, cheap enough to be a single indexed range scan.
	SweepInterval = time.Minute

	// quarantineReasonOrphaned marks a quarantine created because an intent was never settled by
	// the operation that owned it.
	quarantineReasonOrphaned = "orphaned_intent"

	// orphanErrorDetail is the audit error detail for a swept intent.
	orphanErrorDetail = "controller did not record an outcome before the intent expired"
)

// StartIntentSweep runs the orphaned-intent sweep until ctx is canceled.
//
// Its job is the one gap the in-process lifecycle cannot cover: a controller that dies between
// dispatching and settling leaves an intent holding a target's lease with nobody left to release
// it. The sweep converts each such intent — through the *same* claim-append-delete transaction the
// normal path uses, not a special case — into an `indeterminate` audit event plus a quarantine.
//
// Coverage is therefore continuous: the intent keeps blocking dispatch right up to the moment the
// quarantine that replaces it is committed, in one transaction. The target is never momentarily
// free between "intent abandoned" and "quarantine created", which is exactly the window a
// cleanup-then-quarantine design would open.
func (disp *Dispatcher) StartIntentSweep(ctx context.Context) {
	go func() {
		ticker := time.NewTicker(SweepInterval)
		defer ticker.Stop()

		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				disp.SweepExpiredIntents(ctx, time.Now().UTC())
			}
		}
	}()
}

// SweepExpiredIntents settles every intent older than IntentExpiry as of now. Exported so tests and
// the periodic loop can run one pass synchronously rather than waiting on the ticker.
func (disp *Dispatcher) SweepExpiredIntents(ctx context.Context, now time.Time) {
	disp.sweep(ctx, now, now.Add(-IntentExpiry))
}

// SweepAllIntents settles every intent regardless of age. It is only valid at startup: an intent
// that exists before this process has dispatched anything cannot belong to a live operation, so
// waiting out IntentExpiry would leave those targets leased — and callers getting 409s — for up to
// fifteen more minutes after a crash, for no gain.
//
// Runhold runs a single controller (technical-stack/decisions.md), so there is no peer whose
// in-flight operation this could settle out from under.
func (disp *Dispatcher) SweepAllIntents(ctx context.Context, now time.Time) {
	disp.sweep(ctx, now, now)
}

// sweep settles every intent started at or before cutoff.
func (disp *Dispatcher) sweep(ctx context.Context, now, cutoff time.Time) {
	if disp.queries == nil {
		return
	}

	intents, err := disp.queries.ListExpiredActionIntents(ctx, cutoff)
	if err != nil {
		logger.L().Warn("intent sweep: listing expired intents failed",
			slog.String("err", err.Error()))

		return
	}

	for idx := range intents {
		disp.settleOrphan(ctx, &intents[idx], now)
	}
}

// settleOrphan records one abandoned intent as indeterminate and quarantines its target.
//
// Always quarantines, regardless of the action's own QuarantineOnIndeterminate policy: that policy
// answers "is repeating this action harmless?", and here Runhold does not know what the action even
// did — the controller that dispatched it is gone. An operator has to look.
func (disp *Dispatcher) settleOrphan(ctx context.Context, intent *db.ActionIntent, now time.Time) {
	claimed, err := disp.queries.SettleAction(ctx, &db.SettleActionParams{
		Audit: db.InsertAuditEventParams{
			OperationID:  intent.OperationID,
			RunID:        intent.RunID,
			Trigger:      intent.Trigger,
			Actor:        intent.Actor,
			TargetType:   intent.TargetType,
			TargetID:     intent.TargetID,
			TargetName:   intent.TargetName,
			NodeID:       intent.NodeID,
			Action:       intent.Action,
			PrevState:    intent.PrevState,
			Result:       string(audit.ResultIndeterminate),
			ErrorDetails: nullString(orphanErrorDetail),
			StartedAt:    intent.StartedAt,
			EndedAt:      sqlNullNow(now),
			Outcome:      audit.MarshalOutcome(orphanOutcome()),
		},
		Quarantine: &db.ActionQuarantine{
			TargetType:  intent.TargetType,
			TargetID:    intent.TargetID,
			OperationID: intent.OperationID,
			Reason:      quarantineReasonOrphaned,
			CreatedAt:   now,
		},
	})
	if err != nil {
		logger.L().Warn("intent sweep: settling orphaned intent failed",
			slog.String("operation_id", intent.OperationID),
			slog.String("err", err.Error()))

		return
	}

	if !claimed {
		// The owning operation completed between the list and the claim. Its own outcome is the
		// true one and it has already been recorded.
		return
	}

	logger.L().Warn("intent sweep: settled orphaned action as indeterminate",
		slog.String("operation_id", intent.OperationID),
		slog.String("target", intent.TargetType+"/"+intent.TargetID),
		slog.String("action", intent.Action),
	)

	disp.publishOrphan(intent, now)
}

func (disp *Dispatcher) publishOrphan(intent *db.ActionIntent, now time.Time) {
	if disp.publisher == nil {
		return
	}

	disp.publisher.PublishAudit(&audit.Event{
		OperationID:  intent.OperationID,
		RunID:        intent.RunID.String,
		Trigger:      audit.Trigger(intent.Trigger),
		Actor:        intent.Actor,
		TargetType:   audit.TargetType(intent.TargetType),
		TargetID:     intent.TargetID,
		TargetName:   intent.TargetName.String,
		NodeID:       intent.NodeID.String,
		Action:       intent.Action,
		PrevState:    intent.PrevState.String,
		Result:       audit.ResultIndeterminate,
		ErrorDetails: orphanErrorDetail,
		Outcome:      orphanOutcome(),
		StartedAt:    intent.StartedAt,
		EndedAt:      now,
	})
}

// orphanOutcome is the phrase for an intent nobody ever answered. Static: the controller that
// dispatched it is gone, so there is nothing else known about what the action did.
func orphanOutcome() *audit.Outcome {
	return errorOutcome(audit.ErrOrphaned)
}
