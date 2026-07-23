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
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/leinardi/runhold/internal/db"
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
	database := openTestDB(t)
	ctx := context.Background()

	err := db.Migrate(ctx, database)
	if err != nil {
		t.Fatalf("migrate: %v", err)
	}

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
