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

package db_test

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/leinardi/driftlock/internal/db"
)

func openTestDB(t *testing.T) *sql.DB {
	t.Helper()

	database, err := db.Open(context.Background(), ":memory:")
	if err != nil {
		t.Fatalf("open: %v", err)
	}

	t.Cleanup(func() { _ = database.Close() })

	return database
}

func TestOpen_ReturnsDB(t *testing.T) {
	database := openTestDB(t)
	if database == nil {
		t.Fatal("expected non-nil db")
	}
}

func TestMigrate_CreatesAuditEventsTable(t *testing.T) {
	database := openTestDB(t)
	ctx := context.Background()

	err := db.Migrate(ctx, database)
	if err != nil {
		t.Fatalf("migrate: %v", err)
	}

	_, err = database.ExecContext(ctx, "SELECT 1 FROM audit_events LIMIT 1")
	if err != nil {
		t.Fatalf("audit_events table not found: %v", err)
	}
}

func TestInsertAndListAuditEvents(t *testing.T) {
	database := openTestDB(t)
	ctx := context.Background()

	err := db.Migrate(ctx, database)
	if err != nil {
		t.Fatalf("migrate: %v", err)
	}

	queries := db.New(database)
	now := time.Now().UTC().Truncate(time.Second)

	params := &db.InsertAuditEventParams{
		OperationID: "test-op-id-123",
		Trigger:     "manual",
		Actor:       "admin",
		TargetType:  "service",
		TargetID:    "svc-abc",
		Action:      "restart",
		Result:      "success",
		StartedAt:   now,
	}

	err = queries.InsertAuditEvent(ctx, params)
	if err != nil {
		t.Fatalf("insert: %v", err)
	}

	events, err := queries.ListAuditEvents(ctx, db.ListAuditEventsParams{Limit: 10, Offset: 0})
	if err != nil {
		t.Fatalf("list: %v", err)
	}

	if len(events) != 1 {
		t.Fatalf("expected 1 event, got %d", len(events))
	}

	evt := events[0]

	if evt.OperationID != "test-op-id-123" {
		t.Errorf("operation_id: got %q, want %q", evt.OperationID, "test-op-id-123")
	}

	if evt.Actor != "admin" {
		t.Errorf("actor: got %q, want %q", evt.Actor, "admin")
	}

	if !evt.StartedAt.Equal(now) {
		t.Errorf("started_at: got %v, want %v", evt.StartedAt, now)
	}
}
