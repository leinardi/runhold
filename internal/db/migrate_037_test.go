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
	"testing"

	"github.com/pressly/goose/v3"

	"github.com/leinardi/runhold/internal/db/migrations"
)

// TestMigrate_037_BackfillsDisplayNameFromHostname: an agent enrolled before this migration has no
// operator-chosen name, and the host's own name is the one the console has been showing for it all
// along — so an existing installation must come up naming its agents exactly as it did before,
// rather than with a column full of blanks.
func TestMigrate_037_BackfillsDisplayNameFromHostname(t *testing.T) {
	database := openTestDB(t)
	ctx := context.Background()

	provider, err := goose.NewProvider(goose.DialectSQLite3, database, migrations.FS)
	if err != nil {
		t.Fatalf("create goose provider: %v", err)
	}

	_, err = provider.UpTo(ctx, 36)
	if err != nil {
		t.Fatalf("migrate to v36: %v", err)
	}

	_, err = database.ExecContext(ctx,
		`INSERT INTO agents (agent_id, token_hash, hostname, os, arch, engine_version,
		                     swarm_role, status, enrolled_at)
		 VALUES (?, 'hash', ?, 'linux', 'amd64', '27.4.0', 'worker', 'online', ?)`,
		"agent-1", "castor", "2026-01-01T00:00:00Z",
	)
	if err != nil {
		t.Fatalf("seed pre-037 agent: %v", err)
	}

	_, err = provider.UpTo(ctx, 37)
	if err != nil {
		t.Fatalf("migrate to v37: %v", err)
	}

	var displayName string

	err = database.QueryRowContext(ctx,
		"SELECT display_name FROM agents WHERE agent_id = ?", "agent-1",
	).Scan(&displayName)
	if err != nil {
		t.Fatalf("read display_name after v37: %v", err)
	}

	if displayName != "castor" {
		t.Errorf("display_name = %q, want the hostname %q", displayName, "castor")
	}

	// Empty is how the column spells "nobody has named this one" — one absent value, not a NULL and
	// an empty string both meaning the same thing.
	_, err = database.ExecContext(ctx,
		`INSERT INTO agents (agent_id, token_hash, hostname, os, arch, engine_version,
		                     swarm_role, status, enrolled_at)
		 VALUES (?, 'hash', ?, 'linux', 'amd64', '27.4.0', 'worker', 'offline', ?)`,
		"agent-2", "pollux", "2026-01-02T00:00:00Z",
	)
	if err != nil {
		t.Fatalf("insert post-037 agent: %v", err)
	}

	err = database.QueryRowContext(ctx,
		"SELECT display_name FROM agents WHERE agent_id = ?", "agent-2",
	).Scan(&displayName)
	if err != nil {
		t.Fatalf("read default display_name: %v", err)
	}

	if displayName != "" {
		t.Errorf("default display_name = %q, want empty", displayName)
	}

	_, err = provider.Down(ctx)
	if err != nil {
		t.Fatalf("roll back v37: %v", err)
	}

	// Down removes the column and leaves the agents it was added to: a rollback must cost the name,
	// never the agent.
	var count int

	err = database.QueryRowContext(ctx,
		"SELECT COUNT(*) FROM pragma_table_info('agents') WHERE name = 'display_name'",
	).Scan(&count)
	if err != nil {
		t.Fatalf("inspect agents columns after rollback: %v", err)
	}

	if count != 0 {
		t.Errorf("display_name column count after rollback = %d, want 0", count)
	}

	err = database.QueryRowContext(ctx, "SELECT COUNT(*) FROM agents").Scan(&count)
	if err != nil {
		t.Fatalf("count agents after rollback: %v", err)
	}

	if count != 2 {
		t.Errorf("agents after rollback = %d, want 2", count)
	}
}
