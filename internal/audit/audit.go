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

package audit

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/leinardi/runhold/internal/db"
)

// Trigger identifies what initiated an audit event.
type Trigger string

const (
	TriggerManual   Trigger = "manual"
	TriggerSchedule Trigger = "schedule"
	TriggerAPIToken Trigger = "api_token"
)

// Valid reports whether the trigger is one the audit_events CHECK constraint accepts.
//
// A writer that assembles an event from values threaded through several layers can check here
// rather than discover the constraint as a failed insert per row.
func (trg Trigger) Valid() bool {
	switch trg {
	case TriggerManual, TriggerSchedule, TriggerAPIToken:
		return true
	default:
		return false
	}
}

// TargetType classifies the resource acted on.
type TargetType string

const (
	TargetService    TargetType = "service"
	TargetContainer  TargetType = "container"
	TargetNode       TargetType = "node"
	TargetAgent      TargetType = "agent"
	TargetJob        TargetType = "job"
	TargetAgentToken TargetType = "agent_token"
	// TargetNetwork and the three kinds after it are what v0.6 Phase 3 can remove;
	// TargetComposeService is separate because a Compose refresh targets a whole cmp_ workload
	// rather than any single container, so it needs a target type of its own -- see migration 030.
	TargetNetwork        TargetType = "network"
	TargetVolume         TargetType = "volume"
	TargetConfig         TargetType = "config"
	TargetSecret         TargetType = "secret"
	TargetComposeService TargetType = "compose_service"
)

// Result records the outcome of an audited operation.
type Result string

const (
	ResultSuccess Result = "success"
	ResultFailure Result = "failure"
	ResultPartial Result = "partial"
	// ResultIndeterminate means the mutation may or may not have taken effect: a forced kill, a
	// lost transport, or an intent the sweep settled without ever learning the answer. It is a
	// terminal decision about what is knowable, never a placeholder for "still running" -- an
	// audit event is appended only once an outcome is decided. A target settled this way is
	// quarantined from further dispatch until an operator acknowledges it (migration 030).
	ResultIndeterminate Result = "indeterminate"
)

// Event carries the data for a single auditable operation.
type Event struct {
	// OperationID is the externally generated UUID for this operation.
	// When empty, Record generates a new UUID automatically.
	OperationID string
	// RunID links this event to a maintenance run (job.run and any per-node dispatch audits
	// it triggered share one RunID across their distinct OperationIDs). Empty for events not
	// tied to a maintenance run.
	RunID        string
	Trigger      Trigger
	Actor        string
	TargetType   TargetType
	TargetID     string
	TargetName   string
	NodeID       string
	Action       string
	PrevState    string
	Result       Result
	ErrorDetails string
	StartedAt    time.Time
	EndedAt      time.Time
	// Outcome says what the operation actually did, structured so the console can render it as a
	// localized phrase. Nil where the action name is the whole phrase (inventory.refresh,
	// debug_write, and the historical inspect.* rows written while inspects were still audited) or
	// where nothing knows the answer yet.
	Outcome *Outcome
}

// MarshalOutcome renders evt.Outcome for storage. A nil outcome stores NULL, and so does one that
// does not validate or cannot be marshaled, rather than failing the write: the audit row itself
// matters more than the phrase on it.
//
// The validity gate is what makes "the column holds no free text" a fact rather than an intention.
// Part of an outcome originates in an agent's answer, so an unvalidated one could put prose — or a
// credential-bearing URL — into a column nothing downstream redacts.
func (evt *Event) MarshalOutcome() sql.NullString {
	return MarshalOutcome(evt.Outcome)
}

// MarshalOutcome renders an outcome for storage, for a writer that appends its audit row directly
// rather than through Record — the dispatcher, which writes inside its settle transaction.
func MarshalOutcome(outcome *Outcome) sql.NullString {
	if !outcome.Valid() {
		return sql.NullString{}
	}

	data, err := json.Marshal(outcome)
	if err != nil {
		return sql.NullString{}
	}

	return sql.NullString{String: string(data), Valid: true}
}

// Auditor persists audit events.
type Auditor interface {
	Record(ctx context.Context, evt *Event) error
}

type dbAuditor struct {
	queries *db.Queries
}

// New returns an Auditor backed by the given queries.
//
//nolint:ireturn // Auditor interface returned for dependency injection
func New(queries *db.Queries) Auditor {
	return &dbAuditor{queries: queries}
}

// Record writes evt to the audit_events table.
// If evt.OperationID is empty, a new UUID is generated automatically.
func (aud *dbAuditor) Record(ctx context.Context, evt *Event) error {
	opID := evt.OperationID
	if opID == "" {
		opID = uuid.New().String()
		// Write the generated ID back so downstream consumers (event bus, external sinks) export
		// the same operation ID that was persisted — correlation depends on it (security.md §5.7).
		evt.OperationID = opID
	}

	params := &db.InsertAuditEventParams{
		OperationID:  opID,
		RunID:        toNullString(evt.RunID),
		Trigger:      string(evt.Trigger),
		Actor:        evt.Actor,
		TargetType:   string(evt.TargetType),
		TargetID:     evt.TargetID,
		TargetName:   toNullString(evt.TargetName),
		NodeID:       toNullString(evt.NodeID),
		Action:       evt.Action,
		PrevState:    toNullString(evt.PrevState),
		Result:       string(evt.Result),
		ErrorDetails: toNullString(evt.ErrorDetails),
		StartedAt:    evt.StartedAt,
		EndedAt:      toNullTime(evt.EndedAt),
		Outcome:      evt.MarshalOutcome(),
	}

	err := aud.queries.InsertAuditEvent(ctx, params)
	if err != nil {
		return fmt.Errorf("record audit event: %w", err)
	}

	return nil
}

func toNullString(val string) sql.NullString {
	return sql.NullString{String: val, Valid: val != ""}
}

func toNullTime(val time.Time) sql.NullTime {
	return sql.NullTime{Time: val, Valid: !val.IsZero()}
}
