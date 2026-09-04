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

	"github.com/leinardi/runhold/internal/db"
)

// TestSetAgentDisplayNameIfEmpty covers both directions of the guard the hub relies on: the name is
// written when there is none, and left alone once there is one. Only the pair says anything -- a
// query that never matched a row would satisfy the second case on its own.
func TestSetAgentDisplayNameIfEmpty(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name    string
		seeded  string
		fromHub string
		want    string
	}{
		{
			name:    "fills an agent nobody has named",
			seeded:  "",
			fromHub: "castor",
			want:    "castor",
		},
		{
			// The console's name is the operator's answer to what this host is called, and a hello
			// from a renamed machine must not take it back -- there is no endpoint to restore it.
			name:    "leaves a name the console already had",
			seeded:  "castor",
			fromHub: "castor-renamed",
			want:    "castor",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			queries := migratedDB(t)
			ctx := context.Background()

			err := queries.InsertAgent(ctx, &db.InsertAgentParams{
				AgentID:       "agent-1",
				TokenHash:     "hash",
				Hostname:      "castor",
				DisplayName:   tc.seeded,
				OS:            "linux",
				Arch:          "amd64",
				EngineVersion: "27.4.0",
				SwarmRole:     "worker",
			})
			if err != nil {
				t.Fatalf("insert agent: %v", err)
			}

			err = queries.SetAgentDisplayNameIfEmpty(ctx, "agent-1", tc.fromHub)
			if err != nil {
				t.Fatalf("set display name: %v", err)
			}

			agent, err := queries.GetAgentByID(ctx, "agent-1")
			if err != nil {
				t.Fatalf("get agent: %v", err)
			}

			if agent.DisplayName != tc.want {
				t.Errorf("display_name = %q, want %q", agent.DisplayName, tc.want)
			}
		})
	}
}
