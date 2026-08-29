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

package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/leinardi/runhold/internal/db/sqlcgen"
)

// ErrTargetBusy is returned when a target already has an in-flight action holding its dispatch
// lease. Callers turn this into 409 Conflict naming the operation that holds it.
var ErrTargetBusy = errors.New("target already has an action in flight")

// ErrNoIntent is returned when no intent exists for a target or operation.
var ErrNoIntent = errors.New("no action intent")

// ErrNoQuarantine is returned when a target is not quarantined.
var ErrNoQuarantine = errors.New("target is not quarantined")

// ActionIntent mirrors a row in the action_intents table — see migration 030. It records that a
// mutation is about to be dispatched, and its existence is the target's dispatch lease.
type ActionIntent struct {
	OperationID string
	Trigger     string
	Actor       string
	TargetType  string
	TargetID    string
	TargetName  sql.NullString
	NodeID      sql.NullString
	Action      string
	PrevState   sql.NullString
	RunID       sql.NullString
	StartedAt   time.Time
}

// ActionQuarantine mirrors a row in the action_quarantines table — see migration 030.
type ActionQuarantine struct {
	TargetType  string
	TargetID    string
	OperationID string
	Reason      string
	CreatedAt   time.Time
}

// AcquireActionIntent records the intent and, by doing so, takes the target's dispatch lease.
//
// Returns ErrTargetBusy when another operation already holds it. The caller must treat any error
// here as "do not dispatch": an unrecordable mutation must not happen, because it would run with
// no way to account for it afterwards.
func (qrs *Queries) AcquireActionIntent(ctx context.Context, intent *ActionIntent) error {
	err := qrs.generated.InsertActionIntent(ctx, sqlcgen.InsertActionIntentParams{
		OperationID: intent.OperationID,
		Trigger:     intent.Trigger,
		Actor:       intent.Actor,
		TargetType:  intent.TargetType,
		TargetID:    intent.TargetID,
		TargetName:  intent.TargetName,
		NodeID:      intent.NodeID,
		Action:      intent.Action,
		PrevState:   intent.PrevState,
		RunID:       intent.RunID,
		StartedAt:   intent.StartedAt.UTC().Format(time.RFC3339),
	})
	if err != nil {
		if isUniqueViolation(err) {
			return ErrTargetBusy
		}

		return fmt.Errorf("acquire action intent for %s/%s: %w",
			intent.TargetType, intent.TargetID, err)
	}

	return nil
}

// GetActionIntentByTarget returns the intent currently holding a target's lease, or ErrNoIntent.
func (qrs *Queries) GetActionIntentByTarget(
	ctx context.Context,
	targetType, targetID string,
) (*ActionIntent, error) {
	row, err := qrs.generated.GetActionIntentByTarget(ctx, sqlcgen.GetActionIntentByTargetParams{
		TargetType: targetType,
		TargetID:   targetID,
	})
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNoIntent
		}

		return nil, fmt.Errorf("get action intent for %s/%s: %w", targetType, targetID, err)
	}

	intent, convErr := actionIntentFromRow(&row)
	if convErr != nil {
		return nil, convErr
	}

	return &intent, nil
}

// ListExpiredActionIntents returns intents started before the cutoff, oldest first — the sweep's
// input. See migration 030 for why an intent this old cannot still have a live caller.
func (qrs *Queries) ListExpiredActionIntents(
	ctx context.Context,
	before time.Time,
) ([]ActionIntent, error) {
	rows, err := qrs.generated.ListExpiredActionIntents(
		ctx, before.UTC().Format(time.RFC3339),
	)
	if err != nil {
		return nil, fmt.Errorf("list expired action intents: %w", err)
	}

	intents := make([]ActionIntent, 0, len(rows))

	for idx := range rows {
		intent, convErr := actionIntentFromRow(&rows[idx])
		if convErr != nil {
			return nil, convErr
		}

		intents = append(intents, intent)
	}

	return intents, nil
}

// SettleActionParams describes one outcome being recorded for an in-flight action.
type SettleActionParams struct {
	// Audit is the single event appended for this operation. Its OperationID identifies the
	// intent being claimed.
	Audit InsertAuditEventParams
	// Quarantine, when non-nil, blocks further dispatch against the target. Required whenever the
	// outcome is indeterminate for an action whose repetition is not harmless.
	Quarantine *ActionQuarantine
}

