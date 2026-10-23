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

package db_test

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/pressly/goose/v3"

	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/db/dbtest"
	"github.com/leinardi/runhold/internal/db/migrations"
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

	return dbtest.Queries(t)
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

// TestListAuditEventsFiltered_ScansEveryColumn guards the one coupling in this package with no
// compiler check behind it: auditListFilteredSQL's column list and the positional rows.Scan that
// reads it. Adding a column to the SELECT but not the Scan — or at a different index — compiles
// cleanly and fails, or silently mis-assigns, only at runtime. Every column is populated and every
// field asserted, so a shifted index cannot pass.
func TestListAuditEventsFiltered_ScansEveryColumn(t *testing.T) {
	queries := migratedDB(t)
	ctx := context.Background()

	startedAt := time.Date(2026, time.March, 4, 9, 30, 0, 0, time.UTC)
	endedAt := startedAt.Add(time.Minute)

	params := &db.InsertAuditEventParams{
		OperationID:  "op-every-column",
		RunID:        sql.NullString{String: "run-1", Valid: true},
		Trigger:      "schedule",
		Actor:        "scheduler",
		TargetType:   "container",
		TargetID:     "ctr-1",
		TargetName:   sql.NullString{String: "api", Valid: true},
		NodeID:       sql.NullString{String: "node-1", Valid: true},
		Action:       "container.restart",
		PrevState:    sql.NullString{String: `{"status":"running"}`, Valid: true},
		Result:       "failure",
		ErrorDetails: sql.NullString{String: "container is not running", Valid: true},
		StartedAt:    startedAt,
		EndedAt:      sql.NullTime{Time: endedAt, Valid: true},
		Outcome: sql.NullString{
			String: `{"kind":"error","error":{"code":"conflict"}}`,
			Valid:  true,
		},
	}

	err := queries.InsertAuditEvent(ctx, params)
	if err != nil {
		t.Fatalf("insert: %v", err)
	}

	events, err := queries.ListAuditEventsFiltered(ctx, &db.AuditFilterParams{Limit: 10})
	if err != nil {
		t.Fatalf("list filtered: %v", err)
	}

	if len(events) != 1 {
		t.Fatalf("expected 1 event, got %d", len(events))
	}

	evt := events[0]

	checks := []struct {
		field string
		got   any
		want  any
	}{
		{"operation_id", evt.OperationID, params.OperationID},
		{"run_id", evt.RunID, params.RunID},
		{"trigger", evt.Trigger, params.Trigger},
		{"actor", evt.Actor, params.Actor},
		{"target_type", evt.TargetType, params.TargetType},
		{"target_id", evt.TargetID, params.TargetID},
		{"target_name", evt.TargetName, params.TargetName},
		{"node_id", evt.NodeID, params.NodeID},
		{"action", evt.Action, params.Action},
		{"prev_state", evt.PrevState, params.PrevState},
		{"result", evt.Result, params.Result},
		{"error_details", evt.ErrorDetails, params.ErrorDetails},
		{"outcome", evt.Outcome, params.Outcome},
	}

	for _, check := range checks {
		if check.got != check.want {
			t.Errorf("%s: got %v, want %v", check.field, check.got, check.want)
		}
	}

	if !evt.StartedAt.Equal(startedAt) {
		t.Errorf("started_at: got %v, want %v", evt.StartedAt, startedAt)
	}

	if !evt.EndedAt.Valid || !evt.EndedAt.Time.Equal(endedAt) {
		t.Errorf("ended_at: got %v, want %v", evt.EndedAt, endedAt)
	}

	if evt.ID == 0 {
		t.Error("id: got 0, want the row's rowid")
	}
}

