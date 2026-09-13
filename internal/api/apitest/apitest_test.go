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

package apitest_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/assert"

	"github.com/leinardi/runhold/internal/api/apitest"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/db/dbtest"
)

func TestWithChiParam_Chains(t *testing.T) {
	t.Parallel()

	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", http.NoBody)
	req = apitest.WithChiParam(req, "id", "one")
	req = apitest.WithChiParam(req, "name", "two")

	assert.Equal(t, "one", chi.URLParam(req, "id"))
	assert.Equal(t, "two", chi.URLParam(req, "name"))
}

func TestSeedBuilders_FillDefaultsAndKeepOverrides(t *testing.T) {
	t.Parallel()

	queries := dbtest.Queries(t)
	ctx := t.Context()

	agent := &db.InsertAgentParams{AgentID: "agent-9", SwarmRole: "manager"}
	apitest.SeedAgent(t, queries, agent)
	apitest.SeedAgent(t, queries, agent)
	apitest.SetAgentStatus(t, queries, "agent-9", "online")

	assert.Empty(t, agent.Hostname, "the caller's overrides are not modified")

	gotAgent, err := queries.GetAgentByID(ctx, "agent-9")
	if err != nil {
		t.Fatalf("get agent: %v", err)
	}

	assert.Equal(t, "agent-9-host", gotAgent.Hostname)
	assert.Equal(t, "manager", gotAgent.SwarmRole)
	assert.Equal(t, "online", gotAgent.Status)

	apitest.SeedNode(t, queries, &db.UpsertNodeParams{NodeID: "node-1"})
	apitest.SeedService(
		t,
		queries,
		&db.UpsertServiceParams{ServiceID: "svc-1", ImageRef: "nginx:1"},
	)
	apitest.SeedContainer(
		t,
		queries,
		&db.UpsertContainerParams{ContainerID: "ctr-1", Status: "running"},
	)

	node, err := queries.GetNodeByID(ctx, "node-1")
	if err != nil {
		t.Fatalf("get node: %v", err)
	}

	assert.Equal(t, "node-1", node.Hostname)

	svc, err := queries.GetServiceByID(ctx, "svc-1")
	if err != nil {
		t.Fatalf("get service: %v", err)
	}

	assert.Equal(t, "replicated", svc.Mode)

	ctr, err := queries.GetContainerByID(ctx, "ctr-1")
	if err != nil {
		t.Fatalf("get container: %v", err)
	}

	assert.Equal(t, "ctr-1", ctr.Name)
}
