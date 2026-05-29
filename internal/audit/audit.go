/*
 * Copyright 2026 Roberto Leinardi.
 *
 * Licensed under the Apache License, Version 2.0 (the "License");
 * you may not use this file except in compliance with the License.
 * You may obtain a copy of the License at
 *
 *     https://www.apache.org/licenses/LICENSE-2.0
 *
 * Unless required by applicable law or agreed to in writing, software
 * distributed under the License is distributed on an "AS IS" BASIS,
 * WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
 * See the License for the specific language governing permissions and
 * limitations under the License.
 */

package audit

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/leinardi/driftlock/internal/db"
)

// Trigger identifies what initiated an audit event.
type Trigger string

const (
	TriggerManual   Trigger = "manual"
	TriggerSchedule Trigger = "schedule"
	TriggerAPIToken Trigger = "api_token"
)

// TargetType classifies the resource acted on.
type TargetType string

const (
	TargetService    TargetType = "service"
	TargetContainer  TargetType = "container"
	TargetNode       TargetType = "node"
	TargetAgent      TargetType = "agent"
	TargetJob        TargetType = "job"
	TargetAgentToken TargetType = "agent_token"
)

// Result records the outcome of an audited operation.
type Result string

const (
	ResultSuccess Result = "success"
	ResultFailure Result = "failure"
	ResultPartial Result = "partial"
)

// Event carries the data for a single auditable operation.
type Event struct {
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

// Record writes evt to the audit_events table with a generated operation ID.
func (aud *dbAuditor) Record(ctx context.Context, evt *Event) error {
	params := &db.InsertAuditEventParams{
		OperationID:  uuid.New().String(),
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
