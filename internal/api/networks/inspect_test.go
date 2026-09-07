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

	"github.com/leinardi/runhold/internal/api/networks"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/dispatcher"
	"github.com/leinardi/runhold/internal/dispatchroute"
	"github.com/leinardi/runhold/internal/transport/wire"
)

// answeringDispatcher returns a document, which recordingDispatcher deliberately does not: an
// inspect that comes back empty is a failure, so a test about routing needs a dispatcher that
// actually answers.
type answeringDispatcher struct {
	calls int
	last  dispatcher.Options
}

func (d *answeringDispatcher) Run(
	_ context.Context,
	opts *dispatcher.Options,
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
	req = withChi(req, networkID)

	rec := httptest.NewRecorder()
	hdl.Inspect(rec, req)

	return rec
}

func inspectHandler(queries *db.Queries, disp *answeringDispatcher) *networks.Handler {
	return networks.New(
		queries,
		testProjector(queries),
		disp,
		dispatchroute.New(onlineAgents{authority: "manager-1"}),
		nil,
	)
}

// An inspect is a read: it hands back what the daemon said, and it must not take the lease that a
// mutation on the same target would wait on.
func TestNetworksInspect_ReturnsTheDaemonDocumentWithoutALease(t *testing.T) {
	queries := openTestDB(t)
	seedNetwork(t, queries, "net-1", "audit-net", "bridge", "local")

	disp := &answeringDispatcher{}
	rec := inspectNetwork(t, inspectHandler(queries, disp), "net-1")

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (%s)", rec.Code, rec.Body.String())
	}

	if rec.Body.String() != `{"Name":"audit-net"}` {
		t.Errorf("body = %s, want the daemon document unchanged", rec.Body.String())
	}

	if !disp.last.ReadOnly {
		t.Error("inspect took a target lease; a read must not block the mutations behind it")
	}

	if disp.last.Action != wire.ActionInspectNetwork {
		t.Errorf("action = %q, want %q", disp.last.Action, wire.ActionInspectNetwork)
	}
}

// Routing follows scope, not the row's agent_id: every node reports the same overlay network, so
// that column names whoever collected last.
func TestNetworksInspect_RoutesByScope(t *testing.T) {
	cases := []struct {
		name      string
		networkID string
		scope     string
		wantAgent string
	}{
		{"local scope goes to the owning node", "net-local", "local", "agent-1"},
		{"swarm scope goes to a confirmed manager", "net-overlay", "swarm", "manager-1"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			queries := openTestDB(t)
			seedNetwork(t, queries, tc.networkID, tc.networkID, "bridge", tc.scope)

			disp := &answeringDispatcher{}
			rec := inspectNetwork(t, inspectHandler(queries, disp), tc.networkID)

			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200 (%s)", rec.Code, rec.Body.String())
			}

			if disp.last.AgentID != tc.wantAgent {
				t.Errorf("agent = %q, want %q", disp.last.AgentID, tc.wantAgent)
			}
		})
	}
}

func TestNetworksInspect_UnknownNetworkIs404(t *testing.T) {
	queries := openTestDB(t)

	disp := &answeringDispatcher{}
	rec := inspectNetwork(t, inspectHandler(queries, disp), "missing")

	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404 (%s)", rec.Code, rec.Body.String())
	}

	if disp.calls != 0 {
		t.Errorf("dispatched %d times for a network that does not exist", disp.calls)
	}
}
