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

package hub

import (
	"context"
	"database/sql"
	"encoding/json"
	"testing"
	"time"

	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/db/dbtest"
	"github.com/leinardi/runhold/internal/transport/wire"
)

// The three heartbeat-borne writes the per-session guards exist to skip.
const (
	writeCapability = "capability"
	writeTelemetry  = "telemetry"
	writeBinding    = "binding"
)

// writeCounterSchema counts writes with triggers rather than inferring them from stored timestamps:
// those have one-second resolution, so two writes inside a second look like one, and the telemetry
// row carries no write marker at all. The capability trigger is limited to its own columns, so the
// last_seen_at update every heartbeat makes is not counted. fail_writes lets a test make one of the
// three writes fail.
var writeCounterSchema = []string{
	`CREATE TABLE write_counts (target TEXT PRIMARY KEY, n INTEGER NOT NULL)`,
	`INSERT INTO write_counts (target, n) VALUES ('capability', 0), ('telemetry', 0), ('binding', 0)`,
	`CREATE TABLE fail_writes (target TEXT PRIMARY KEY)`,

	`CREATE TRIGGER count_capability AFTER UPDATE OF compose_capability, compose_capability_session ON agents
	 BEGIN UPDATE write_counts SET n = n + 1 WHERE target = 'capability'; END`,
	`CREATE TRIGGER fail_capability BEFORE UPDATE OF compose_capability, compose_capability_session ON agents
	 WHEN EXISTS (SELECT 1 FROM fail_writes WHERE target = 'capability')
	 BEGIN SELECT RAISE(ABORT, 'forced capability failure'); END`,

	`CREATE TRIGGER count_telemetry_insert AFTER INSERT ON agent_telemetry
	 BEGIN UPDATE write_counts SET n = n + 1 WHERE target = 'telemetry'; END`,
	`CREATE TRIGGER count_telemetry_update AFTER UPDATE ON agent_telemetry
	 BEGIN UPDATE write_counts SET n = n + 1 WHERE target = 'telemetry'; END`,
	`CREATE TRIGGER fail_telemetry BEFORE INSERT ON agent_telemetry
	 WHEN EXISTS (SELECT 1 FROM fail_writes WHERE target = 'telemetry')
	 BEGIN SELECT RAISE(ABORT, 'forced telemetry failure'); END`,

	`CREATE TRIGGER count_binding_insert AFTER INSERT ON agent_node_bindings
	 BEGIN UPDATE write_counts SET n = n + 1 WHERE target = 'binding'; END`,
	`CREATE TRIGGER count_binding_update AFTER UPDATE ON agent_node_bindings
	 BEGIN UPDATE write_counts SET n = n + 1 WHERE target = 'binding'; END`,
	`CREATE TRIGGER fail_binding BEFORE INSERT ON agent_node_bindings
	 WHEN EXISTS (SELECT 1 FROM fail_writes WHERE target = 'binding')
	 BEGIN SELECT RAISE(ABORT, 'forced binding failure'); END`,
}

const guardAgentID = "agent-guarded"

// guardFixture drives handleHeartbeat directly, on one registered session, against a real database
// whose writes are counted.
type guardFixture struct {
	t        *testing.T
	database *sql.DB
	queries  *db.Queries
	hub      *Hub
	sess     *session
}

func newGuardFixture(t *testing.T) *guardFixture {
	t.Helper()

	database := dbtest.Open(t)
	queries := db.New(database)

	for _, stmt := range writeCounterSchema {
		_, err := database.ExecContext(t.Context(), stmt)
		if err != nil {
			t.Fatalf("install write counter: %v\n%s", err, stmt)
		}
	}

	fixture := &guardFixture{t: t, database: database, queries: queries, hub: New(queries, nil)}
	fixture.insertAgent(guardAgentID)
	fixture.reconnect()

	return fixture
}

func (f *guardFixture) insertAgent(agentID string) {
	f.t.Helper()

	err := f.queries.InsertAgent(context.Background(), &db.InsertAgentParams{
		AgentID:       agentID,
		TokenHash:     "not-a-real-hash",
		Hostname:      agentID + "-host",
		DisplayName:   agentID + "-host",
		OS:            "linux",
		Arch:          "amd64",
		EngineVersion: "27.0.0",
		SwarmRole:     "manager",
		EnrolledAt:    time.Now().UTC(),
	})
	if err != nil {
		f.t.Fatalf("insert agent %s: %v", agentID, err)
	}
}

// reconnect replaces the agent's session with a fresh one, as a new connection does.
func (f *guardFixture) reconnect() {
	f.sess = &session{
		agentID:   guardAgentID,
		sessionID: "session-" + time.Now().Format(time.RFC3339Nano),
	}

	f.hub.mu.Lock()
	f.hub.sessions[guardAgentID] = f.sess
	f.hub.mu.Unlock()
}

