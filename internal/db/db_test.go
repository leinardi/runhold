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

func migratedDB(t *testing.T) *db.Queries {
	t.Helper()

	database := openTestDB(t)
	ctx := context.Background()

	err := db.Migrate(ctx, database)
	if err != nil {
		t.Fatalf("migrate: %v", err)
	}

	return db.New(database)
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
	queries := migratedDB(t)
	ctx := context.Background()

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

	err := queries.InsertAuditEvent(ctx, params)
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

func TestInsertAndGetAgent(t *testing.T) {
	queries := migratedDB(t)
	ctx := context.Background()

	now := time.Now().UTC().Truncate(time.Second)

	params := &db.InsertAgentParams{
		AgentID:       "agent-001",
		TokenHash:     "hashvalue",
		Hostname:      "worker-01",
		OS:            "linux",
		Arch:          "amd64",
		EngineVersion: "27.0.0",
		SwarmRole:     "worker",
		EnrolledAt:    now,
	}

	err := queries.InsertAgent(ctx, params)
	if err != nil {
		t.Fatalf("insert agent: %v", err)
	}

	agent, err := queries.GetAgentByID(ctx, "agent-001")
	if err != nil {
		t.Fatalf("get agent: %v", err)
	}

	if agent.AgentID != "agent-001" {
		t.Errorf("agent_id: got %q, want %q", agent.AgentID, "agent-001")
	}

	if agent.Hostname != "worker-01" {
		t.Errorf("hostname: got %q, want %q", agent.Hostname, "worker-01")
	}

	if agent.OS != "linux" {
		t.Errorf("os: got %q, want %q", agent.OS, "linux")
	}

	if !agent.EnrolledAt.Equal(now) {
		t.Errorf("enrolled_at: got %v, want %v", agent.EnrolledAt, now)
	}

	if agent.LastSeenAt.Valid {
		t.Errorf("last_seen_at should be NULL before first heartbeat")
	}
}

func TestUpdateAgentLastSeen(t *testing.T) {
	queries := migratedDB(t)
	ctx := context.Background()

	now := time.Now().UTC().Truncate(time.Second)
	later := now.Add(time.Minute)

	params := &db.InsertAgentParams{
		AgentID:       "agent-002",
		TokenHash:     "hashvalue",
		Hostname:      "manager-01",
		OS:            "linux",
		Arch:          "arm64",
		EngineVersion: "27.0.0",
		SwarmRole:     "manager",
		EnrolledAt:    now,
	}

	err := queries.InsertAgent(ctx, params)
	if err != nil {
		t.Fatalf("insert agent: %v", err)
	}

	err = queries.UpdateAgentLastSeen(ctx, db.UpdateAgentLastSeenParams{
		AgentID:    "agent-002",
		LastSeenAt: later,
	})
	if err != nil {
		t.Fatalf("update last seen: %v", err)
	}

	agent, err := queries.GetAgentByID(ctx, "agent-002")
	if err != nil {
		t.Fatalf("get agent: %v", err)
	}

	if !agent.LastSeenAt.Valid {
		t.Fatal("last_seen_at should be set")
	}

	if !agent.LastSeenAt.Time.Equal(later) {
		t.Errorf("last_seen_at: got %v, want %v", agent.LastSeenAt.Time, later)
	}
}

func TestListAgents(t *testing.T) {
	queries := migratedDB(t)
	ctx := context.Background()

	now := time.Now().UTC().Truncate(time.Second)

	for _, agentID := range []string{"a1", "a2", "a3"} {
		err := queries.InsertAgent(ctx, &db.InsertAgentParams{
			AgentID:       agentID,
			TokenHash:     "h",
			Hostname:      agentID + ".example.com",
			OS:            "linux",
			Arch:          "amd64",
			EngineVersion: "27.0.0",
			SwarmRole:     "worker",
			EnrolledAt:    now,
		})
		if err != nil {
			t.Fatalf("insert agent %q: %v", agentID, err)
		}
	}

	agents, err := queries.ListAgents(ctx)
	if err != nil {
		t.Fatalf("list agents: %v", err)
	}

	if len(agents) != 3 {
		t.Errorf("expected 3 agents, got %d", len(agents))
	}
}

func TestUpsertAndListNodes(t *testing.T) {
	queries := migratedDB(t)
	ctx := context.Background()

	now := time.Now().UTC().Truncate(time.Second).Format(time.RFC3339)

	params := &db.UpsertNodeParams{
		NodeID:        "node-xyz",
		AgentID:       sql.NullString{String: "agent-001", Valid: true},
		Hostname:      "node-xyz.local",
		Role:          "manager",
		Availability:  "active",
		Status:        "ready",
		EngineVersion: "27.0.0",
		OS:            "linux",
		Arch:          "amd64",
		LastSeenAt:    sql.NullString{String: now, Valid: true},
	}

	err := queries.UpsertNode(ctx, params)
	if err != nil {
		t.Fatalf("upsert node: %v", err)
	}

	// Second upsert updates fields.
	params.Hostname = "node-xyz-renamed.local"

	err = queries.UpsertNode(ctx, params)
	if err != nil {
		t.Fatalf("upsert node second time: %v", err)
	}

	nodes, err := queries.ListNodes(ctx)
	if err != nil {
		t.Fatalf("list nodes: %v", err)
	}

	if len(nodes) != 1 {
		t.Fatalf("expected 1 node (upsert), got %d", len(nodes))
	}

	node := nodes[0]

	if node.NodeID != "node-xyz" {
		t.Errorf("node_id: got %q, want %q", node.NodeID, "node-xyz")
	}

	if node.Hostname != "node-xyz-renamed.local" {
		t.Errorf("hostname after update: got %q, want %q", node.Hostname, "node-xyz-renamed.local")
	}

	if node.OS != "linux" {
		t.Errorf("os: got %q, want %q", node.OS, "linux")
	}
}
