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

package hub_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/testsync"
	"github.com/leinardi/runhold/internal/transport/wire"
)

// telemetryRow waits for this agent's stored reading. Polled rather than read once: persistence
// happens on the hub's own goroutine, and a single read would be a race dressed up as an assertion.
// The what parameter carries this caller's reason for expecting a row, so a timeout names the
// contract that was broken rather than repeating one generic sentence for every caller.
func telemetryRow(
	ctx context.Context,
	t *testing.T,
	queries *db.Queries,
	agentID, what string,
) db.AgentTelemetry {
	t.Helper()

	var row db.AgentTelemetry

	testsync.WaitFor(t, telemetryWait, what, func() bool {
		rows, err := queries.ListAgentTelemetry(ctx)
		if err != nil {
			t.Fatalf("list agent telemetry: %v", err)
		}

		// Indexed: db.AgentTelemetry is large enough that gocritic flags the per-iteration copy.
		for idx := range rows {
			if rows[idx].AgentID == agentID {
				row = rows[idx]

				return true
			}
		}

		return false
	})

	return row
}

// telemetryWait is how long a heartbeat's reading has to reach the database.
const telemetryWait = 2 * time.Second

func telemetryHeartbeat(disk *wire.DiskTelemetry) wire.HeartbeatPayload {
	return wire.HeartbeatPayload{
		DockerAvailable: true,
		Report: wire.AgentReport{
			Version: wire.AgentReportVersion,
			Disk:    disk,
		},
	}
}

// connectTelemetryAgent dials one agent session and says hello on it, returning the connection the
// heartbeat must then be sent on: telemetry is fenced to the current session, so a second dial
// would be a different session and its reading would be refused.
// It takes no context of its own: the dial and the hello both belong to the test, so both derive
// from t.Context, and the caller keeps its own context for the heartbeat that follows.
func connectTelemetryAgent(t *testing.T, fixture *hubServer, agentID string) *websocket.Conn {
	t.Helper()

	conn := fixture.dialAgent(t, agentID)
	t.Cleanup(func() { conn.CloseNow() })

	sendEnvelope(t.Context(), t, conn, wire.TypeHello, wire.HelloPayload{
		DockerAvailable: true,
		EngineVersion:   "27.0.0",
		Hostname:        "hub-test-host",
		ProtocolVersion: wire.ProtocolVersion,
	})

	return conn
}

// TestHeartbeat_PersistsDiskTelemetry: the reading rides the agent's own heartbeat because a node
// record comes from a Swarm manager listing the cluster, and a manager cannot see another node's
// filesystem. This is the whole path — agent says it, hub stores it.
func TestHeartbeat_PersistsDiskTelemetry(t *testing.T) {
	t.Parallel()

	fixture := setupHubServer(t, hubServerOptions{})
	agentID, queries := fixture.agentID, fixture.queries

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	agentConn := connectTelemetryAgent(t, fixture, agentID)

	sampledAt := time.Now().UTC().Truncate(time.Second)

	sendEnvelope(ctx, t, agentConn, wire.TypeHeartbeat, telemetryHeartbeat(
		&wire.DiskTelemetry{
			Available:     true,
			DockerRootDir: "/var/lib/docker",
			TotalBytes:    500,
			UsedBytes:     420,
			Reclaimable: &wire.ReclaimableBytes{
				Images: 4, Containers: 3, Volumes: 2, BuildCache: 1,
			},
			CollectedAt: sampledAt,
		},
	))

	row := telemetryRow(ctx, t, queries, agentID, "the reading to be persisted")

	if !row.DiskAvailable {
		t.Error("disk_available = false, want the agent's own answer")
	}

	if row.DiskTotalBytes.Int64 != 500 || row.DiskUsedBytes.Int64 != 420 {
		t.Errorf("total/used = %d/%d, want 500/420",
			row.DiskTotalBytes.Int64, row.DiskUsedBytes.Int64)
	}

	if row.ReclaimableBytes.Int64 != 10 {
		t.Errorf("reclaimable = %d, want the sum of the four categories (10)",
			row.ReclaimableBytes.Int64)
	}

	if row.ImagesReclaimableBytes.Int64 != 4 || row.BuildCacheReclaimableBytes.Int64 != 1 {
		t.Errorf("per-category reclaimable = %+v, want the agent's own split", row)
	}

	// The sample's own time, not the heartbeat's: sampling has its own cadence, so the same reading
	// rides several heartbeats and a reader has to be able to tell how old it is.
	if row.CollectedAt != sampledAt.Format(time.RFC3339) {
		t.Errorf("collected_at = %q, want the time the sample was taken (%q)",
			row.CollectedAt, sampledAt.Format(time.RFC3339))
	}
}