// SettleAction is the claim-append-delete primitive, and the only way an in-flight action's
// outcome is ever recorded.
//
// One transaction does three things: claim the intent (guarded on it still existing), append
// exactly one audit event, and delete the intent — plus record a quarantine when the outcome
// demands one. It reports whether it claimed; false means another settler got there first and the
// caller must not treat its own outcome as recorded.
//
// "Append then delete" as two statements is not enough. A crash between them leaves an intent the
// sweep would settle a second time, and a concurrent sweep racing a completing action would drive
// both into the same operation_id — which is NOT NULL UNIQUE, so one of them fails hard. Both
// paths therefore run this identical transaction; the sweep is not a special case, just a
// different caller with a different result value.
func (qrs *Queries) SettleAction(ctx context.Context, params *SettleActionParams) (bool, error) {
	settleTx, qtx, err := qrs.BeginTx(ctx)
	if err != nil {
		return false, fmt.Errorf("begin settle transaction: %w", err)
	}
	defer func() { _ = settleTx.Rollback() }() // no-op once Commit has succeeded

	claimed, err := qtx.generated.DeleteActionIntent(ctx, params.Audit.OperationID)
	if err != nil {
		return false, fmt.Errorf("claim action intent %q: %w", params.Audit.OperationID, err)
	}

	if claimed == 0 {
		// Already settled by whoever won the race. Committing the (empty) transaction and
		// reporting false is the whole point: exactly one audit event exists per operation.
		return false, nil
	}

	err = qtx.InsertAuditEvent(ctx, &params.Audit)
	if err != nil {
		return false, fmt.Errorf("append audit event %q: %w", params.Audit.OperationID, err)
	}

	if params.Quarantine != nil {
		err = qtx.generated.UpsertActionQuarantine(ctx, sqlcgen.UpsertActionQuarantineParams{
			TargetType:  params.Quarantine.TargetType,
			TargetID:    params.Quarantine.TargetID,
			OperationID: params.Quarantine.OperationID,
			Reason:      params.Quarantine.Reason,
			CreatedAt:   params.Quarantine.CreatedAt.UTC().Format(time.RFC3339),
		})
		if err != nil {
			return false, fmt.Errorf("record quarantine for %s/%s: %w",
				params.Quarantine.TargetType, params.Quarantine.TargetID, err)
		}
	}

	err = settleTx.Commit()
	if err != nil {
		return false, fmt.Errorf("commit settle transaction: %w", err)
	}

	return true, nil
}

// GetActionQuarantine returns a target's quarantine, or ErrNoQuarantine.
func (qrs *Queries) GetActionQuarantine(
	ctx context.Context,
	targetType, targetID string,
) (*ActionQuarantine, error) {
	row, err := qrs.generated.GetActionQuarantine(ctx, sqlcgen.GetActionQuarantineParams{
		TargetType: targetType,
		TargetID:   targetID,
	})
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNoQuarantine
		}

		return nil, fmt.Errorf("get quarantine for %s/%s: %w", targetType, targetID, err)
	}

	quarantine, convErr := actionQuarantineFromRow(&row)
	if convErr != nil {
		return nil, convErr
	}

	return &quarantine, nil
}

// ListActionQuarantines returns every quarantine, oldest first.
func (qrs *Queries) ListActionQuarantines(ctx context.Context) ([]ActionQuarantine, error) {
	rows, err := qrs.generated.ListActionQuarantines(ctx)
	if err != nil {
		return nil, fmt.Errorf("list action quarantines: %w", err)
	}

	quarantines := make([]ActionQuarantine, 0, len(rows))

	for idx := range rows {
		quarantine, convErr := actionQuarantineFromRow(&rows[idx])
		if convErr != nil {
			return nil, convErr
		}

		quarantines = append(quarantines, quarantine)
	}

	return quarantines, nil
}

// DeleteActionQuarantine clears a target's quarantine, reporting whether one existed. The caller
// is responsible for the audit event that records the acknowledgement.
func (qrs *Queries) DeleteActionQuarantine(
	ctx context.Context,
	targetType, targetID string,
) (bool, error) {
	rows, err := qrs.generated.DeleteActionQuarantine(ctx, sqlcgen.DeleteActionQuarantineParams{
		TargetType: targetType,
		TargetID:   targetID,
	})
	if err != nil {
		return false, fmt.Errorf("clear quarantine for %s/%s: %w", targetType, targetID, err)
	}

	return rows > 0, nil
}

// isUniqueViolation reports whether err is SQLite's unique-constraint failure.
//
// Matched on the message rather than a driver error type: modernc.org/sqlite surfaces this as a
// plain error whose text carries the constraint, and the alternative — probing for the row first —
// would reintroduce exactly the race the UNIQUE index exists to close.
func isUniqueViolation(err error) bool {
	return err != nil && strings.Contains(err.Error(), "UNIQUE constraint failed")
}

func actionIntentFromRow(row *sqlcgen.ActionIntent) (ActionIntent, error) {
	startedAt, err := time.Parse(time.RFC3339, row.StartedAt)
	if err != nil {
		return ActionIntent{}, fmt.Errorf(
			"parse intent %q started_at %q: %w", row.OperationID, row.StartedAt, err,
		)
	}

	return ActionIntent{
		OperationID: row.OperationID,
		Trigger:     row.Trigger,
		Actor:       row.Actor,
		TargetType:  row.TargetType,
		TargetID:    row.TargetID,
		TargetName:  row.TargetName,
		NodeID:      row.NodeID,
		Action:      row.Action,
		PrevState:   row.PrevState,
		RunID:       row.RunID,
		StartedAt:   startedAt,
	}, nil
}

func actionQuarantineFromRow(row *sqlcgen.ActionQuarantine) (ActionQuarantine, error) {
	createdAt, err := time.Parse(time.RFC3339, row.CreatedAt)
	if err != nil {
		return ActionQuarantine{}, fmt.Errorf(
			"parse quarantine %s/%s created_at %q: %w",
			row.TargetType, row.TargetID, row.CreatedAt, err,
		)
	}

	return ActionQuarantine{
		TargetType:  row.TargetType,
		TargetID:    row.TargetID,
		OperationID: row.OperationID,
		Reason:      row.Reason,
		CreatedAt:   createdAt,
	}, nil
}