func (f *guardFixture) heartbeat(payload *wire.HeartbeatPayload) {
	f.t.Helper()

	encoded, err := json.Marshal(payload)
	if err != nil {
		f.t.Fatalf("encode heartbeat: %v", err)
	}

	err = f.hub.handleHeartbeat(context.Background(), f.sess, &wire.Envelope{
		Type:    wire.TypeHeartbeat,
		Payload: encoded,
	})
	if err != nil {
		f.t.Fatalf("handle heartbeat: %v", err)
	}
}

// counts reads the three counters and resets them, so each assertion covers only the heartbeats
// sent since the previous one.
func (f *guardFixture) counts() map[string]int {
	f.t.Helper()

	rows, err := f.database.QueryContext(context.Background(), `SELECT target, n FROM write_counts`)
	if err != nil {
		f.t.Fatalf("read write counts: %v", err)
	}

	defer rows.Close()

	got := map[string]int{}

	for rows.Next() {
		var (
			target string
			count  int
		)

		err = rows.Scan(&target, &count)
		if err != nil {
			f.t.Fatalf("scan write count: %v", err)
		}

		got[target] = count
	}

	err = rows.Err()
	if err != nil {
		f.t.Fatalf("iterate write counts: %v", err)
	}

	_, err = f.database.ExecContext(context.Background(), `UPDATE write_counts SET n = 0`)
	if err != nil {
		f.t.Fatalf("reset write counts: %v", err)
	}

	return got
}

func (f *guardFixture) expect(what string, capability, telemetry, binding int) {
	f.t.Helper()

	got := f.counts()
	want := map[string]int{
		writeCapability: capability,
		writeTelemetry:  telemetry,
		writeBinding:    binding,
	}

	for _, target := range []string{writeCapability, writeTelemetry, writeBinding} {
		if got[target] != want[target] {
			f.t.Errorf("%s: %s writes = %d, want %d", what, target, got[target], want[target])
		}
	}
}

func (f *guardFixture) failWrites(target string, fail bool) {
	f.t.Helper()

	stmt := `DELETE FROM fail_writes WHERE target = ?`
	if fail {
		stmt = `INSERT INTO fail_writes (target) VALUES (?)`
	}

	_, err := f.database.ExecContext(context.Background(), stmt, target)
	if err != nil {
		f.t.Fatalf("set fail_writes %s=%v: %v", target, fail, err)
	}
}

// guardSampleAt is a fixed sample time: the guard must compare whole rows, so tests that change the
// reading keep the timestamp still.
var guardSampleAt = time.Date(2026, 9, 1, 12, 0, 0, 0, time.UTC)

func steadyHeartbeat(nodeID, cliVersion string, usedBytes int64) *wire.HeartbeatPayload {
	return &wire.HeartbeatPayload{
		DockerAvailable: true,
		Report: wire.AgentReport{
			Version:    wire.AgentReportVersion,
			SelfNodeID: nodeID,
			Compose: &wire.ComposeCapability{
				Version:    wire.ComposeCapabilityVersion,
				CLIVersion: cliVersion,
				Projects: []wire.ComposeProjectCapability{
					{ProjectName: "media", RefreshEligible: true},
				},
				CapabilityComplete:  true,
				CredentialsComplete: true,
			},
			Disk: &wire.DiskTelemetry{
				Available:     true,
				DockerRootDir: "/var/lib/docker",
				TotalBytes:    1000,
				UsedBytes:     usedBytes,
				CollectedAt:   guardSampleAt,
			},
		},
	}
}

// TestHeartbeatGuards_IdenticalHeartbeatsWriteOnce: the steady state an idle agent produces every
// thirty seconds writes each fact once per session and then nothing.
func TestHeartbeatGuards_IdenticalHeartbeatsWriteOnce(t *testing.T) {
	t.Parallel()

	fixture := newGuardFixture(t)

	fixture.heartbeat(steadyHeartbeat("node-1", "2.40.0", 400))
	fixture.heartbeat(steadyHeartbeat("node-1", "2.40.0", 400))
	fixture.expect("two identical heartbeats", 1, 1, 1)

	fixture.heartbeat(steadyHeartbeat("node-1", "2.40.0", 400))
	fixture.expect("a third identical heartbeat", 0, 0, 0)
}

// TestHeartbeatGuards_ChangesAreWritten: each fact is written again the moment it differs. The
// telemetry case keeps collected_at still and changes only a figure, because the guard compares
// the whole row and not the sample time.
func TestHeartbeatGuards_ChangesAreWritten(t *testing.T) {
	t.Parallel()

	fixture := newGuardFixture(t)

	fixture.heartbeat(steadyHeartbeat("node-1", "2.40.0", 400))
	fixture.expect("first heartbeat", 1, 1, 1)

	fixture.heartbeat(steadyHeartbeat("node-1", "2.41.0", 400))
	fixture.expect("changed capability", 1, 0, 0)

	fixture.heartbeat(steadyHeartbeat("node-2", "2.41.0", 400))
	fixture.expect("changed node ID", 0, 0, 1)

	fixture.heartbeat(steadyHeartbeat("node-2", "2.41.0", 450))
	fixture.expect("same collected_at, different totals", 0, 1, 0)
}

