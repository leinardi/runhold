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
	"testing"

	"github.com/pressly/goose/v3"

	"github.com/leinardi/runhold/internal/db/migrations"
)

// TestMigrate_038_ExistingContainersHaveNoRestartTimestamp: restart_count_changed_at is added
// without a backfill on purpose. Stamping existing rows with their collected_at would date every
// container's last restart to the moment of the upgrade, so a cluster that has been quiet for weeks
// would come up reporting that everything restarted just now — which is exactly the signal the
// column exists to make trustworthy.
func TestMigrate_038_ExistingContainersHaveNoRestartTimestamp(t *testing.T) {
	database := openTestDB(t)
	ctx := context.Background()

	provider, err := goose.NewProvider(goose.DialectSQLite3, database, migrations.FS)
	if err != nil {
		t.Fatalf("create goose provider: %v", err)
	}

	_, err = provider.UpTo(ctx, 37)
	if err != nil {
		t.Fatalf("migrate to v37: %v", err)
	}

	_, err = database.ExecContext(ctx,
		`INSERT INTO containers (container_id, name, image_ref, status, restart_count, collected_at)
		 VALUES (?, ?, ?, ?, ?, ?)`,
		"ctr-1", "api", "api:1", "running", 7, "2026-01-01T00:00:00Z",
	)
	if err != nil {
		t.Fatalf("seed pre-038 container: %v", err)
	}

	_, err = provider.UpTo(ctx, 38)
	if err != nil {
		t.Fatalf("migrate to v38: %v", err)
	}

	var changedAt sql.NullString

	err = database.QueryRowContext(ctx,
		"SELECT restart_count_changed_at FROM containers WHERE container_id = ?", "ctr-1",
	).Scan(&changedAt)
	if err != nil {
		t.Fatalf("read restart_count_changed_at: %v", err)
	}

	if changedAt.Valid {
		t.Errorf("restart_count_changed_at = %q, want NULL for a row that predates the column",
			changedAt.String)
	}

	// The row survives the rollback; only the column goes.
	_, err = provider.Down(ctx)
	if err != nil {
		t.Fatalf("roll back v38: %v", err)
	}

	var count int

	err = database.QueryRowContext(
		ctx,
		"SELECT COUNT(*) FROM pragma_table_info('containers') WHERE name = 'restart_count_changed_at'",
	).Scan(&count)
	if err != nil {
		t.Fatalf("inspect containers columns after rollback: %v", err)
	}

	if count != 0 {
		t.Errorf("restart_count_changed_at column count after rollback = %d, want 0", count)
	}

	err = database.QueryRowContext(ctx,
		"SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = 'agent_telemetry'",
	).Scan(&count)
	if err != nil {
		t.Fatalf("inspect agent_telemetry after rollback: %v", err)
	}

	if count != 0 {
		t.Errorf("agent_telemetry tables after rollback = %d, want 0", count)
	}

	err = database.QueryRowContext(ctx, "SELECT COUNT(*) FROM containers").Scan(&count)
	if err != nil {
		t.Fatalf("count containers after rollback: %v", err)
	}

	if count != 1 {
		t.Errorf("containers after rollback = %d, want 1", count)
	}
}

// TestMigrate_038_TelemetryFollowsItsAgent: a revoked agent's last disk reading is not a current
// fact about anything. Without the cascade it would outlive the agent and keep being counted by
// whatever reads this table.
func TestMigrate_038_TelemetryFollowsItsAgent(t *testing.T) {
	database := openTestDB(t)
	ctx := context.Background()

	provider, err := goose.NewProvider(goose.DialectSQLite3, database, migrations.FS)
	if err != nil {
		t.Fatalf("create goose provider: %v", err)
	}

	_, err = provider.Up(ctx)
	if err != nil {
		t.Fatalf("migrate: %v", err)
	}

	// SQLite enforces foreign keys per connection, and db.Open turns them on; this provider path
	// opens the same handle, but assert rather than assume — the cascade is the whole point.
	var foreignKeys int

	err = database.QueryRowContext(ctx, "PRAGMA foreign_keys").Scan(&foreignKeys)
	if err != nil {
		t.Fatalf("read foreign_keys pragma: %v", err)
	}

	if foreignKeys != 1 {
		t.Fatalf("foreign_keys pragma = %d, want 1", foreignKeys)
	}

	_, err = database.ExecContext(ctx,
		`INSERT INTO agents (agent_id, token_hash, hostname, os, arch, engine_version,
		                     swarm_role, status, enrolled_at)
		 VALUES (?, 'hash', 'castor', 'linux', 'amd64', '27.4.0', 'worker', 'online', ?)`,
		"agent-1", "2026-01-01T00:00:00Z",
	)
	if err != nil {
		t.Fatalf("seed agent: %v", err)
	}

	_, err = database.ExecContext(ctx,
		`INSERT INTO agent_telemetry (agent_id, disk_available, docker_root_dir, collected_at)
		 VALUES (?, 1, '/var/lib/docker', ?)`,
		"agent-1", "2026-01-01T00:00:00Z",
	)
	if err != nil {
		t.Fatalf("seed telemetry: %v", err)
	}

	_, err = database.ExecContext(ctx, "DELETE FROM agents WHERE agent_id = ?", "agent-1")
	if err != nil {
		t.Fatalf("delete agent: %v", err)
	}

	var count int

	err = database.QueryRowContext(ctx, "SELECT COUNT(*) FROM agent_telemetry").Scan(&count)
	if err != nil {
		t.Fatalf("count telemetry after agent removal: %v", err)
	}

	if count != 0 {
		t.Errorf("telemetry rows after the agent was removed = %d, want 0", count)
	}

	// Telemetry for an agent that does not exist is refused rather than orphaned on arrival.
	_, err = database.ExecContext(ctx,
		`INSERT INTO agent_telemetry (agent_id, disk_available, docker_root_dir, collected_at)
		 VALUES ('agent-unknown', 1, '/var/lib/docker', ?)`,
		"2026-01-01T00:00:00Z",
	)
	if err == nil {
		t.Error("telemetry for an unknown agent was accepted, want a foreign-key violation")
	}
}