// TestInsertAuditEvent_RedactsURLUserinfo pins that credentials never reach the table. This is the
// single runtime insert site — SettleAction, the dispatcher's read-only path and audit.Record all
// funnel through it — and a Docker error embeds DOCKER_HOST verbatim (security.md §5.7).
func TestInsertAuditEvent_RedactsURLUserinfo(t *testing.T) {
	queries := migratedDB(t)
	ctx := context.Background()

	err := queries.InsertAuditEvent(ctx, &db.InsertAuditEventParams{
		OperationID: "op-credential",
		Trigger:     "manual",
		Actor:       "admin",
		TargetType:  "container",
		TargetID:    "ctr-1",
		Action:      "container.restart",
		Result:      "failure",
		ErrorDetails: sql.NullString{
			String: "Cannot connect to the Docker daemon at tcp://user:secret@host:2376",
			Valid:  true,
		},
		StartedAt: time.Now().UTC().Truncate(time.Second),
	})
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

	stored := events[0].ErrorDetails.String

	if strings.Contains(stored, "secret") {
		t.Errorf("credential stored verbatim: %q", stored)
	}

	if !strings.Contains(stored, "tcp://***@host:2376") {
		t.Errorf("error_details = %q, want the redacted host kept", stored)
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

func TestMigrate_CreatesInventoryTables(t *testing.T) {
	database := openTestDB(t)
	ctx := context.Background()

	err := db.Migrate(ctx, database)
	if err != nil {
		t.Fatalf("migrate: %v", err)
	}

	tableChecks := []struct {
		name string
		sql  string
	}{
		{"services", "SELECT 1 FROM services LIMIT 1"},
		{"tasks", "SELECT 1 FROM tasks LIMIT 1"},
		{"containers", "SELECT 1 FROM containers LIMIT 1"},
		{"networks", "SELECT 1 FROM networks LIMIT 1"},
		{"volumes", "SELECT 1 FROM volumes LIMIT 1"},
		{"configs", "SELECT 1 FROM configs LIMIT 1"},
		{"secrets", "SELECT 1 FROM secrets LIMIT 1"},
	}

	for _, tc := range tableChecks {
		_, err = database.ExecContext(ctx, tc.sql)
		if err != nil {
			t.Fatalf("%s table not found: %v", tc.name, err)
		}
	}
}

// TestMigrate_028_InvalidatesPreUpgradeImageChecks guards the v027→v028 transition:
// internal/imagecheck.Engine.persistCheck now keys image_checks by the resolved reference
// instead of the service's declared ImageRef (a runhold.declared-image override can point them
// at different registries). A row written under the old, declared-ref keying left in place after
// upgrade could be silently misattributed to an unrelated, unoverridden service sharing that
// literal ImageRef string — migration 028 must wipe the table rather than leave it in that state.
func TestMigrate_028_InvalidatesPreUpgradeImageChecks(t *testing.T) {
	database := openTestDB(t)
	ctx := context.Background()

	provider, err := goose.NewProvider(goose.DialectSQLite3, database, migrations.FS)
	if err != nil {
		t.Fatalf("create goose provider: %v", err)
	}

	_, err = provider.UpTo(ctx, 27)
	if err != nil {
		t.Fatalf("migrate to v27: %v", err)
	}

	// A pre-v0.6 row, keyed by the declared reference under the obsolete cache-key semantics.
	_, err = database.ExecContext(
		ctx,
		`INSERT INTO image_checks (image_ref, platform, remote_digest, last_check_at, last_success_at)
		 VALUES (?, ?, ?, ?, ?)`,
		"nginx:latest",
		"linux/amd64",
		"sha256:preupgrade000000000000000000000000000000000",
		1,
		1,
	)
	if err != nil {
		t.Fatalf("seed pre-v0.6 image_checks row: %v", err)
	}

	var seeded int

	err = database.QueryRowContext(ctx, "SELECT COUNT(*) FROM image_checks").Scan(&seeded)
	if err != nil {
		t.Fatalf("count before v28: %v", err)
	}

	if seeded != 1 {
		t.Fatalf("seed row: got %d rows, want 1", seeded)
	}

	_, err = provider.UpTo(ctx, 28)
	if err != nil {
		t.Fatalf("migrate to v28: %v", err)
	}

	var afterUpgrade int

	err = database.QueryRowContext(ctx, "SELECT COUNT(*) FROM image_checks").Scan(&afterUpgrade)
	if err != nil {
		t.Fatalf("count after v28: %v", err)
	}

	if afterUpgrade != 0 {
		t.Errorf(
			"image_checks after v028: got %d rows, want 0 (pre-upgrade rows are keyed by the "+
				"declared reference under obsolete semantics and must be invalidated, not left to "+
				"be silently misread as an unrelated service's check under resolved-reference keying)",
			afterUpgrade,
		)
	}
}

func TestUpsertAndListServices(t *testing.T) {
	queries := migratedDB(t)
	ctx := context.Background()

	now := time.Now().UTC().Truncate(time.Second).Format(time.RFC3339)

	params := &db.UpsertServiceParams{
		ServiceID:   "svc-001",
		Name:        "my-service",
		Mode:        "replicated",
		ImageRef:    "nginx:latest",
		CollectedAt: now,
	}

	err := queries.UpsertService(ctx, params)
	if err != nil {
		t.Fatalf("upsert service: %v", err)
	}

	// Second upsert updates fields.
	params.Name = "my-service-renamed"

	err = queries.UpsertService(ctx, params)
	if err != nil {
		t.Fatalf("upsert service second time: %v", err)
	}

	services, err := queries.ListServices(ctx)
	if err != nil {
		t.Fatalf("list services: %v", err)
	}

	if len(services) != 1 {
		t.Fatalf("expected 1 service (upsert), got %d", len(services))
	}

	svc := services[0]

	if svc.ServiceID != "svc-001" {
		t.Errorf("service_id: got %q, want %q", svc.ServiceID, "svc-001")
	}

	if svc.Name != "my-service-renamed" {
		t.Errorf("name after update: got %q, want %q", svc.Name, "my-service-renamed")
	}
}

func TestGetServiceByID(t *testing.T) {
	queries := migratedDB(t)
	ctx := context.Background()

	now := time.Now().UTC().Truncate(time.Second).Format(time.RFC3339)

	err := queries.UpsertService(ctx, &db.UpsertServiceParams{
		ServiceID:   "svc-get-001",
		Name:        "lookup-me",
		Mode:        "global",
		ImageRef:    "alpine:3.19",
		CollectedAt: now,
	})
	if err != nil {
		t.Fatalf("upsert service: %v", err)
	}

	svc, err := queries.GetServiceByID(ctx, "svc-get-001")
	if err != nil {
		t.Fatalf("get service: %v", err)
	}

	if svc.Name != "lookup-me" {
		t.Errorf("name: got %q, want %q", svc.Name, "lookup-me")
	}
}

func TestUpsertAndListTasks(t *testing.T) {
	queries := migratedDB(t)
	ctx := context.Background()

	now := time.Now().UTC().Truncate(time.Second).Format(time.RFC3339)

	err := queries.UpsertTask(ctx, &db.UpsertTaskParams{
		TaskID:       "task-001",
		ImageRef:     "nginx:latest",
		CurrentState: "running",
		DesiredState: "running",
		CollectedAt:  now,
	})
	if err != nil {
		t.Fatalf("upsert task: %v", err)
	}

	tasks, err := queries.ListTasks(ctx)
	if err != nil {
		t.Fatalf("list tasks: %v", err)
	}

	if len(tasks) != 1 {
		t.Fatalf("expected 1 task, got %d", len(tasks))
	}

	if tasks[0].CurrentState != "running" {
		t.Errorf("current_state: got %q, want %q", tasks[0].CurrentState, "running")
	}
}

func TestUpsertAndListContainers(t *testing.T) {
	queries := migratedDB(t)
	ctx := context.Background()

	now := time.Now().UTC().Truncate(time.Second).Format(time.RFC3339)

	err := queries.UpsertContainer(ctx, &db.UpsertContainerParams{
		ContainerID: "ctr-001",
		Name:        "web-1",
		ImageRef:    "nginx:latest",
		Status:      "running",
		CollectedAt: now,
	})
	if err != nil {
		t.Fatalf("upsert container: %v", err)
	}

	ctrs, err := queries.ListContainers(ctx)
	if err != nil {
		t.Fatalf("list containers: %v", err)
	}

	if len(ctrs) != 1 {
		t.Fatalf("expected 1 container, got %d", len(ctrs))
	}

	if ctrs[0].Name != "web-1" {
		t.Errorf("name: got %q, want %q", ctrs[0].Name, "web-1")
	}
}

func TestUpsertAndListNetworks(t *testing.T) {
	queries := migratedDB(t)
	ctx := context.Background()

	now := time.Now().UTC().Truncate(time.Second).Format(time.RFC3339)

	err := queries.UpsertNetwork(ctx, &db.UpsertNetworkParams{
		NetworkID:   "net-001",
		Name:        "overlay-net",
		Driver:      "overlay",
		Scope:       "swarm",
		CollectedAt: now,
	})
	if err != nil {
		t.Fatalf("upsert network: %v", err)
	}

	nets, err := queries.ListNetworks(ctx)
	if err != nil {
		t.Fatalf("list networks: %v", err)
	}

	if len(nets) != 1 {
		t.Fatalf("expected 1 network, got %d", len(nets))
	}

	if nets[0].Driver != "overlay" {
		t.Errorf("driver: got %q, want %q", nets[0].Driver, "overlay")
	}
}

func TestUpsertAndListVolumes(t *testing.T) {
	queries := migratedDB(t)
	ctx := context.Background()

	now := time.Now().UTC().Truncate(time.Second).Format(time.RFC3339)

	err := queries.UpsertVolume(ctx, &db.UpsertVolumeParams{
		VolumeName:  "data-vol",
		Driver:      "local",
		Scope:       "local",
		CollectedAt: now,
	})
	if err != nil {
		t.Fatalf("upsert volume: %v", err)
	}

	vols, err := queries.ListVolumes(ctx)
	if err != nil {
		t.Fatalf("list volumes: %v", err)
	}

	if len(vols) != 1 {
		t.Fatalf("expected 1 volume, got %d", len(vols))
	}

	if vols[0].VolumeName != "data-vol" {
		t.Errorf("volume_name: got %q, want %q", vols[0].VolumeName, "data-vol")
	}
}

func TestUpsertAndListConfigs(t *testing.T) {
	queries := migratedDB(t)
	ctx := context.Background()

	now := time.Now().UTC().Truncate(time.Second).Format(time.RFC3339)

	err := queries.UpsertConfig(ctx, &db.UpsertConfigParams{
		ConfigID:    "cfg-001",
		Name:        "app.conf",
		CollectedAt: now,
	})
	if err != nil {
		t.Fatalf("upsert config: %v", err)
	}

	cfgs, err := queries.ListConfigs(ctx)
	if err != nil {
		t.Fatalf("list configs: %v", err)
	}

	if len(cfgs) != 1 {
		t.Fatalf("expected 1 config, got %d", len(cfgs))
	}

	if cfgs[0].Name != "app.conf" {
		t.Errorf("name: got %q, want %q", cfgs[0].Name, "app.conf")
	}
}

func TestUpsertAndListSecrets(t *testing.T) {
	queries := migratedDB(t)
	ctx := context.Background()

	now := time.Now().UTC().Truncate(time.Second).Format(time.RFC3339)

	err := queries.UpsertSecret(ctx, &db.UpsertSecretParams{
		SecretID:    "sec-001",
		Name:        "db-password",
		CollectedAt: now,
	})
	if err != nil {
		t.Fatalf("upsert secret: %v", err)
	}

	secs, err := queries.ListSecrets(ctx)
	if err != nil {
		t.Fatalf("list secrets: %v", err)
	}

	if len(secs) != 1 {
		t.Fatalf("expected 1 secret, got %d", len(secs))
	}

	if secs[0].Name != "db-password" {
		t.Errorf("name: got %q, want %q", secs[0].Name, "db-password")
	}
}

func TestUpsertAndListNodes(t *testing.T) {
	queries := migratedDB(t)
	ctx := context.Background()

	now := time.Now().UTC().Truncate(time.Second).Format(time.RFC3339)

	params := &db.UpsertNodeParams{
		NodeID:        "node-xyz",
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

// TestAgentNodeBindings_CheckConstraint_RejectsSwarmNodeWithoutNodeID locks in the migration
// 029 CHECK constraint: a "swarm_node" row must always carry a node_id.
func TestAgentNodeBindings_CheckConstraint_RejectsSwarmNodeWithoutNodeID(t *testing.T) {
	queries := migratedDB(t)
	ctx := context.Background()

	insertAgentForBindingTest(t, ctx, queries, "agent-check-1")

	_, err := queries.ApplyAgentNodeBinding(ctx, &db.ApplyAgentNodeBindingParams{
		AgentID:    "agent-check-1",
		State:      "swarm_node",
		NodeID:     "", // violates the CHECK: state = 'swarm_node' requires node_id
		SessionID:  "sess-1",
		ObservedAt: time.Now().UTC().Format(time.RFC3339),
	})
	if err == nil {
		t.Fatal("expected an error inserting a swarm_node binding with no node_id")
	}
}

// TestAgentNodeBindings_CheckConstraint_RejectsNonSwarmWithNodeID is the CHECK constraint's other
// direction: a "non_swarm"/"unknown" row must never carry a node_id.
func TestAgentNodeBindings_CheckConstraint_RejectsNonSwarmWithNodeID(t *testing.T) {
	sqlDB := dbtest.Open(t)
	ctx := context.Background()

	queries := db.New(sqlDB)

	insertAgentForBindingTest(t, ctx, queries, "agent-check-2")

	_, err := sqlDB.ExecContext(ctx,
		`INSERT INTO agent_node_bindings (agent_id, state, node_id, session_id, observed_at)
		 VALUES (?, 'non_swarm', 'node-should-not-be-here', 'sess-1', ?)`,
		"agent-check-2", time.Now().UTC().Format(time.RFC3339),
	)
	if err == nil {
		t.Fatal("expected an error inserting a non_swarm binding with a node_id")
	}
}

// TestApplyAgentNodeBinding_SyncsNodeAgentIDAndReleasesPrevious covers the transactional
// nodes.agent_id synchronization: claiming a node sets it, and switching to a different node
// releases (clears) the previously claimed one — the denormalized column must never disagree with
// the binding.
func TestApplyAgentNodeBinding_SyncsNodeAgentIDAndReleasesPrevious(t *testing.T) {
	queries := migratedDB(t)
	ctx := context.Background()

	insertAgentForBindingTest(t, ctx, queries, "agent-sync-1")

	for _, nodeID := range []string{"node-sync-a", "node-sync-b"} {
		err := queries.UpsertNode(ctx, &db.UpsertNodeParams{
			NodeID:        nodeID,
			Hostname:      nodeID + ".local",
			Role:          "worker",
			Availability:  "active",
			Status:        "ready",
			EngineVersion: "27.0.0",
			OS:            "linux",
			Arch:          "amd64",
			CollectedAt:   time.Now().UTC().Format(time.RFC3339),
		})
		if err != nil {
			t.Fatalf("upsert node %q: %v", nodeID, err)
		}
	}

	_, err := queries.ApplyAgentNodeBinding(ctx, &db.ApplyAgentNodeBindingParams{
		AgentID:    "agent-sync-1",
		State:      "swarm_node",
		NodeID:     "node-sync-a",
		SessionID:  "sess-1",
		ObservedAt: time.Now().UTC().Format(time.RFC3339),
	})
	if err != nil {
		t.Fatalf("apply binding to node-sync-a: %v", err)
	}

	nodeA, err := queries.GetNodeByID(ctx, "node-sync-a")
	if err != nil {
		t.Fatalf("get node-sync-a: %v", err)
	}

	if !nodeA.AgentID.Valid || nodeA.AgentID.String != "agent-sync-1" {
		t.Errorf("node-sync-a.agent_id = %+v, want agent-sync-1", nodeA.AgentID)
	}

	// Switching this agent's claim to node-sync-b must release node-sync-a's agent_id.
	_, err = queries.ApplyAgentNodeBinding(ctx, &db.ApplyAgentNodeBindingParams{
		AgentID:    "agent-sync-1",
		State:      "swarm_node",
		NodeID:     "node-sync-b",
		SessionID:  "sess-2",
		ObservedAt: time.Now().UTC().Format(time.RFC3339),
	})
	if err != nil {
		t.Fatalf("apply binding to node-sync-b: %v", err)
	}

	nodeA, err = queries.GetNodeByID(ctx, "node-sync-a")
	if err != nil {
		t.Fatalf("get node-sync-a after switch: %v", err)
	}

	if nodeA.AgentID.Valid {
		t.Errorf("node-sync-a.agent_id should be released after the switch, got %+v", nodeA.AgentID)
	}

	nodeB, err := queries.GetNodeByID(ctx, "node-sync-b")
	if err != nil {
		t.Fatalf("get node-sync-b: %v", err)
	}

	if !nodeB.AgentID.Valid || nodeB.AgentID.String != "agent-sync-1" {
		t.Errorf("node-sync-b.agent_id = %+v, want agent-sync-1", nodeB.AgentID)
	}
}

// TestApplyNodeMembership_MarksAbsentPreservesPresentAndClearsOnRejoin covers migration 029's node
// membership model: absent nodes are marked removed (never deleted), present nodes are left alone,
// and rejoining clears removed_at back to NULL.
func TestApplyNodeMembership_MarksAbsentPreservesPresentAndClearsOnRejoin(t *testing.T) {
	queries := migratedDB(t)
	ctx := context.Background()

	for _, nodeID := range []string{"node-mem-stays", "node-mem-leaves"} {
		err := queries.UpsertNode(ctx, &db.UpsertNodeParams{
			NodeID:        nodeID,
			Hostname:      nodeID + ".local",
			Role:          "worker",
			Availability:  "active",
			Status:        "ready",
			EngineVersion: "27.0.0",
			OS:            "linux",
			Arch:          "amd64",
			CollectedAt:   time.Now().UTC().Format(time.RFC3339),
		})
		if err != nil {
			t.Fatalf("upsert node %q: %v", nodeID, err)
		}
	}

	removedAt := time.Now().UTC()

	err := queries.ApplyNodeMembership(ctx, []string{"node-mem-stays"}, removedAt)
	if err != nil {
		t.Fatalf("apply node membership: %v", err)
	}

	stays, err := queries.GetNodeByID(ctx, "node-mem-stays")
	if err != nil {
		t.Fatalf("get node-mem-stays: %v", err)
	}

	if stays.RemovedAt.Valid {
		t.Error("node-mem-stays.removed_at should still be NULL")
	}

	leaves, err := queries.GetNodeByID(ctx, "node-mem-leaves")
	if err != nil {
		t.Fatalf("node-mem-leaves row must still exist (state, not deletion): %v", err)
	}

	if !leaves.RemovedAt.Valid {
		t.Error("node-mem-leaves.removed_at should be set")
	}

	// Rejoin: present again clears removed_at back to NULL.
	err = queries.ApplyNodeMembership(ctx, []string{"node-mem-stays", "node-mem-leaves"}, removedAt)
	if err != nil {
		t.Fatalf("apply node membership (rejoin): %v", err)
	}

	leaves, err = queries.GetNodeByID(ctx, "node-mem-leaves")
	if err != nil {
		t.Fatalf("get node-mem-leaves after rejoin: %v", err)
	}

	if leaves.RemovedAt.Valid {
		t.Error("node-mem-leaves.removed_at should be cleared after rejoining")
	}
}

// TestInventoryCoverage_UpsertAndGet covers migration 029's inventory_coverage persistence: one
// row per (agent_id, kind), overwritten on every report.
// TestAgentNodeBindingsAndInventoryCoverage_CascadeDeleteWithAgent covers migration 029's
// ON DELETE CASCADE foreign keys: removing an agent releases its binding and coverage rows rather
// than leaving them orphaned and unreachable by any future claim.
func TestAgentNodeBindingsAndInventoryCoverage_CascadeDeleteWithAgent(t *testing.T) {
	sqlDB := dbtest.Open(t)
	ctx := context.Background()

	queries := db.New(sqlDB)

	insertAgentForBindingTest(t, ctx, queries, "agent-cascade-1")

	_, err := queries.ApplyAgentNodeBinding(ctx, &db.ApplyAgentNodeBindingParams{
		AgentID:    "agent-cascade-1",
		State:      "swarm_node",
		NodeID:     "node-cascade-1",
		SessionID:  "sess-1",
		ObservedAt: time.Now().UTC().Format(time.RFC3339),
	})
	if err != nil {
		t.Fatalf("apply agent node binding: %v", err)
	}

	err = queries.UpsertInventoryCoverage(ctx, &db.UpsertInventoryCoverageParams{
		AgentID:     "agent-cascade-1",
		Kind:        "container",
		SessionID:   "sess-1",
		Generation:  1,
		Complete:    true,
		CollectedAt: time.Now().UTC().Format(time.RFC3339),
	})
	if err != nil {
		t.Fatalf("upsert inventory coverage: %v", err)
	}

	_, err = sqlDB.ExecContext(ctx, "DELETE FROM agents WHERE agent_id = ?", "agent-cascade-1")
	if err != nil {
		t.Fatalf("delete agent: %v", err)
	}

	_, err = queries.GetAgentNodeBinding(ctx, "agent-cascade-1")
	if !errors.Is(err, db.ErrNoBinding) {
		t.Errorf("agent_node_bindings row should be gone after agent delete, err = %v", err)
	}

	coverage, err := queries.ListInventoryCoverage(ctx)
	if err != nil {
		t.Fatalf("list inventory coverage: %v", err)
	}

	if len(coverage) != 0 {
		t.Errorf("inventory_coverage rows should be gone after agent delete, got %+v", coverage)
	}
}

func TestInventoryCoverage_UpsertAndGet(t *testing.T) {
	queries := migratedDB(t)
	ctx := context.Background()

	insertAgentForBindingTest(t, ctx, queries, "agent-cov-1")

	err := queries.UpsertInventoryCoverage(ctx, &db.UpsertInventoryCoverageParams{
		AgentID:     "agent-cov-1",
		Kind:        "container",
		SessionID:   "sess-1",
		Generation:  1,
		Complete:    true,
		CollectedAt: "2020-01-01T00:00:00Z",
	})
	if err != nil {
		t.Fatalf("upsert inventory coverage: %v", err)
	}

	cov, err := queries.GetInventoryCoverage(ctx, "agent-cov-1", "container")
	if err != nil {
		t.Fatalf("get inventory coverage: %v", err)
	}

	if !cov.Complete || cov.Generation != 1 || cov.SessionID != "sess-1" {
		t.Errorf("coverage = %+v, want complete=true generation=1 session=sess-1", cov)
	}

	// A later report overwrites the same (agent_id, kind) row rather than adding a new one.
	err = queries.UpsertInventoryCoverage(ctx, &db.UpsertInventoryCoverageParams{
		AgentID:     "agent-cov-1",
		Kind:        "container",
		SessionID:   "sess-1",
		Generation:  2,
		Complete:    false,
		CollectedAt: "2020-01-01T00:05:00Z",
	})
	if err != nil {
		t.Fatalf("upsert inventory coverage (second): %v", err)
	}

	cov, err = queries.GetInventoryCoverage(ctx, "agent-cov-1", "container")
	if err != nil {
		t.Fatalf("get inventory coverage after overwrite: %v", err)
	}

	if cov.Complete || cov.Generation != 2 {
		t.Errorf("coverage after overwrite = %+v, want complete=false generation=2", cov)
	}

	all, err := queries.ListInventoryCoverage(ctx)
	if err != nil {
		t.Fatalf("list inventory coverage: %v", err)
	}

	if len(all) != 1 {
		t.Fatalf("expected 1 coverage row (overwritten, not duplicated), got %d", len(all))
	}
}

// insertAgentForBindingTest inserts a minimal agent row so agent_node_bindings tests have a valid
// agent_id to reference.
// TestReconcileAgentLiveness covers the startup correction the unattended binding handoff depends
// on: a controller that stops without running its disconnect handlers leaves agents persisted as
// "online" with a NULL offline_since, which the 30-minute handoff check reads as a healthy
// incumbent forever.
func TestReconcileAgentLiveness(t *testing.T) {
	queries := migratedDB(t)
	ctx := context.Background()

	insertAgentForBindingTest(t, ctx, queries, "agent-live-online")
	insertAgentForBindingTest(t, ctx, queries, "agent-live-offline-stamped")
	insertAgentForBindingTest(t, ctx, queries, "agent-live-offline-unstamped")

	err := queries.UpdateAgentStatus(ctx, db.UpdateAgentStatusParams{
		AgentID: "agent-live-online", Status: "online",
	})
	if err != nil {
		t.Fatalf("set agent-live-online online: %v", err)
	}

	err = queries.UpdateAgentStatus(ctx, db.UpdateAgentStatusParams{
		AgentID: "agent-live-offline-stamped", Status: "offline",
	})
	if err != nil {
		t.Fatalf("set agent-live-offline-stamped offline: %v", err)
	}

	// A genuinely observed earlier offline time, which reconciliation must preserve.
	observedOffline := time.Now().UTC().Add(-4 * time.Hour).Truncate(time.Second)

	err = queries.SetAgentOfflineSince(ctx, "agent-live-offline-stamped", observedOffline)
	if err != nil {
		t.Fatalf("set offline_since: %v", err)
	}

	// InsertAgent seeds status 'offline' with no offline_since — the pre-migration-029 row shape.

	rows, err := queries.ReconcileAgentLiveness(ctx, time.Now())
	if err != nil {
		t.Fatalf("reconcile agent liveness: %v", err)
	}

	// agent-live-online (status) plus agent-live-offline-unstamped (NULL offline_since).
	if rows != 2 {
		t.Errorf("rows affected: got %d, want 2", rows)
	}

	online, err := queries.GetAgentByID(ctx, "agent-live-online")
	if err != nil {
		t.Fatalf("get agent-live-online: %v", err)
	}

	if online.Status != "offline" {
		t.Errorf("leftover online agent status: got %q, want %q", online.Status, "offline")
	}

	if !online.OfflineSince.Valid {
		t.Error("leftover online agent must be stamped with an offline_since")
	}

	stamped, err := queries.GetAgentByID(ctx, "agent-live-offline-stamped")
	if err != nil {
		t.Fatalf("get agent-live-offline-stamped: %v", err)
	}

	if !stamped.OfflineSince.Valid || !stamped.OfflineSince.Time.Equal(observedOffline) {
		t.Errorf("an already-observed offline_since must be preserved, got %v",
			stamped.OfflineSince)
	}

	unstamped, err := queries.GetAgentByID(ctx, "agent-live-offline-unstamped")
	if err != nil {
		t.Fatalf("get agent-live-offline-unstamped: %v", err)
	}

	if !unstamped.OfflineSince.Valid {
		t.Error("an offline agent with no offline_since must be stamped at startup")
	}

	// Idempotent: a second run has nothing left to correct.
	rows, err = queries.ReconcileAgentLiveness(ctx, time.Now())
	if err != nil {
		t.Fatalf("second reconcile: %v", err)
	}

	if rows != 0 {
		t.Errorf("second reconcile rows affected: got %d, want 0", rows)
	}
}

// TestUpsertNode_DerivesAgentIDFromBinding locks in that nodes.agent_id comes from
// agent_node_bindings inside the upsert statement itself. A node upsert built from a snapshot
// collected before a binding handoff must not be able to revert the column to the previous owner —
// the caller has no say in the value at all.
func TestUpsertNode_DerivesAgentIDFromBinding(t *testing.T) {
	queries := migratedDB(t)
	ctx := context.Background()

	insertAgentForBindingTest(t, ctx, queries, "agent-derive-old")
	insertAgentForBindingTest(t, ctx, queries, "agent-derive-new")

	upsert := func(collectedAt string) {
		t.Helper()

		err := queries.UpsertNode(ctx, &db.UpsertNodeParams{
			NodeID:        "node-derive",
			Hostname:      "node-derive.local",
			Role:          "worker",
			Availability:  "active",
			Status:        "ready",
			EngineVersion: "27.0.0",
			OS:            "linux",
			Arch:          "amd64",
			CollectedAt:   collectedAt,
		})
		if err != nil {
			t.Fatalf("upsert node at %s: %v", collectedAt, err)
		}
	}

	// No binding yet: agent_id must be NULL, not the reporting manager's own ID.
	upsert("2026-01-01T00:00:00Z")

	node, err := queries.GetNodeByID(ctx, "node-derive")
	if err != nil {
		t.Fatalf("get node-derive: %v", err)
	}

	if node.AgentID.Valid {
		t.Errorf("unbound node agent_id: got %q, want NULL", node.AgentID.String)
	}

	bind := func(agentID string) {
		t.Helper()

		_, bindErr := queries.ApplyAgentNodeBinding(ctx, &db.ApplyAgentNodeBindingParams{
			AgentID:              agentID,
			State:                db.AgentNodeBindingStateSwarmNode,
			NodeID:               "node-derive",
			SessionID:            "sess-" + agentID,
			ObservedAt:           time.Now().UTC().Format(time.RFC3339),
			OfflineHandoffCutoff: time.Now().UTC(),
		})
		if bindErr != nil {
			t.Fatalf("bind %q: %v", agentID, bindErr)
		}
	}

	bind("agent-derive-old")

	upsert("2026-01-01T00:01:00Z")

	node, err = queries.GetNodeByID(ctx, "node-derive")
	if err != nil {
		t.Fatalf("get node-derive after first binding: %v", err)
	}

	if node.AgentID.String != "agent-derive-old" {
		t.Errorf("bound node agent_id: got %q, want %q", node.AgentID.String, "agent-derive-old")
	}

	// The incumbent has been offline well past the handoff threshold, so the competing claim binds.
	err = queries.UpdateAgentStatus(ctx, db.UpdateAgentStatusParams{
		AgentID: "agent-derive-old", Status: "offline",
	})
	if err != nil {
		t.Fatalf("mark agent-derive-old offline: %v", err)
	}

	err = queries.SetAgentOfflineSince(
		ctx, "agent-derive-old", time.Now().UTC().Add(-2*time.Hour),
	)
	if err != nil {
		t.Fatalf("set agent-derive-old offline_since: %v", err)
	}

	bind("agent-derive-new")

	// A later node upsert — the shape a manager's next snapshot takes — must reflect the handoff,
	// never revert it.
	upsert("2026-01-01T00:02:00Z")

	node, err = queries.GetNodeByID(ctx, "node-derive")
	if err != nil {
		t.Fatalf("get node-derive after handoff: %v", err)
	}

	if node.AgentID.String != "agent-derive-new" {
		t.Errorf("after handoff agent_id: got %q, want %q", node.AgentID.String, "agent-derive-new")
	}
}

func insertAgentForBindingTest(
	t *testing.T,
	ctx context.Context,
	queries *db.Queries,
	agentID string,
) {
	t.Helper()

	// Pre-computed bcrypt hash of "rawtoken" at MinCost — not a real credential.
	const tokenHash = "$2a$04$QXUmndpEvb66N5iMyaLwveLDXo0FBbJGwkxyT9xZONtDfvxOZnNM."

	err := queries.InsertAgent(ctx, &db.InsertAgentParams{
		AgentID:       agentID,
		TokenHash:     tokenHash,
		Hostname:      agentID + "-host",
		OS:            "linux",
		Arch:          "amd64",
		EngineVersion: "27.0.0",
		SwarmRole:     "manager",
		EnrolledAt:    time.Now().UTC(),
	})
	if err != nil {
		t.Fatalf("insert agent %q: %v", agentID, err)
	}
}

func TestInsertFinishAndGetOpsRun(t *testing.T) {
	queries := migratedDB(t)
	ctx := context.Background()

	started := time.Now().UTC().Truncate(time.Second)

	err := queries.InsertOpsRun(ctx, &db.InsertOpsRunParams{
		RunID:     "run-1",
		JobName:   "digest-refresh",
		JobType:   "digest_refresh",
		Trigger:   "schedule",
		Actor:     "scheduler",
		Status:    "running",
		StartedAt: started,
	})
	if err != nil {
		t.Fatalf("insert ops run: %v", err)
	}

	ended := started.Add(time.Minute)

	err = queries.FinishOpsRun(ctx, &db.FinishOpsRunParams{
		RunID:       "run-1",
		Status:      "completed",
		EndedAt:     ended,
		SummaryJSON: `{"scanned":1,"updated":1,"skipped":0,"failed":0}`,
		DetailJSON:  `[{"service":"web"}]`,
	})
	if err != nil {
		t.Fatalf("finish ops run: %v", err)
	}

	run, err := queries.GetOpsRunByRunID(ctx, "run-1")
	if err != nil {
		t.Fatalf("get ops run: %v", err)
	}

	if run.Status != "completed" {
		t.Errorf("status: got %q, want %q", run.Status, "completed")
	}

	if !run.EndedAt.Valid || !run.EndedAt.Time.Equal(ended) {
		t.Errorf("ended_at: got %v, want %v", run.EndedAt, ended)
	}

	if run.DryRun {
		t.Error("dry_run: got true, want false")
	}
}

func TestListAndCountOpsRuns_Filters(t *testing.T) {
	queries := migratedDB(t)
	ctx := context.Background()

	now := time.Now().UTC().Truncate(time.Second)

	insert := func(runID, jobName, jobType, status string, startedAt time.Time) {
		t.Helper()

		err := queries.InsertOpsRun(ctx, &db.InsertOpsRunParams{
			RunID:     runID,
			JobName:   jobName,
			JobType:   jobType,
			Trigger:   "manual",
			Actor:     "admin",
			Status:    status,
			StartedAt: startedAt,
		})
		if err != nil {
			t.Fatalf("insert ops run %q: %v", runID, err)
		}
	}

	insert("run-a", "digest-refresh", "digest_refresh", "completed", now)
	insert("run-b", "image-scan", "scan", "completed", now.Add(time.Second))
	insert("run-c", "digest-refresh", "digest_refresh", "skipped", now.Add(2*time.Second))

	runs, err := queries.ListOpsRuns(ctx, &db.OpsHistoryFilterParams{
		JobName: "digest-refresh",
		Limit:   10,
	})
	if err != nil {
		t.Fatalf("list ops runs: %v", err)
	}

	if len(runs) != 2 {
		t.Fatalf("expected 2 runs for job_name=digest-refresh, got %d", len(runs))
	}

	// Most recent first.
	if runs[0].RunID != "run-c" {
		t.Errorf("runs[0].RunID = %q, want run-c", runs[0].RunID)
	}

	count, err := queries.CountOpsRuns(ctx, &db.OpsHistoryFilterParams{JobType: "scan"})
	if err != nil {
		t.Fatalf("count ops runs: %v", err)
	}

	if count != 1 {
		t.Errorf("count for job_type=scan: got %d, want 1", count)
	}

	latest, err := queries.LatestOpsRunPerJob(ctx)
	if err != nil {
		t.Fatalf("latest ops run per job: %v", err)
	}

	if len(latest) != 2 {
		t.Fatalf("expected 2 distinct jobs, got %d", len(latest))
	}
}

func TestMarkOrphanedOpsRuns(t *testing.T) {
	queries := migratedDB(t)
	ctx := context.Background()

	now := time.Now().UTC().Truncate(time.Second)

	err := queries.InsertOpsRun(ctx, &db.InsertOpsRunParams{
		RunID:     "run-orphan",
		JobName:   "digest-refresh",
		JobType:   "digest_refresh",
		Trigger:   "schedule",
		Actor:     "scheduler",
		Status:    "running",
		StartedAt: now,
	})
	if err != nil {
		t.Fatalf("insert ops run: %v", err)
	}

	err = queries.MarkOrphanedOpsRuns(ctx, now.Add(time.Minute))
	if err != nil {
		t.Fatalf("mark orphaned ops runs: %v", err)
	}

	run, err := queries.GetOpsRunByRunID(ctx, "run-orphan")
	if err != nil {
		t.Fatalf("get ops run: %v", err)
	}

	if run.Status != "failed" {
		t.Errorf("status after orphan recovery: got %q, want failed", run.Status)
	}
}

func TestDockerEvents_InsertListAndPrune(t *testing.T) {
	queries := migratedDB(t)
	ctx := context.Background()

	now := time.Now().UTC().Truncate(time.Second)

	recent := &db.InsertDockerEventParams{
		AgentID:     "agent-1",
		Type:        "container",
		Action:      "die",
		ActorID:     "cnt-1",
		ActorName:   "web.1.abc",
		ServiceID:   "svc-1",
		ContainerID: "cnt-1",
		Scope:       "local",
		Attributes:  map[string]string{"exitCode": "137", "image": "nginx:1.27"},
		OccurredAt:  now,
		ReceivedAt:  now,
	}

	err := queries.InsertDockerEvent(ctx, recent)
	if err != nil {
		t.Fatalf("insert recent docker event: %v", err)
	}

	stale := *recent
	stale.Action = "start"
	stale.OccurredAt = now.Add(-48 * time.Hour)

	err = queries.InsertDockerEvent(ctx, &stale)
	if err != nil {
		t.Fatalf("insert stale docker event: %v", err)
	}

	byService, err := queries.ListDockerEventsByService(ctx, "svc-1", 10)
	if err != nil {
		t.Fatalf("list docker events by service: %v", err)
	}

	if len(byService) != 2 {
		t.Fatalf("events for svc-1: got %d, want 2", len(byService))
	}

	// Newest first, and the allow-listed attributes survive the JSON round-trip.
	if byService[0].Action != "die" {
		t.Errorf("first event action: got %q, want die", byService[0].Action)
	}

	if byService[0].Attributes["exitCode"] != "137" {
		t.Errorf("exitCode attribute: got %q, want 137", byService[0].Attributes["exitCode"])
	}

	if !byService[0].OccurredAt.Equal(now) {
		t.Errorf("occurred_at: got %v, want %v", byService[0].OccurredAt, now)
	}

	byContainer, err := queries.ListDockerEventsByContainer(ctx, "cnt-1", 1)
	if err != nil {
		t.Fatalf("list docker events by container: %v", err)
	}

	if len(byContainer) != 1 {
		t.Fatalf("limited container events: got %d, want 1", len(byContainer))
	}

	err = queries.DeleteStaleDockerEvents(ctx, now.Add(-24*time.Hour))
	if err != nil {
		t.Fatalf("delete stale docker events: %v", err)
	}

	remaining, err := queries.ListDockerEventsByService(ctx, "svc-1", 10)
	if err != nil {
		t.Fatalf("list after prune: %v", err)
	}

	if len(remaining) != 1 || remaining[0].Action != "die" {
		t.Fatalf("after prune: got %d events, want only the recent one", len(remaining))
	}
}

// TestDockerEvents_SubSecondOrderingAndCutoff pins the storage format against lexical-compare
// bugs. SQLite compares TEXT byte-wise, so a variable-width timestamp (Go's RFC3339Nano trims
// trailing zeros) makes "…:05.1Z" sort *before* "…:05Z": the retention cutoff would then
// delete events newer than it, and ORDER BY would put whole-second events ahead of later
// fractional ones.
func TestDockerEvents_SubSecondOrderingAndCutoff(t *testing.T) {
	queries := migratedDB(t)
	ctx := context.Background()

	cutoff := time.Date(2026, time.January, 1, 12, 0, 0, 0, time.UTC)

	insert := func(action string, occurredAt time.Time) {
		t.Helper()

		err := queries.InsertDockerEvent(ctx, &db.InsertDockerEventParams{
			AgentID:    "agent-1",
			Type:       "container",
			Action:     action,
			ActorID:    "cnt-1",
			ServiceID:  "svc-order",
			OccurredAt: occurredAt,
			ReceivedAt: occurredAt,
		})
		if err != nil {
			t.Fatalf("insert %s: %v", action, err)
		}
	}

	// Exactly at the cutoff second, and 100 ms after it — the fractional one is NEWER.
	insert("at-cutoff", cutoff)
	insert("after-cutoff", cutoff.Add(100*time.Millisecond))
	insert("before-cutoff", cutoff.Add(-time.Second))

	listed, err := queries.ListDockerEventsByService(ctx, "svc-order", 10)
	if err != nil {
		t.Fatalf("list docker events: %v", err)
	}

	gotOrder := make([]string, 0, len(listed))
	for _, evt := range listed {
		gotOrder = append(gotOrder, evt.Action)
	}

	wantOrder := []string{"after-cutoff", "at-cutoff", "before-cutoff"}
	if !slices.Equal(gotOrder, wantOrder) {
		t.Errorf("newest-first order: got %v, want %v", gotOrder, wantOrder)
	}

	err = queries.DeleteStaleDockerEvents(ctx, cutoff)
	if err != nil {
		t.Fatalf("delete stale docker events: %v", err)
	}

	remaining, err := queries.ListDockerEventsByService(ctx, "svc-order", 10)
	if err != nil {
		t.Fatalf("list after prune: %v", err)
	}

	gotRemaining := make([]string, 0, len(remaining))
	for _, evt := range remaining {
		gotRemaining = append(gotRemaining, evt.Action)
	}

	// Only the strictly-older event is stale; the one 100 ms past the cutoff must survive.
	wantRemaining := []string{"after-cutoff", "at-cutoff"}
	if !slices.Equal(gotRemaining, wantRemaining) {
		t.Errorf("after prune at cutoff: got %v, want %v", gotRemaining, wantRemaining)
	}
}

// The task-lane query in the service event timeline orders by an expression, and SQLite only
// uses an expression index when the query spells the expression the same way the index does.
// A silent divergence would still return correct rows, just after sorting the service's whole
// task history — so assert the plan, not the output.
func TestListRecentTasksByService_UsesTransitionIndex(t *testing.T) {
	database := dbtest.Open(t)
	ctx := context.Background()

	// Column list mirrors what sqlc expands ListRecentTasksByService's SELECT * into.
	rows, err := database.QueryContext(ctx,
		`EXPLAIN QUERY PLAN
		 SELECT id, task_id, service_id, node_id, agent_id, slot, image_ref, image_digest,
		        current_state, desired_state, error, exit_code, container_id, collected_at,
		        created_at, started_at, finished_at
		 FROM tasks
		 WHERE service_id = ?
		 ORDER BY COALESCE(finished_at, started_at, created_at) DESC, id DESC
		 LIMIT ?`,
		"svc-1", 1,
	)
	if err != nil {
		t.Fatalf("explain query plan: %v", err)
	}

	defer func() { _ = rows.Close() }()

	var plan []string

	for rows.Next() {
		var (
			id, parent, notUsed int
			detail              string
		)

		scanErr := rows.Scan(&id, &parent, &notUsed, &detail)
		if scanErr != nil {
			t.Fatalf("scan plan row: %v", scanErr)
		}

		plan = append(plan, detail)
	}

	err = rows.Err()
	if err != nil {
		t.Fatalf("iterate plan: %v", err)
	}

	joined := strings.Join(plan, " | ")
	if !strings.Contains(joined, "idx_tasks_service_transition") {
		t.Errorf("plan does not use idx_tasks_service_transition: %s", joined)
	}

	if strings.Contains(joined, "TEMP B-TREE") {
		t.Errorf("plan still sorts in a temp b-tree, index unused for ORDER BY: %s", joined)
	}
}

// TestUpsertServiceRows_EqualVersionTiebreaksOnCollectedAt covers two managers reporting the
// same, unchanged Swarm service (equal version) at second-resolution collected_at timestamps: a
// later collected_at at equal version must still apply (nothing authoritative to reject), but an
// earlier collected_at arriving after must be rejected as stale.
func TestUpsertServiceRows_EqualVersionTiebreaksOnCollectedAt(t *testing.T) {
	queries := migratedDB(t)
	ctx := context.Background()

	base := &db.UpsertServiceParams{
		ServiceID: "svc-tiebreak",
		Name:      "svc-tiebreak",
		Mode:      "replicated",
		ImageRef:  "nginx:latest",
		Version:   5,
	}

	base.CollectedAt = "2026-01-01T00:00:00Z"

	rows, err := queries.UpsertServiceRows(ctx, base)
	if err != nil {
		t.Fatalf("initial upsert: %v", err)
	}

	if rows != 1 {
		t.Fatalf("initial upsert: expected 1 row affected, got %d", rows)
	}

	// Same version, later collected_at: still allowed through (equal-version tie, per the
	// guard's own tiebreak rule), and observably applied (name changed).
	later := *base
	later.CollectedAt = "2026-01-01T00:00:05Z"
	later.Name = "svc-tiebreak-later"

	rows, err = queries.UpsertServiceRows(ctx, &later)
	if err != nil {
		t.Fatalf("later-collected_at upsert: %v", err)
	}

	if rows != 1 {
		t.Fatalf(
			"later-collected_at upsert at equal version: expected 1 row affected, got %d",
			rows,
		)
	}

	// Same version, earlier collected_at than what's now persisted: this is the reversed-arrival
	// case (two managers' snapshots landed within the same second, out of order) -- must be
	// rejected, leaving the row exactly as the later write left it.
	earlier := *base
	earlier.CollectedAt = "2026-01-01T00:00:02Z"
	earlier.Name = "svc-tiebreak-should-not-apply"

	rows, err = queries.UpsertServiceRows(ctx, &earlier)
	if err != nil {
		t.Fatalf("earlier-collected_at upsert: %v", err)
	}

	if rows != 0 {
		t.Fatalf(
			"earlier-collected_at upsert at equal version: expected 0 rows affected (rejected), got %d",
			rows,
		)
	}

	svc, err := queries.GetServiceByID(ctx, "svc-tiebreak")
	if err != nil {
		t.Fatalf("get service: %v", err)
	}

	if svc.Name != "svc-tiebreak-later" {
		t.Errorf("name: got %q, want %q (the rejected earlier write must not have applied)",
			svc.Name, "svc-tiebreak-later")
	}
}

// TestUpsertServiceRows_CreatedAtRoundTripsAndSurvivesNull covers Swarm's creation time: it is read
// back by all three service reads, and a later write that carries NULL -- a manager whose agent
// predates reporting it, during a rolling upgrade -- keeps the stored value instead of erasing it.
func TestUpsertServiceRows_CreatedAtRoundTripsAndSurvivesNull(t *testing.T) {
	queries := migratedDB(t)
	ctx := context.Background()

	const createdAt = "2026-04-02T09:30:00Z"

	first := &db.UpsertServiceParams{
		ServiceID:   "svc-created",
		Name:        "svc-created",
		Mode:        "replicated",
		ImageRef:    "nginx:latest",
		Stack:       sql.NullString{String: "edge", Valid: true},
		CollectedAt: "2026-05-01T00:00:00Z",
		CreatedAt:   sql.NullString{String: createdAt, Valid: true},
		Version:     5,
	}

	_, err := queries.UpsertServiceRows(ctx, first)
	if err != nil {
		t.Fatalf("initial upsert: %v", err)
	}

	assertCreatedAt := func(when string) {
		t.Helper()

		svc, getErr := queries.GetServiceByID(ctx, "svc-created")
		if getErr != nil {
			t.Fatalf("%s: get service: %v", when, getErr)
		}

		listed, listErr := queries.ListServices(ctx)
		if listErr != nil {
			t.Fatalf("%s: list services: %v", when, listErr)
		}

		byStack, stackErr := queries.ListServicesByStack(ctx, "edge")
		if stackErr != nil {
			t.Fatalf("%s: list services by stack: %v", when, stackErr)
		}

		if len(listed) != 1 || len(byStack) != 1 {
			t.Fatalf(
				"%s: got %d listed and %d by stack, want 1 each",
				when,
				len(listed),
				len(byStack),
			)
		}

		for name, got := range map[string]sql.NullString{
			"GetServiceByID":      svc.CreatedAt,
			"ListServices":        listed[0].CreatedAt,
			"ListServicesByStack": byStack[0].CreatedAt,
		} {
			if !got.Valid || got.String != createdAt {
				t.Errorf("%s: %s CreatedAt = %+v, want %q", when, name, got, createdAt)
			}
		}
	}

	assertCreatedAt("after the first write")

	// A newer write that applies (higher version, later collected_at) but carries no creation time.
	later := *first
	later.Version = 6
	later.CollectedAt = "2026-05-01T00:01:00Z"
	later.Name = "svc-created-later"
	later.CreatedAt = sql.NullString{}

	rows, err := queries.UpsertServiceRows(ctx, &later)
	if err != nil {
		t.Fatalf("later upsert: %v", err)
	}

	if rows != 1 {
		t.Fatalf("later upsert: expected 1 row affected, got %d", rows)
	}

	svc, err := queries.GetServiceByID(ctx, "svc-created")
	if err != nil {
		t.Fatalf("get service after the later write: %v", err)
	}

	if svc.Name != "svc-created-later" {
		t.Fatalf("name = %q, want the later write to have applied", svc.Name)
	}

	assertCreatedAt("after a later NULL write")
}

// TestUpsertServiceRows_VersionOverridesSkewedClock covers manager clock skew in both
// directions: version (Swarm's own raft object version) must be the deciding factor even when
// collected_at disagrees, since collected_at is only ever a tiebreak on equal version.
func TestUpsertServiceRows_VersionOverridesSkewedClock(t *testing.T) {
	queries := migratedDB(t)
	ctx := context.Background()

	// Manager A's clock runs ahead: version 1 collected at a *later* wall-clock time than the
	// version 2 write that follows it (manager B's clock, or the raft state itself, is
	// authoritative -- not wall time).
	err := queries.UpsertService(ctx, &db.UpsertServiceParams{
		ServiceID:   "svc-skew",
		Name:        "svc-skew-v1",
		Mode:        "replicated",
		ImageRef:    "nginx:latest",
		Version:     1,
		CollectedAt: "2026-01-01T00:10:00Z",
	})
	if err != nil {
		t.Fatalf("upsert version 1: %v", err)
	}

	// A genuinely newer state (version 2) reported with an *earlier* collected_at than the
	// stale version 1 write above must still win: a lower version can never be more current
	// regardless of whose wall clock says what.
	rows, err := queries.UpsertServiceRows(ctx, &db.UpsertServiceParams{
		ServiceID:   "svc-skew",
		Name:        "svc-skew-v2",
		Mode:        "replicated",
		ImageRef:    "nginx:latest",
		Version:     2,
		CollectedAt: "2026-01-01T00:05:00Z", // earlier than v1's collected_at
	})
	if err != nil {
		t.Fatalf("upsert version 2: %v", err)
	}

	if rows != 1 {
		t.Fatalf(
			"higher version with earlier collected_at: expected 1 row affected (applied), got %d",
			rows,
		)
	}

	svc, err := queries.GetServiceByID(ctx, "svc-skew")
	if err != nil {
		t.Fatalf("get service: %v", err)
	}

	if svc.Name != "svc-skew-v2" {
		t.Errorf("name: got %q, want %q (higher version must win despite older collected_at)",
			svc.Name, "svc-skew-v2")
	}

	// The reverse case: a stale version (1, already superseded above) arriving with a *later*
	// collected_at than what's currently persisted (version 2) must still be rejected --
	// otherwise a slow/delayed manager with a fast clock could resurrect old service state.
	rows, err = queries.UpsertServiceRows(ctx, &db.UpsertServiceParams{
		ServiceID:   "svc-skew",
		Name:        "svc-skew-stale-v1-replay",
		Mode:        "replicated",
		ImageRef:    "nginx:latest",
		Version:     1,
		CollectedAt: "2026-01-01T00:20:00Z", // later than v2's collected_at
	})
	if err != nil {
		t.Fatalf("replay stale version 1: %v", err)
	}

	if rows != 0 {
		t.Fatalf(
			"stale version with later collected_at: expected 0 rows affected (rejected), got %d",
			rows,
		)
	}

	svc, err = queries.GetServiceByID(ctx, "svc-skew")
	if err != nil {
		t.Fatalf("get service: %v", err)
	}

	if svc.Name != "svc-skew-v2" {
		t.Errorf(
			"name: got %q, want %q (stale version replay must not apply despite later collected_at)",
			svc.Name,
			"svc-skew-v2",
		)
	}
}

// TestUpsertTaskRows_VersionOverridesSkewedClock mirrors
// TestUpsertServiceRows_VersionOverridesSkewedClock for tasks: a delayed, lower-version snapshot
// must never revert current_state/finished_at even when its collected_at is later.
func TestUpsertTaskRows_VersionOverridesSkewedClock(t *testing.T) {
	queries := migratedDB(t)
	ctx := context.Background()

	err := queries.UpsertTask(ctx, &db.UpsertTaskParams{
		TaskID:       "task-skew",
		ImageRef:     "alpine:3.19",
		CurrentState: "complete",
		DesiredState: "shutdown",
		Version:      3,
		CollectedAt:  "2026-01-01T00:10:00Z",
		FinishedAt:   sql.NullString{String: "2026-01-01T00:09:00Z", Valid: true},
	})
	if err != nil {
		t.Fatalf("upsert version 3: %v", err)
	}

	// A delayed manager reports an older observation (version 2, task still running) with a
	// *later* collected_at -- must not resurrect current_state to "running" or clear finished_at.
	rows, err := queries.UpsertTaskRows(ctx, &db.UpsertTaskParams{
		TaskID:       "task-skew",
		ImageRef:     "alpine:3.19",
		CurrentState: "running",
		DesiredState: "running",
		Version:      2,
		CollectedAt:  "2026-01-01T00:15:00Z", // later than the version-3 write
	})
	if err != nil {
		t.Fatalf("upsert stale version 2: %v", err)
	}

	if rows != 0 {
		t.Fatalf(
			"lower version with later collected_at: expected 0 rows affected (rejected), got %d",
			rows,
		)
	}

	task, err := queries.GetTaskByID(ctx, "task-skew")
	if err != nil {
		t.Fatalf("get task: %v", err)
	}

	if task.CurrentState != "complete" {
		t.Errorf(
			"current_state: got %q, want %q (stale version replay must not resurrect the task)",
			task.CurrentState,
			"complete",
		)
	}

	if !task.FinishedAt.Valid || task.FinishedAt.String != "2026-01-01T00:09:00Z" {
		t.Errorf("finished_at: got %+v, want valid \"2026-01-01T00:09:00Z\" (must not be cleared)",
			task.FinishedAt)
	}
}

// TestUpsertTask_FirstObservedStartStands: a Swarm task runs only once, so the first start
// recorded is kept. A later snapshot carrying a later start (the time of a later status change) and
// a terminal one carrying none both leave it alone.
func TestUpsertTask_FirstObservedStartStands(t *testing.T) {
	queries := migratedDB(t)
	ctx := context.Background()

	const firstStart = "2026-01-01T00:01:00Z"

	writes := []db.UpsertTaskParams{
		{
			CurrentState: "running",
			DesiredState: "running",
			Version:      1,
			CollectedAt:  "2026-01-01T00:02:00Z",
			StartedAt:    sql.NullString{String: firstStart, Valid: true},
		},
		{
			CurrentState: "running",
			DesiredState: "running",
			Version:      2,
			CollectedAt:  "2026-01-01T00:05:00Z",
			StartedAt:    sql.NullString{String: "2026-01-01T00:04:00Z", Valid: true},
		},
		{
			CurrentState: "shutdown",
			DesiredState: "shutdown",
			Version:      3,
			CollectedAt:  "2026-01-01T00:09:00Z",
		},
	}

	for idx := range writes {
		writes[idx].TaskID = "task-start"
		writes[idx].ImageRef = "alpine:3.19"

		err := queries.UpsertTask(ctx, &writes[idx])
		if err != nil {
			t.Fatalf("upsert %d: %v", idx, err)
		}

		task, err := queries.GetTaskByID(ctx, "task-start")
		if err != nil {
			t.Fatalf("get task: %v", err)
		}

		if !task.StartedAt.Valid || task.StartedAt.String != firstStart {
			t.Errorf("after write %d: started_at = %+v, want %q", idx, task.StartedAt, firstStart)
		}
	}
}

// TestUpsertNodeRows_VersionOverridesSkewedClock mirrors
// TestUpsertServiceRows_VersionOverridesSkewedClock for nodes.
func TestUpsertNodeRows_VersionOverridesSkewedClock(t *testing.T) {
	queries := migratedDB(t)
	ctx := context.Background()

	err := queries.UpsertNode(ctx, &db.UpsertNodeParams{
		NodeID:        "node-skew",
		Hostname:      "node-skew.local",
		Role:          "manager",
		Availability:  "active",
		Status:        "ready",
		EngineVersion: "27.0.0",
		OS:            "linux",
		Arch:          "amd64",
		Version:       2,
		CollectedAt:   "2026-01-01T00:10:00Z",
	})
	if err != nil {
		t.Fatalf("upsert version 2: %v", err)
	}

	// Stale (version 1) write with a later collected_at must be rejected.
	rows, err := queries.UpsertNodeRows(ctx, &db.UpsertNodeParams{
		NodeID:        "node-skew",
		Hostname:      "node-skew-stale.local",
		Role:          "manager",
		Availability:  "active",
		Status:        "down",
		EngineVersion: "27.0.0",
		OS:            "linux",
		Arch:          "amd64",
		Version:       1,
		CollectedAt:   "2026-01-01T00:20:00Z",
	})
	if err != nil {
		t.Fatalf("upsert stale version 1: %v", err)
	}

	if rows != 0 {
		t.Fatalf(
			"lower version with later collected_at: expected 0 rows affected (rejected), got %d",
			rows,
		)
	}

	node, err := queries.GetNodeByID(ctx, "node-skew")
	if err != nil {
		t.Fatalf("get node: %v", err)
	}

	if node.Status != "ready" {
		t.Errorf(
			"status: got %q, want %q (stale version replay must not apply)",
			node.Status,
			"ready",
		)
	}
}

// TestUpsertServiceRows_LegacyZeroVersionFallsBackToCollectedAt covers a rolling upgrade: an
// old, pre-migration-026 agent always reports version 0 (the Go zero value for a field it never
// populates), which must be treated as "unknown", not "definitely oldest". Once one upgraded
// agent's positive-version write lands, a still-old agent's version-0 write must still be able
// to apply on top of it (via the collected_at fallback) -- otherwise the row freezes for the
// rest of the rollout, since 0 can never numerically beat a positive version.
func TestUpsertServiceRows_LegacyZeroVersionFallsBackToCollectedAt(t *testing.T) {
	queries := migratedDB(t)
	ctx := context.Background()

	// An upgraded agent reports a real version first.
	err := queries.UpsertService(ctx, &db.UpsertServiceParams{
		ServiceID:   "svc-legacy",
		Name:        "svc-legacy-upgraded",
		Mode:        "replicated",
		ImageRef:    "nginx:latest",
		Version:     7,
		CollectedAt: "2026-01-01T00:10:00Z",
	})
	if err != nil {
		t.Fatalf("upsert upgraded-agent version: %v", err)
	}

	// A still-old agent (version 0) reports a later observation. Without the version=0 legacy
	// fallback, `0 > 7` is false and this write would be rejected forever.
	rows, err := queries.UpsertServiceRows(ctx, &db.UpsertServiceParams{
		ServiceID:   "svc-legacy",
		Name:        "svc-legacy-old-agent",
		Mode:        "replicated",
		ImageRef:    "nginx:latest",
		Version:     0,
		CollectedAt: "2026-01-01T00:20:00Z",
	})
	if err != nil {
		t.Fatalf("upsert legacy-agent version 0: %v", err)
	}

	if rows != 1 {
		t.Fatalf(
			"legacy version 0 with later collected_at: expected 1 row affected (applied), got %d",
			rows,
		)
	}

	svc, err := queries.GetServiceByID(ctx, "svc-legacy")
	if err != nil {
		t.Fatalf("get service: %v", err)
	}

	if svc.Name != "svc-legacy-old-agent" {
		t.Errorf(
			"name: got %q, want %q (legacy version-0 write must apply via collected_at fallback)",
			svc.Name,
			"svc-legacy-old-agent",
		)
	}

	// A stale legacy write (version 0, earlier collected_at than what's now persisted) must
	// still be rejected -- the fallback only restores collected_at ordering, it doesn't disable
	// staleness checks entirely.
	rows, err = queries.UpsertServiceRows(ctx, &db.UpsertServiceParams{
		ServiceID:   "svc-legacy",
		Name:        "svc-legacy-stale-replay",
		Mode:        "replicated",
		ImageRef:    "nginx:latest",
		Version:     0,
		CollectedAt: "2026-01-01T00:15:00Z", // earlier than the version-0 write already applied
	})
	if err != nil {
		t.Fatalf("upsert stale legacy replay: %v", err)
	}

	if rows != 0 {
		t.Fatalf("stale legacy version 0 replay: expected 0 rows affected (rejected), got %d", rows)
	}
}

// TestGetServiceByID_ReplicasRunningIsLiveFromTasks guards the fix for a bug where
// replicas_running was read straight off the stored column: Docker's ServiceStatus.RunningTasks
// (what that column is written from) does not bump the service's own Swarm object version, so a
// delayed, equal-version service snapshot could carry a stale replicas_running the version guard
// had no way to reject. GetServiceByID/ListServices/ListServicesByStack must instead report a
// live count derived from the tasks table (each task row is independently version/collected_at
// guarded), ignoring whatever was last written to services.replicas_running.
func TestGetServiceByID_ReplicasRunningIsLiveFromTasks(t *testing.T) {
	queries := migratedDB(t)
	ctx := context.Background()

	// The stored column says 5 replicas running -- deliberately wrong/stale.
	err := queries.UpsertService(ctx, &db.UpsertServiceParams{
		ServiceID:       "svc-replicas",
		Name:            "svc-replicas",
		Mode:            "replicated",
		ImageRef:        "nginx:latest",
		ReplicasRunning: sql.NullInt64{Int64: 5, Valid: true},
		CollectedAt:     "2026-01-01T00:00:00Z",
	})
	if err != nil {
		t.Fatalf("upsert service: %v", err)
	}

	// Only 2 tasks are actually running; a third is complete (must not count).
	for _, task := range []struct {
		id, state string
	}{
		{"task-r1", "running"},
		{"task-r2", "running"},
		{"task-done", "complete"},
	} {
		err = queries.UpsertTask(ctx, &db.UpsertTaskParams{
			TaskID:       task.id,
			ServiceID:    sql.NullString{String: "svc-replicas", Valid: true},
			ImageRef:     "nginx:latest",
			CurrentState: task.state,
			DesiredState: "running",
			CollectedAt:  "2026-01-01T00:00:00Z",
		})
		if err != nil {
			t.Fatalf("upsert task %q: %v", task.id, err)
		}
	}

	svc, err := queries.GetServiceByID(ctx, "svc-replicas")
	if err != nil {
		t.Fatalf("get service: %v", err)
	}

	if !svc.ReplicasRunning.Valid || svc.ReplicasRunning.Int64 != 2 {
		t.Errorf(
			"GetServiceByID replicas_running: got %+v, want valid 2 (live count from tasks, not the stale stored 5)",
			svc.ReplicasRunning,
		)
	}

	services, err := queries.ListServices(ctx)
	if err != nil {
		t.Fatalf("list services: %v", err)
	}

	if len(services) != 1 || !services[0].ReplicasRunning.Valid ||
		services[0].ReplicasRunning.Int64 != 2 {
		t.Errorf("ListServices replicas_running: got %+v, want valid 2", services)
	}
}

// TestPruneServicesNotIn_DeletesRowsNotInKeep guards the plain not-in-keep prune contract:
// PruneServicesNotIn no longer arbitrates a per-snapshot cutoff (that responsibility now lives
// entirely with the caller — internal/transport/hub.clusterWideKindsStep gates this to the
// confirmed Swarm leader before it's ever invoked) — every row absent from keep is deleted.
func TestPruneServicesNotIn_DeletesRowsNotInKeep(t *testing.T) {
	queries := migratedDB(t)
	ctx := context.Background()

	err := queries.UpsertService(ctx, &db.UpsertServiceParams{
		ServiceID:   "svc-prune-absent",
		Name:        "svc-prune-absent",
		Mode:        "replicated",
		ImageRef:    "nginx:latest",
		Version:     5,
		CollectedAt: "2026-01-01T00:00:00Z",
	})
	if err != nil {
		t.Fatalf("upsert service: %v", err)
	}

	err = queries.UpsertService(ctx, &db.UpsertServiceParams{
		ServiceID:   "svc-prune-kept",
		Name:        "svc-prune-kept",
		Mode:        "replicated",
		ImageRef:    "nginx:latest",
		Version:     5,
		CollectedAt: "2026-01-01T00:00:00Z",
	})
	if err != nil {
		t.Fatalf("upsert service: %v", err)
	}

	err = queries.PruneServicesNotIn(ctx, []string{"svc-prune-kept"})
	if err != nil {
		t.Fatalf("prune services: %v", err)
	}

	_, err = queries.GetServiceByID(ctx, "svc-prune-absent")
	if !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("absent service should be pruned, got err=%v", err)
	}

	_, err = queries.GetServiceByID(ctx, "svc-prune-kept")
	if err != nil {
		t.Fatalf("kept service must survive the prune: %v", err)
	}
}

// TestPruneServicesNotIn_TombstonePermanentlyBlocksResurrection guards the reverse failure: once
// a service is pruned, a delayed write from a since-superseded source that still lists it must
// not resurrect it via a plain INSERT -- there is no existing row for the upsert's ON CONFLICT
// guard to compare against once the row is gone. PruneServicesNotIn tombstones what it deletes,
// and the tombstone permanently blocks that resource_id (Swarm never reuses object IDs, so there
// is no write -- regardless of version or collected_at -- that could prove a legitimate revival).
func TestPruneServicesNotIn_TombstonePermanentlyBlocksResurrection(t *testing.T) {
	queries := migratedDB(t)
	ctx := context.Background()

	err := queries.UpsertService(ctx, &db.UpsertServiceParams{
		ServiceID:   "svc-tombstone",
		Name:        "svc-tombstone",
		Mode:        "replicated",
		ImageRef:    "nginx:latest",
		Version:     5,
		CollectedAt: "2026-01-01T00:00:00Z",
	})
	if err != nil {
		t.Fatalf("upsert service: %v", err)
	}

	err = queries.PruneServicesNotIn(ctx, nil)
	if err != nil {
		t.Fatalf("prune services: %v", err)
	}

	_, err = queries.GetServiceByID(ctx, "svc-tombstone")
	if !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("service should be pruned, got err=%v", err)
	}

	tomb, err := queries.GetResourceTombstone(ctx, "service", "svc-tombstone")
	if err != nil {
		t.Fatalf("get tombstone: %v", err)
	}

	if tomb.Version != 5 {
		t.Fatalf("tombstone version: got %d, want 5 (the deleted row's own last-known version)",
			tomb.Version)
	}

	// A delayed write from a since-superseded source reports the service as if it still exists,
	// at a strictly higher version and later collected_at than anything recorded above. Under the
	// old version-cutoff design this would have cleared the tombstone; permanently, it must not:
	// Swarm never reuses IDs, so nothing can prove this is a legitimate revival rather than a
	// stale write racing the deletion.
	blocked, err := queries.ResourceTombstoneBlocks(ctx, "service", "svc-tombstone")
	if err != nil {
		t.Fatalf("check tombstone: %v", err)
	}

	if !blocked {
		t.Fatal("a tombstoned resource_id must always block, regardless of version/collected_at")
	}

	// ResourceTombstoneBlocks itself never clears the tombstone (unlike the retired
	// tombstoneCleared logic) — a second check must still block.
	blocked, err = queries.ResourceTombstoneBlocks(ctx, "service", "svc-tombstone")
	if err != nil {
		t.Fatalf("check tombstone: %v", err)
	}

	if !blocked {
		t.Fatal("tombstone must remain in place across repeated checks — it is never cleared")
	}
}

func TestDeleteImageCheckIfNotRefreshed_KeepsRefreshedRow(t *testing.T) {
	queries := migratedDB(t)
	ctx := context.Background()

	const (
		imageRef = "nginx:latest"
		platform = "linux/arm64"
	)

	reconcileStart := time.Now().UTC().Unix()

	// Row last checked well before the reconciliation began: genuinely obsolete, so it goes.
	err := queries.UpsertImageCheck(ctx, &db.UpsertImageCheckParams{
		ImageRef:    imageRef,
		Platform:    platform,
		LastCheckAt: reconcileStart - 3600,
	})
	if err != nil {
		t.Fatalf("upsert stale row: %v", err)
	}

	err = queries.DeleteImageCheckIfNotRefreshed(ctx, imageRef, platform, reconcileStart)
	if err != nil {
		t.Fatalf("delete stale row: %v", err)
	}

	_, err = queries.GetImageCheck(ctx, imageRef, platform)
	if !errors.Is(err, sql.ErrNoRows) {
		t.Errorf("stale row should have been deleted, got err=%v", err)
	}

	// Same row, but refreshed after the reconciliation began — a concurrent check wrote it, so
	// the delete must not fire even though the caller decided it was obsolete.
	err = queries.UpsertImageCheck(ctx, &db.UpsertImageCheckParams{
		ImageRef:    imageRef,
		Platform:    platform,
		LastCheckAt: reconcileStart + 1,
	})
	if err != nil {
		t.Fatalf("upsert refreshed row: %v", err)
	}

	err = queries.DeleteImageCheckIfNotRefreshed(ctx, imageRef, platform, reconcileStart)
	if err != nil {
		t.Fatalf("delete refreshed row: %v", err)
	}

	row, err := queries.GetImageCheck(ctx, imageRef, platform)
	if err != nil {
		t.Fatalf("refreshed row should have survived: %v", err)
	}

	if row.LastCheckAt != reconcileStart+1 {
		t.Errorf("last_check_at: got %d, want %d", row.LastCheckAt, reconcileStart+1)
	}
}

// insertSearchable stores one audit event whose stored fields the search reads.
func insertSearchable(t *testing.T, queries *db.Queries, operationID, targetID, errorText string) {
	t.Helper()

	params := &db.InsertAuditEventParams{
		OperationID: operationID,
		Trigger:     "manual",
		Actor:       "Admin",
		TargetType:  "container",
		TargetID:    targetID,
		TargetName:  sql.NullString{String: "api-" + operationID, Valid: true},
		Action:      "container.restart",
		Result:      "failure",
		StartedAt:   time.Date(2026, time.October, 17, 9, 0, 0, 0, time.UTC),
	}
	if errorText != "" {
		params.ErrorDetails = sql.NullString{String: errorText, Valid: true}
	}

	err := queries.InsertAuditEvent(context.Background(), params)
	if err != nil {
		t.Fatalf("insert %s: %v", operationID, err)
	}
}

// searchAll answers one search the three ways the API asks it — the page, its total and the facet
// counts — and fails the test when they disagree, since the Activity page shows all three at once.
func searchAll(t *testing.T, queries *db.Queries, query string) []string {
	t.Helper()

	ctx := context.Background()
	params := &db.AuditFilterParams{Query: query, Limit: 100}

	events, err := queries.ListAuditEventsFiltered(ctx, params)
	if err != nil {
		t.Fatalf("list %q: %v", query, err)
	}

	total, err := queries.CountAuditEventsFiltered(ctx, params)
	if err != nil {
		t.Fatalf("count %q: %v", query, err)
	}

	facets, err := queries.CountAuditEventFacets(ctx, params)
	if err != nil {
		t.Fatalf("facets %q: %v", query, err)
	}

	var actionTotal int64

	for _, facet := range facets {
		if facet.Facet == "action" {
			actionTotal += facet.Count
		}
	}

	if total != int64(len(events)) || actionTotal != total {
		t.Fatalf(
			"search %q: list %d, count %d, action facet %d",
			query,
			len(events),
			total,
			actionTotal,
		)
	}

	ids := make([]string, 0, len(events))
	for idx := range events {
		ids = append(ids, events[idx].OperationID)
	}

	slices.Sort(ids)

	return ids
}

// The search reaches older events than the loaded page because it runs in the database, over the
// stored fields: a container ID typed in part finds its events.
func TestAuditSearch_MatchesStoredFieldsCaseInsensitively(t *testing.T) {
	queries := migratedDB(t)

	insertSearchable(t, queries, "op-a", "3f9c2a71be04d5e6", "")
	insertSearchable(t, queries, "op-b", "77aa01bb02cc03dd", "engine said: no such container")

	cases := []struct {
		query string
		want  []string
	}{
		{"", []string{"op-a", "op-b"}},
		{"2a71be", []string{"op-a"}},
		{"3F9C", []string{"op-a"}},
		{"admin", []string{"op-a", "op-b"}},
		{"api-op-b", []string{"op-b"}},
		{"op-a", []string{"op-a"}},
		{"NO SUCH", []string{"op-b"}},
		{"container.rest", []string{"op-a", "op-b"}},
		{"nothing matches this", []string{}},
	}

	for _, tc := range cases {
		got := searchAll(t, queries, tc.query)
		if !slices.Equal(got, tc.want) {
			t.Errorf("search %q: got %v, want %v", tc.query, got, tc.want)
		}
	}
}

// %, _ and a backslash are characters to look for, not patterns: a search for "50%" must not match
// every event that contains "50".
func TestAuditSearch_TreatsWildcardsLiterally(t *testing.T) {
	queries := migratedDB(t)

	insertSearchable(t, queries, "op-pct", "ctr-1", "disk 50% full")
	insertSearchable(t, queries, "op-plain", "ctr-2", "disk 500 MB free")
	insertSearchable(t, queries, "op-under", "ctr-3", "bad name a_b")
	insertSearchable(t, queries, "op-slash", "ctr-4", `path C:\data`)

	cases := []struct {
		query string
		want  []string
	}{
		{"50%", []string{"op-pct"}},
		{"%", []string{"op-pct"}},
		{"a_b", []string{"op-under"}},
		{`\`, []string{"op-slash"}},
		{`C:\d`, []string{"op-slash"}},
	}

	for _, tc := range cases {
		got := searchAll(t, queries, tc.query)
		if !slices.Equal(got, tc.want) {
			t.Errorf("search %q: got %v, want %v", tc.query, got, tc.want)
		}
	}
}

// A row stored before the insert site redacted still holds the credential. The search reads error
// text as the API shows it, so it cannot be used to test guesses against what the API hides.
func TestAuditSearch_ReadsErrorTextRedacted(t *testing.T) {
	database := dbtest.Open(t)
	queries := db.New(database)

	_, err := database.ExecContext(context.Background(), `INSERT INTO audit_events
		(operation_id, trigger, actor, target_type, target_id, action, result, error_details, started_at)
		VALUES ('op-legacy', 'manual', 'admin', 'node', 'n1', 'node.prune', 'failure',
		        'Cannot connect to tcp://deploy:hunter2@10.0.0.5:2376', '2026-10-17T09:00:00Z')`)
	if err != nil {
		t.Fatalf("insert raw legacy row: %v", err)
	}

	if got := searchAll(t, queries, "hunter2"); len(got) != 0 {
		t.Errorf("search for the stored password matched %v", got)
	}

	if got := searchAll(t, queries, "cannot connect"); !slices.Equal(got, []string{"op-legacy"}) {
		t.Errorf("search for the visible error text: got %v, want [op-legacy]", got)
	}
}