// TestHeartbeat_UnavailableReadingIsStoredWithoutBytes: "the agent cannot see this host's data
// root" is a fact an operator needs told, and it is not the same as silence — so the row is
// written. What must not be written are the byte figures: 0 total renders as a disk of no size and
// 0 used as an empty one, and both are claims about a host nobody measured.
func TestHeartbeat_UnavailableReadingIsStoredWithoutBytes(t *testing.T) {
	t.Parallel()

	fixture := setupHubServer(t, hubServerOptions{})
	agentID, queries := fixture.agentID, fixture.queries

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	agentConn := connectTelemetryAgent(t, fixture, agentID)

	sendEnvelope(ctx, t, agentConn, wire.TypeHeartbeat, telemetryHeartbeat(
		&wire.DiskTelemetry{
			Available:     false,
			DockerRootDir: "/var/lib/docker",
			Reclaimable:   &wire.ReclaimableBytes{Images: 4},
			CollectedAt:   time.Now().UTC(),
		},
	))

	row := telemetryRow(ctx, t, queries, agentID,
		"the reading to be persisted, since an unavailable reading is still a reading")

	if row.DiskAvailable {
		t.Error("disk_available = true, want false")
	}

	if row.DiskTotalBytes.Valid || row.DiskUsedBytes.Valid {
		t.Errorf("total/used = %+v/%+v, want NULL when nothing was measured",
			row.DiskTotalBytes, row.DiskUsedBytes)
	}

	// The path is kept: "cannot see /var/lib/docker" tells an operator what to mount.
	if row.DockerRootDir != "/var/lib/docker" {
		t.Errorf("docker_root_dir = %q, want the path that could not be read", row.DockerRootDir)
	}

	// The engine could still answer, and its answer does not depend on the mount.
	if row.ImagesReclaimableBytes.Int64 != 4 {
		t.Errorf("images reclaimable = %d, want the engine's answer (4)",
			row.ImagesReclaimableBytes.Int64)
	}
}

// TestHeartbeat_UnansweredEngineLeavesReclaimableNull: zero says a prune would free nothing, NULL
// says the engine could not be asked. Storing the first for the second would tell an operator to
// stop looking at a host nobody measured.
func TestHeartbeat_UnansweredEngineLeavesReclaimableNull(t *testing.T) {
	t.Parallel()

	fixture := setupHubServer(t, hubServerOptions{})
	agentID, queries := fixture.agentID, fixture.queries

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	agentConn := connectTelemetryAgent(t, fixture, agentID)

	sendEnvelope(ctx, t, agentConn, wire.TypeHeartbeat, telemetryHeartbeat(
		&wire.DiskTelemetry{
			Available:     true,
			DockerRootDir: "/var/lib/docker",
			TotalBytes:    500,
			UsedBytes:     420,
			CollectedAt:   time.Now().UTC(),
		},
	))

	row := telemetryRow(ctx, t, queries, agentID,
		"the reading to be persisted, since the filesystem half of it succeeded")

	if row.ReclaimableBytes.Valid || row.ImagesReclaimableBytes.Valid ||
		row.ContainersReclaimableBytes.Valid || row.VolumesReclaimableBytes.Valid ||
		row.BuildCacheReclaimableBytes.Valid {
		t.Errorf("reclaimable columns = %+v, want all NULL when the engine did not answer", row)
	}

	if !row.DiskTotalBytes.Valid {
		t.Error("an unanswered engine must not discard the filesystem reading")
	}
}

// TestHeartbeat_ReportedPathAndTimeAreNotTakenOnTrust: both land in the database and then in an API
// response. A path is bounded and stripped, and a sample time that cannot be true is replaced with
// the arrival time -- the column exists so a consumer can tell how old a reading is, and a
// future-dated one would look permanently fresh.
func TestHeartbeat_ReportedPathAndTimeAreNotTakenOnTrust(t *testing.T) {
	t.Parallel()

	fixture := setupHubServer(t, hubServerOptions{})
	agentID, queries := fixture.agentID, fixture.queries

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	agentConn := connectTelemetryAgent(t, fixture, agentID)

	sentAt := time.Now().UTC()

	sendEnvelope(ctx, t, agentConn, wire.TypeHeartbeat, telemetryHeartbeat(
		&wire.DiskTelemetry{
			Available:     true,
			DockerRootDir: "/var/lib/\ndocker" + strings.Repeat("x", 4000),
			CollectedAt:   sentAt.Add(24 * time.Hour),
		},
	))

	row := telemetryRow(ctx, t, queries, agentID, "the reading to be persisted")

	if strings.ContainsAny(row.DockerRootDir, "\n\r\x00") {
		t.Errorf("docker_root_dir = %q, want control characters stripped", row.DockerRootDir)
	}

	if len(row.DockerRootDir) > 512 {
		t.Errorf("docker_root_dir is %d bytes, want it bounded", len(row.DockerRootDir))
	}

	stored, err := time.Parse(time.RFC3339, row.CollectedAt)
	if err != nil {
		t.Fatalf("parse collected_at %q: %v", row.CollectedAt, err)
	}

	if stored.After(sentAt.Add(time.Minute)) {
		t.Errorf("collected_at = %s, want a future-dated sample replaced with the arrival time",
			row.CollectedAt)
	}
}

// TestHeartbeat_NoReadingWritesNoRow: an agent that has not sampled, or was configured not to,
// reports nothing. Writing a zero row would turn "unknown" into a measured claim of an empty disk
// with nothing to reclaim.
func TestHeartbeat_NoReadingWritesNoRow(t *testing.T) {
	t.Parallel()

	fixture := setupHubServer(t, hubServerOptions{})
	agentID, queries := fixture.agentID, fixture.queries

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	agentConn := connectTelemetryAgent(t, fixture, agentID)

	sendEnvelope(ctx, t, agentConn, wire.TypeHeartbeat, telemetryHeartbeat(nil))

	rows, err := queries.ListAgentTelemetry(ctx)
	if err != nil {
		t.Fatalf("list agent telemetry: %v", err)
	}

	if len(rows) != 0 {
		t.Errorf("stored %d telemetry rows, want none for an agent that reported no reading",
			len(rows))
	}
}
