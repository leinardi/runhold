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

package agents_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/leinardi/runhold/internal/api/agents"
	"github.com/leinardi/runhold/internal/api/apitest"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/db/dbtest"
)

// TestListReportsTheAgentBuild: the version is the build the agent reported, and an agent that did
// not report one answers null rather than an empty string that would read as a version.
func TestListReportsTheAgentBuild(t *testing.T) {
	t.Parallel()

	queries := dbtest.Queries(t)
	apitest.SeedAgent(
		t,
		queries,
		&db.InsertAgentParams{AgentID: "agent-versioned", Hostname: "castor"},
	)
	apitest.SeedAgent(
		t,
		queries,
		&db.InsertAgentParams{AgentID: "agent-silent", Hostname: "pollux"},
	)

	err := queries.SetAgentVersion(context.Background(), "agent-versioned", "v0.9.0")
	if err != nil {
		t.Fatalf("set agent version: %v", err)
	}

	req := httptest.NewRequestWithContext(
		context.Background(),
		http.MethodGet,
		"/api/agents",
		http.NoBody,
	)
	rec := httptest.NewRecorder()
	agents.New(queries, "", allowAll{}).List(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}

	body := apitest.Decode[[]struct {
		AgentID string  `json:"agentId"`
		Version *string `json:"version"`
	}](t, rec)

	versions := map[string]*string{}
	for _, agent := range body {
		versions[agent.AgentID] = agent.Version
	}

	if got := versions["agent-versioned"]; got == nil || *got != "v0.9.0" {
		t.Errorf("reported version = %v, want v0.9.0", got)
	}

	if got, listed := versions["agent-silent"]; !listed || got != nil {
		t.Errorf("an agent that reported no build answered %v, want null", got)
	}
}
