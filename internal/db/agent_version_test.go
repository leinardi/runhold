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

// TestAgentVersionReachesEveryReadPath: agents are read by three hand-kept paths — the list join,
// the by-ID read and the by-hostname read — each with its own column list. A version written but
// missed by one of them would show a build in Settings and none where the same agent is looked up
// another way.
func TestAgentVersionReachesEveryReadPath(t *testing.T) {
	t.Parallel()

	queries := migratedDB(t)
	ctx := context.Background()

	err := queries.InsertAgent(ctx, &db.InsertAgentParams{
		AgentID:       "agent-1",
		TokenHash:     "hash",
		Hostname:      "castor",
		DisplayName:   "castor",
		OS:            "linux",
		Arch:          "amd64",
		EngineVersion: "27.4.0",
		SwarmRole:     "worker",
	})
	if err != nil {
		t.Fatalf("insert agent: %v", err)
	}

	err = queries.SetAgentVersion(ctx, "agent-1", "v0.9.0")
	if err != nil {
		t.Fatalf("set agent version: %v", err)
	}

	byID, err := queries.GetAgentByID(ctx, "agent-1")
	if err != nil {
		t.Fatalf("get agent by id: %v", err)
	}

	byHostname, err := queries.GetAgentByHostname(ctx, "castor")
	if err != nil {
		t.Fatalf("get agent by hostname: %v", err)
	}

	listed, err := queries.ListAgents(ctx)
	if err != nil {
		t.Fatalf("list agents: %v", err)
	}

	if len(listed) != 1 {
		t.Fatalf("listed %d agents, want 1", len(listed))
	}

	for name, got := range map[string]string{
		"GetAgentByID":       byID.AgentVersion,
		"GetAgentByHostname": byHostname.AgentVersion,
		"ListAgents":         listed[0].AgentVersion,
	} {
		if got != "v0.9.0" {
			t.Errorf("%s version = %q, want v0.9.0", name, got)
		}
	}

	// An empty version clears the stored one: a build that no longer says what it is must not keep
	// the version an earlier build reported.
	err = queries.SetAgentVersion(ctx, "agent-1", "")
	if err != nil {
		t.Fatalf("clear agent version: %v", err)
	}

	byID, err = queries.GetAgentByID(ctx, "agent-1")
	if err != nil {
		t.Fatalf("get agent by id after clearing: %v", err)
	}

	if byID.AgentVersion != "" {
		t.Errorf("version after an empty report = %q, want empty", byID.AgentVersion)
	}
}
