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

package networks_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/leinardi/runhold/internal/api/apitest"
	"github.com/leinardi/runhold/internal/api/networks"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/db/dbtest"
	"github.com/leinardi/runhold/internal/dispatcher"
	"github.com/leinardi/runhold/internal/transport/wire"
)

// answeringDispatcher answers a read with a document, and counts mutations apart so a test can
// prove an inspect never took the audited path.
type answeringDispatcher struct {
	calls int
	last  dispatcher.CallOptions
	runs  int
}

func (d *answeringDispatcher) Run(
	_ context.Context,
	_ *dispatcher.Options,
) (wire.ActionResultPayload, error) {
	d.runs++

	return wire.ActionResultPayload{Status: wire.ActionStatusSuccess}, nil
}

func (d *answeringDispatcher) Call(
	_ context.Context,
	opts *dispatcher.CallOptions,
) (wire.ActionResultPayload, error) {
	d.calls++
	d.last = *opts

	return wire.ActionResultPayload{
		Status:    wire.ActionStatusSuccess,
		OutputRef: &wire.OutputRef{Inline: []byte(`{"Name":"audit-net"}`)},
	}, nil
}

func inspectNetwork(
	t *testing.T,
	hdl *networks.Handler,
	networkID string,
) *httptest.ResponseRecorder {
	t.Helper()

	req := httptest.NewRequestWithContext(
		context.Background(),
		http.MethodGet,
		"/api/networks/"+networkID+"/inspect",
		http.NoBody,
	)
	req = apitest.WithChiParam(req, "id", networkID)

	rec := httptest.NewRecorder()
	hdl.Inspect(rec, req)

	return rec
}

// inspectHandler routes over a cluster whose manager claims leadership without confirmation yet —
// the minutes after a start. An inspect is a read, so that claim is enough.
func inspectHandler(queries *db.Queries, disp *answeringDispatcher) *networks.Handler {
	return networks.New(
		queries,
		apitest.TestProjector(queries),
		disp,
		dispatcher.NewRouter(apitest.Presence{Claimant: "manager-1"}),
		nil,
	)
}

// An inspect is a read: it hands back what the daemon said through the unaudited Call, so it takes
// no lease and writes no audit row.
func TestNetworksInspect_ReturnsTheDaemonDocumentUnaudited(t *testing.T) {
	queries := dbtest.Queries(t)
	seedNetwork(t, queries, "net-1", "audit-net", "bridge", "local")

	disp := &answeringDispatcher{}
	rec := inspectNetwork(t, inspectHandler(queries, disp), "net-1")

	apitest.RequireStatus(t, rec, http.StatusOK)

	if rec.Body.String() != `{"Name":"audit-net"}` {
		t.Errorf("body = %s, want the daemon document unchanged", rec.Body.String())
	}

	if disp.calls != 1 || disp.runs != 0 {
		t.Errorf("reads = %d, mutations = %d; want the inspect to go through Call alone",
			disp.calls, disp.runs)
	}

	apitest.RequireNoAuditRows(t, queries)

	if disp.last.Action != wire.ActionInspectNetwork {
		t.Errorf("action = %q, want %q", disp.last.Action, wire.ActionInspectNetwork)
	}
}

// Routing follows scope, not the row's agent_id: every node reports the same overlay network, so
// that column names whoever collected last. A swarm-scope network goes to the leader claimant even
// though nobody holds confirmed authority.
func TestNetworksInspect_RoutesByScope(t *testing.T) {
	cases := []struct {
		name      string
		networkID string
		scope     string
		wantAgent string
	}{
		{"local scope goes to the owning node", "net-local", "local", "agent-1"},
		{"swarm scope goes to the leader claimant", "net-overlay", "swarm", "manager-1"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			queries := dbtest.Queries(t)
			seedNetwork(t, queries, tc.networkID, tc.networkID, "bridge", tc.scope)

			disp := &answeringDispatcher{}
			rec := inspectNetwork(t, inspectHandler(queries, disp), tc.networkID)

			apitest.RequireStatus(t, rec, http.StatusOK)

			if disp.last.AgentID != tc.wantAgent {
				t.Errorf("agent = %q, want %q", disp.last.AgentID, tc.wantAgent)
			}
		})
	}
}

func TestNetworksInspect_UnknownNetworkIs404(t *testing.T) {
	queries := dbtest.Queries(t)

	disp := &answeringDispatcher{}
	rec := inspectNetwork(t, inspectHandler(queries, disp), "missing")

	apitest.RequireStatus(t, rec, http.StatusNotFound)

	if disp.calls != 0 {
		t.Errorf("dispatched %d times for a network that does not exist", disp.calls)
	}
}

// With no connected agent claiming Swarm leadership, a swarm-scope network has no manager to ask.
func TestNetworksInspect_SwarmScopeWithoutManager(t *testing.T) {
	queries := dbtest.Queries(t)
	seedNetwork(t, queries, "net-overlay", "net-overlay", "overlay", "swarm")

	disp := &answeringDispatcher{}
	hdl := networks.New(
		queries,
		apitest.TestProjector(queries),
		disp,
		dispatcher.NewRouter(apitest.NoSessions{}),
		nil,
	)

	rec := inspectNetwork(t, hdl, "net-overlay")

	apitest.RequireStatus(t, rec, http.StatusBadGateway)

	if code := errorCode(t, rec); code != "no_manager" {
		t.Errorf("code = %q, want no_manager", code)
	}

	if disp.calls != 0 {
		t.Errorf("dispatched %d times with no manager to ask", disp.calls)
	}
}
