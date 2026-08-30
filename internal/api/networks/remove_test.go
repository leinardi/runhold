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
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/leinardi/runhold/internal/api/networks"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/dispatcher"
	"github.com/leinardi/runhold/internal/dispatchroute"
	"github.com/leinardi/runhold/internal/transport/wire"
)

// recordingDispatcher counts dispatches so a test can prove a refused removal reached no agent.
type recordingDispatcher struct {
	calls int
	last  dispatcher.Options
}

func (d *recordingDispatcher) Run(
	_ context.Context,
	opts *dispatcher.Options,
) (wire.ActionResultPayload, error) {
	d.calls++
	d.last = *opts

	return wire.ActionResultPayload{Status: wire.ActionStatusSuccess}, nil
}

// onlineAgents reports every agent as connected, with one of them holding cluster authority.
type onlineAgents struct{ authority string }

func (onlineAgents) CurrentSessionID(agentID string) (string, bool) {
	return "session-" + agentID, true
}

func (o onlineAgents) ClusterAuthorityAgentID() (string, bool) {
	return o.authority, o.authority != ""
}

// TestNetworksRemove_UnknownSafetyIsRefused is the case the whole server-side re-validation exists
// for. The default test projector has no session evidence, so every resource answers `unknown` —
// and `unknown` is not a weaker `safe`: it means Runhold cannot see what is using the network.
// Nothing may be dispatched on that basis, however confidently the client asked.
func TestNetworksRemove_UnknownSafetyIsRefused(t *testing.T) {
	queries := openTestDB(t)
	seedNetwork(t, queries, "net-1", "audit-net", "bridge", "local")

	disp := &recordingDispatcher{}
	hdl := networks.New(
		queries,
		testProjector(queries),
		disp,
		dispatchroute.New(onlineAgents{authority: "agent-1"}),
		nil,
	)

	rec := removeNetwork(t, hdl, "net-1")

	if rec.Code != http.StatusConflict {
		t.Fatalf("status = %d, want %d (%s)", rec.Code, http.StatusConflict, rec.Body.String())
	}

	if code := errorCode(t, rec); code != "safety_unknown" {
		t.Errorf("code = %q, want safety_unknown", code)
	}

	if disp.calls != 0 {
		t.Errorf("dispatched %d times; a refused removal must reach no agent", disp.calls)
	}
}

// TestNetworksRemove_IneligibleIsRefusedBeforeSafety: the allowlist answer comes first because it
// is about the kind of object, not its usage — offering to remove one of Docker's predefined
// networks would only produce a failed operation on the node.
func TestNetworksRemove_IneligibleIsRefusedBeforeSafety(t *testing.T) {
	queries := openTestDB(t)
	seedNetwork(t, queries, "net-bridge", "bridge", "bridge", "local")

	disp := &recordingDispatcher{}
	hdl := networks.New(
		queries,
		testProjector(queries),
		disp,
		dispatchroute.New(onlineAgents{authority: "agent-1"}),
		nil,
	)

	rec := removeNetwork(t, hdl, "net-bridge")

	if rec.Code != http.StatusConflict {
		t.Fatalf("status = %d, want %d (%s)", rec.Code, http.StatusConflict, rec.Body.String())
	}

	if code := errorCode(t, rec); code != "removal_unsupported" {
		t.Errorf("code = %q, want removal_unsupported", code)
	}

	if disp.calls != 0 {
		t.Errorf("dispatched %d times; an unsupported removal must reach no agent", disp.calls)
	}
}

// TestNetworksRemove_ProtectedLabelBlocks: runhold.prune.protect is a block on remove actions
// (labels.md), not advice — and it is checked before the consumer answer, because it is a decision
// the resource's owner already made regardless of who is currently using it.
func TestNetworksRemove_ProtectedLabelBlocks(t *testing.T) {
	queries := openTestDB(t)
	seedNetwork(t, queries, "net-protected", "protected-net", "bridge", "local")

	err := queries.UpsertNetwork(context.Background(), &db.UpsertNetworkParams{
		NetworkID: "net-protected",
		AgentID:   sql.NullString{String: "agent-1", Valid: true},
		Name:      "protected-net",
		Driver:    "bridge",
		Scope:     "local",
		Labels: sql.NullString{
			String: "{\"runhold.prune.protect\":\"true\"}",
			Valid:  true,
		},
		CollectedAt: time.Now().UTC().Format(time.RFC3339),
	})
	if err != nil {
		t.Fatalf("label network: %v", err)
	}

	disp := &recordingDispatcher{}
	hdl := networks.New(
		queries,
		testProjector(queries),
		disp,
		dispatchroute.New(onlineAgents{authority: "agent-1"}),
		nil,
	)

	rec := removeNetwork(t, hdl, "net-protected")

	if rec.Code != http.StatusConflict {
		t.Fatalf("status = %d, want %d (%s)", rec.Code, http.StatusConflict, rec.Body.String())
	}

	if code := errorCode(t, rec); code != "protected" {
		t.Errorf("code = %q, want protected", code)
	}

	if disp.calls != 0 {
		t.Errorf("dispatched %d times; a protected resource must reach no agent", disp.calls)
	}
}

func TestNetworksRemove_NotFound(t *testing.T) {
	queries := openTestDB(t)

	hdl := networks.New(
		queries,
		testProjector(queries),
		&recordingDispatcher{},
		dispatchroute.New(onlineAgents{authority: "agent-1"}),
		nil,
	)

	rec := removeNetwork(t, hdl, "no-such-network")

	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusNotFound)
	}
}

func removeNetwork(
	t *testing.T,
	hdl *networks.Handler,
	networkID string,
) *httptest.ResponseRecorder {
	t.Helper()

	req := httptest.NewRequestWithContext(
		context.Background(),
		http.MethodDelete,
		"/api/networks/"+networkID,
		http.NoBody,
	)
	req = withChi(req, "id", networkID)

	rec := httptest.NewRecorder()
	hdl.Remove(rec, req)

	return rec
}

func errorCode(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()

	var body struct {
		Code string `json:"code"`
	}

	if json.Unmarshal(rec.Body.Bytes(), &body) != nil {
		t.Fatalf("decode error body: %s", rec.Body.String())
	}

	return body.Code
}
