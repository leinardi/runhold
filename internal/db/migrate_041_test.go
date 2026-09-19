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

// TestMigrate_041_ResolvesDuplicateHostnamesThenMakesThemUnique seeds the state the unique index
// cannot be created over — one hostname enrolled three times — and checks the migration keeps the
// most recently seen row as it was, revokes and renames the others without deleting anything, and
// that the index then refuses a new duplicate.
func TestMigrate_041_ResolvesDuplicateHostnamesThenMakesThemUnique(t *testing.T) {
	database := openTestDB(t)
	ctx := context.Background()

	provider, err := goose.NewProvider(goose.DialectSQLite3, database, migrations.FS)
	if err != nil {
		t.Fatalf("create goose provider: %v", err)
	}

	_, err = provider.UpTo(ctx, 40)
	if err != nil {
		t.Fatalf("migrate to v40: %v", err)
	}

	seed := []struct {
		agentID, hostname, enrolledAt string
		lastSeenAt                    any
	}{
		{"agent-old", "castor", "2026-01-01T00:00:00Z", "2026-01-05T00:00:00Z"},
		{
			"agent-new",
			"castor",
			"2026-01-02T00:00:00Z",
			"2026-01-09T00:00:00Z",
		}, // most recently seen
		{
			"agent-never",
			"castor",
			"2026-01-10T00:00:00Z",
			nil,
		}, // never seen: ranks last
		{"agent-solo", "pollux", "2026-01-01T00:00:00Z", nil},
	}

	for _, row := range seed {
		_, err = database.ExecContext(ctx,
			`INSERT INTO agents (agent_id, token_hash, hostname, os, arch, engine_version,
			                     swarm_role, status, enrolled_at, last_seen_at)
			 VALUES (?, 'hash', ?, 'linux', 'amd64', '27.4.0', 'worker', 'offline', ?, ?)`,
			row.agentID, row.hostname, row.enrolledAt, row.lastSeenAt,
		)
		if err != nil {
			t.Fatalf("seed %s: %v", row.agentID, err)
		}
	}

	_, err = provider.UpTo(ctx, 41)
	if err != nil {
		t.Fatalf("migrate to v41: %v", err)
	}

	want := map[string]struct {
		hostname  string
		revoked   bool
		tokenHash string
	}{
		"agent-new":   {"castor", false, "hash"},
		"agent-old":   {"castor~revoked-agent-old", true, "!revoked"},
		"agent-never": {"castor~revoked-agent-never", true, "!revoked"},
		"agent-solo":  {"pollux", false, "hash"},
	}

	for agentID, expected := range want {
		var (
			hostname, tokenHash string
			revokedAt           *string
		)

		err = database.QueryRowContext(ctx,
			"SELECT hostname, token_hash, revoked_at FROM agents WHERE agent_id = ?", agentID,
		).Scan(&hostname, &tokenHash, &revokedAt)
		if err != nil {
			t.Fatalf("read %s after v41 (a row must never be deleted): %v", agentID, err)
		}

		if hostname != expected.hostname || tokenHash != expected.tokenHash ||
			(revokedAt != nil) != expected.revoked {
			t.Errorf("%s = (%q, %q, revoked %v), want (%q, %q, revoked %v)",
				agentID, hostname, tokenHash, revokedAt != nil,
				expected.hostname, expected.tokenHash, expected.revoked)
		}
	}

	_, err = database.ExecContext(ctx,
		`INSERT INTO agents (agent_id, token_hash, hostname, os, arch, engine_version,
		                     swarm_role, status, enrolled_at)
		 VALUES ('agent-dup', 'hash', 'castor', 'linux', 'amd64', '27.4.0', 'worker', 'offline',
		         '2026-02-01T00:00:00Z')`)
	if err == nil {
		t.Error("inserting a second castor succeeded, want the unique index to refuse it")
	}

	_, err = provider.Down(ctx)
	if err != nil {
		t.Fatalf("roll back v41: %v", err)
	}

	var count int

	err = database.QueryRowContext(ctx,
		"SELECT COUNT(*) FROM pragma_table_info('agents') WHERE name = 'revoked_at'",
	).Scan(&count)
	if err != nil {
		t.Fatalf("inspect agents columns after rollback: %v", err)
	}

	if count != 0 {
		t.Errorf("revoked_at column count after rollback = %d, want 0", count)
	}

	err = database.QueryRowContext(ctx, "SELECT COUNT(*) FROM agents").Scan(&count)
	if err != nil {
		t.Fatalf("count agents after rollback: %v", err)
	}

	if count != len(seed) {
		t.Errorf("agents after rollback = %d, want %d", count, len(seed))
	}
}
