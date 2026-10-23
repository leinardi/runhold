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

package configs_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/leinardi/runhold/internal/api/apitest"
	"github.com/leinardi/runhold/internal/api/configs"
	"github.com/leinardi/runhold/internal/api/resourceremove/resourceremovetest"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/db/dbtest"
	"github.com/leinardi/runhold/internal/dispatcher"
	"github.com/leinardi/runhold/internal/transport/wire"
)

// An inspect is a read: it goes through the unaudited Call, never through Run, and leaves the
// append-only audit log exactly as it was. It goes to the leader claimant without waiting for the
// claim to be confirmed — the presence here has a claimant and no confirmed holder.
func TestConfigsInspect_GoesThroughCallUnaudited(t *testing.T) {
	queries := dbtest.Queries(t)
	apitest.SeedAgent(t, queries, &db.InsertAgentParams{AgentID: resourceremovetest.AgentID})
	seedConfig(t, queries, "cfg-1", sql.NullString{})

	disp := &apitest.RecordingDispatcher{}
	hdl := configs.New(
		queries,
		apitest.TestProjector(queries),
		disp,
		dispatcher.NewRouter(apitest.Presence{Claimant: resourceremovetest.AgentID}),
		nil,
	)

	req := httptest.NewRequestWithContext(
		context.Background(),
		http.MethodGet,
		"/api/configs/cfg-1/inspect",
		http.NoBody,
	)
	req = apitest.WithChiParam(req, "id", "cfg-1")

	rec := httptest.NewRecorder()
	hdl.Inspect(rec, req)

	apitest.RequireStatus(t, rec, http.StatusOK)

	if disp.Reads != 1 || disp.Calls != 0 {
		t.Errorf("reads = %d, mutations = %d; want the inspect to go through Call alone",
			disp.Reads, disp.Calls)
	}

	if disp.LastRead.Action != wire.ActionInspectConfig || disp.LastRead.TargetID != "cfg-1" {
		t.Errorf("read = %+v, want %s on cfg-1", disp.LastRead, wire.ActionInspectConfig)
	}

	apitest.RequireNoAuditRows(t, queries)
}

// An agent older than the one that redacts a config at the source still sends Spec.Data. The
// controller redacts it again, so which agent answered never decides whether the payload leaves.
func TestConfigsInspect_RedactsThePayloadAnOlderAgentSends(t *testing.T) {
	queries := dbtest.Queries(t)
	apitest.SeedAgent(t, queries, &db.InsertAgentParams{AgentID: resourceremovetest.AgentID})
	seedConfig(t, queries, "cfg-1", sql.NullString{})

	disp := &apitest.RecordingDispatcher{
		ReadOutput: []byte(
			`{"ID":"cfg-1","Spec":{"Name":"app.conf","Data":"cGFzc3dvcmQ9aHVudGVyMg=="}}`,
		),
	}
	hdl := configs.New(
		queries,
		apitest.TestProjector(queries),
		disp,
		dispatcher.NewRouter(apitest.Presence{Claimant: resourceremovetest.AgentID}),
		nil,
	)

	req := httptest.NewRequestWithContext(
		context.Background(),
		http.MethodGet,
		"/api/configs/cfg-1/inspect",
		http.NoBody,
	)
	req = apitest.WithChiParam(req, "id", "cfg-1")

	rec := httptest.NewRecorder()
	hdl.Inspect(rec, req)

	apitest.RequireStatus(t, rec, http.StatusOK)

	// Docker's own field names, decoded generically rather than re-declared in camelCase.
	var doc map[string]any

	err := json.Unmarshal(rec.Body.Bytes(), &doc)
	if err != nil {
		t.Fatalf("decode inspect: %v", err)
	}

	spec, _ := doc["Spec"].(map[string]any)

	if spec["Data"] != "[redacted]" {
		t.Errorf("Spec.Data = %v, want the payload redacted", spec["Data"])
	}

	if spec["Name"] != "app.conf" {
		t.Errorf("Spec.Name = %v, want the metadata kept", spec["Name"])
	}
}
