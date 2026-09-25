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
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/leinardi/runhold/internal/api/apitest"
	"github.com/leinardi/runhold/internal/api/networks"
	"github.com/leinardi/runhold/internal/api/resourceremove/resourceremovetest"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/db/dbtest"
	"github.com/leinardi/runhold/internal/dispatcher"
)

// TestNetworksRemove_IneligibleIsRefusedBeforeSafety: the allowlist answer comes first because it
// is about the kind of object, not its usage — offering to remove one of Docker's predefined
// networks would only produce a failed operation on the node.
func TestNetworksRemove_IneligibleIsRefusedBeforeSafety(t *testing.T) {
	queries := dbtest.Queries(t)
	seedNetwork(t, queries, "net-bridge", "bridge", "bridge", "local")

	disp := &apitest.RecordingDispatcher{}
	hdl := networks.New(
		queries,
		apitest.TestProjector(queries),
		disp,
		dispatcher.NewRouter(apitest.Presence{Authority: "agent-1"}),
		nil,
	)

	rec := removeNetwork(t, hdl, "net-bridge")

	apitest.RequireStatus(t, rec, http.StatusConflict)

	if code := errorCode(t, rec); code != "removal_unsupported" {
		t.Errorf("code = %q, want removal_unsupported", code)
	}

	if disp.Calls != 0 {
		t.Errorf("dispatched %d times; an unsupported removal must reach no agent", disp.Calls)
	}
}

// TestNetworksRemove_ProtectedLabelBlocks: runhold.prune.protect is a block on remove actions
// (labels.md), not advice — and it is checked before the consumer answer, because it is a decision
// the resource's owner already made regardless of who is currently using it.
func TestNetworksRemove_ProtectedLabelBlocks(t *testing.T) {
	queries := dbtest.Queries(t)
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

	disp := &apitest.RecordingDispatcher{}
	hdl := networks.New(
		queries,
		apitest.TestProjector(queries),
		disp,
		dispatcher.NewRouter(apitest.Presence{Authority: "agent-1"}),
		nil,
	)

	rec := removeNetwork(t, hdl, "net-protected")

	apitest.RequireStatus(t, rec, http.StatusConflict)

	if code := errorCode(t, rec); code != "protected" {
		t.Errorf("code = %q, want protected", code)
	}

	if disp.Calls != 0 {
		t.Errorf("dispatched %d times; a protected resource must reach no agent", disp.Calls)
	}
}

// TestNetworksRemove_SwarmScopeRefusesAnUnconfirmedClaimant: the leader claim an inspect accepts
// is not enough for a removal. Until the hub confirms it, a swarm-scope network is not removed on
// that manager's say-so.
func TestNetworksRemove_SwarmScopeRefusesAnUnconfirmedClaimant(t *testing.T) {
	queries := dbtest.Queries(t)
	seedNetwork(t, queries, "net-overlay", "app_overlay", "overlay", "swarm")

	// A config can only exist in a Swarm, so it establishes one for the consumer projection: the
	// removal must get past the safety gate for the routing to be what refuses it.
	err := queries.UpsertConfig(context.Background(), &db.UpsertConfigParams{
		ConfigID:    "cfg-swarm-evidence",
		AgentID:     sql.NullString{String: coveredAgent, Valid: true},
		Name:        "swarm-evidence",
		CollectedAt: apitest.Now(),
	})
	if err != nil {
		t.Fatalf("seed config: %v", err)
	}

	disp := &apitest.RecordingDispatcher{}
	hdl := networks.New(
		queries,
		resourceremovetest.SafeProjector(t, queries),
		disp,
		dispatcher.NewRouter(apitest.Presence{Claimant: coveredAgent}),
		nil,
	)

	rec := removeNetwork(t, hdl, "net-overlay")

	apitest.RequireStatus(t, rec, http.StatusBadGateway)

	if code := errorCode(t, rec); code != "no_manager" {
		t.Errorf("code = %q, want no_manager", code)
	}

	if disp.Calls != 0 {
		t.Errorf("dispatched %d times; an unconfirmed claim must remove nothing", disp.Calls)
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
	req = apitest.WithChiParam(req, "id", networkID)

	rec := httptest.NewRecorder()
	hdl.Remove(rec, req)

	return rec
}

func errorCode(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()

	return apitest.Decode[struct {
		Code string `json:"code"`
	}](t, rec).Code
}