// TestHeartbeatGuards_RefusedClaimIsRetried: a refused claim leaves this agent's row at unknown, so
// it must be written on every heartbeat -- the offline handoff depends on the claim being retried --
// and a claim applied before the refusal must be written back afterwards rather than taken for the
// row's current value.
func TestHeartbeatGuards_RefusedClaimIsRetried(t *testing.T) {
	t.Parallel()

	fixture := newGuardFixture(t)

	// Another agent, not offline, already holds node-2.
	fixture.insertAgent("agent-incumbent")

	_, err := fixture.queries.ApplyAgentNodeBinding(
		context.Background(),
		&db.ApplyAgentNodeBindingParams{
			AgentID:    "agent-incumbent",
			State:      db.AgentNodeBindingStateSwarmNode,
			NodeID:     "node-2",
			SessionID:  "incumbent-session",
			ObservedAt: time.Now().UTC().Format(time.RFC3339),
		},
	)
	if err != nil {
		t.Fatalf("bind incumbent: %v", err)
	}

	fixture.counts()

	fixture.heartbeat(steadyHeartbeat("node-1", "2.40.0", 400))
	fixture.expect("node-1 applied", 1, 1, 1)

	fixture.heartbeat(steadyHeartbeat("node-2", "2.40.0", 400))
	fixture.heartbeat(steadyHeartbeat("node-2", "2.40.0", 400))
	fixture.expect("node-2 refused twice", 0, 0, 2)

	fixture.heartbeat(steadyHeartbeat("node-1", "2.40.0", 400))
	fixture.expect("node-1 again after the refusal", 0, 0, 1)

	binding, err := fixture.queries.GetAgentNodeBinding(context.Background(), guardAgentID)
	if err != nil {
		t.Fatalf("get binding: %v", err)
	}

	if binding.State != db.AgentNodeBindingStateSwarmNode || binding.NodeID.String != "node-1" {
		t.Errorf(
			"binding = %s/%s, want swarm_node/node-1 written back",
			binding.State,
			binding.NodeID.String,
		)
	}
}

// TestHeartbeatGuards_ReconnectWritesAll: the guards live on the session, so a new connection
// writes every fact once even when nothing changed.
func TestHeartbeatGuards_ReconnectWritesAll(t *testing.T) {
	t.Parallel()

	fixture := newGuardFixture(t)

	fixture.heartbeat(steadyHeartbeat("node-1", "2.40.0", 400))
	fixture.counts()

	fixture.reconnect()
	fixture.heartbeat(steadyHeartbeat("node-1", "2.40.0", 400))
	fixture.heartbeat(steadyHeartbeat("node-1", "2.40.0", 400))
	fixture.expect("identical heartbeats on a new session", 1, 1, 1)
}

// TestHeartbeatGuards_FailedWriteLeavesGuardUnset: a guard is set only after its write succeeded, so
// a write that failed is attempted again by the next identical heartbeat.
func TestHeartbeatGuards_FailedWriteLeavesGuardUnset(t *testing.T) {
	t.Parallel()

	for _, target := range []string{writeCapability, writeTelemetry, writeBinding} {
		t.Run(target, func(t *testing.T) {
			t.Parallel()

			fixture := newGuardFixture(t)

			fixture.failWrites(target, true)
			fixture.heartbeat(steadyHeartbeat("node-1", "2.40.0", 400))
			fixture.counts()

			fixture.failWrites(target, false)
			fixture.heartbeat(steadyHeartbeat("node-1", "2.40.0", 400))

			got := fixture.counts()
			if got[target] != 1 {
				t.Errorf("%s writes after the failed one = %d, want 1", target, got[target])
			}

			for _, other := range []string{writeCapability, writeTelemetry, writeBinding} {
				if other != target && got[other] != 0 {
					t.Errorf(
						"%s writes = %d, want 0: it succeeded the first time",
						other,
						got[other],
					)
				}
			}
		})
	}
}

// TestHeartbeatGuards_PreservedClaimClearsGuard: an unknown claim against a held binding is
// preserved rather than applied, so it clears the guard like a refusal does, and the next claim is
// written.
func TestHeartbeatGuards_PreservedClaimClearsGuard(t *testing.T) {
	t.Parallel()

	fixture := newGuardFixture(t)

	fixture.heartbeat(steadyHeartbeat("node-1", "2.40.0", 400))
	fixture.counts()

	unreachable := steadyHeartbeat("node-1", "2.40.0", 400)
	unreachable.DockerAvailable = false
	fixture.heartbeat(unreachable)
	fixture.expect("unknown claim preserved", 0, 0, 0)

	fixture.heartbeat(steadyHeartbeat("node-1", "2.40.0", 400))
	fixture.expect("node-1 after the preserved claim", 0, 0, 1)
}
