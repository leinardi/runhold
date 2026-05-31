/*
 * This file is part of DriftLock.
 *
 * Copyright (c) 2026 Roberto Leinardi
 *
 * DriftLock is free software: you can redistribute it and/or modify
 * it under the terms of the GNU General Public License as published by
 * the Free Software Foundation, either version 3 of the License, or
 * (at your option) any later version.
 *
 * DriftLock is distributed in the hope that it will be useful,
 * but WITHOUT ANY WARRANTY; without even the implied warranty of
 * MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
 * GNU General Public License for more details.
 *
 * You should have received a copy of the GNU General Public License
 * along with DriftLock.  If not, see <http://www.gnu.org/licenses/>.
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
