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

package secrets_test

import (
	"context"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/leinardi/runhold/internal/api/apitest"
	"github.com/leinardi/runhold/internal/api/resourceremove/resourceremovetest"
	"github.com/leinardi/runhold/internal/api/secrets"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/db/dbtest"
	"github.com/leinardi/runhold/internal/dispatcher"
	"github.com/leinardi/runhold/internal/transport/wire"
)

// An inspect is a read: it goes through the unaudited Call, never through Run, and leaves the
// append-only audit log exactly as it was. It goes to the leader claimant without waiting for the
// claim to be confirmed — the presence here has a claimant and no confirmed holder.
func TestSecretsInspect_GoesThroughCallUnaudited(t *testing.T) {
	queries := dbtest.Queries(t)
	apitest.SeedAgent(t, queries, &db.InsertAgentParams{AgentID: resourceremovetest.AgentID})
	seedSecret(t, queries, "sec-1", sql.NullString{})

	disp := &apitest.RecordingDispatcher{}
	hdl := secrets.New(
		queries,
		apitest.TestProjector(queries),
		disp,
		dispatcher.NewRouter(apitest.Presence{Claimant: resourceremovetest.AgentID}),
		nil,
	)

	req := httptest.NewRequestWithContext(
		context.Background(),
		http.MethodGet,
		"/api/secrets/sec-1/inspect",
		http.NoBody,
	)
	req = apitest.WithChiParam(req, "id", "sec-1")

	rec := httptest.NewRecorder()
	hdl.Inspect(rec, req)

	apitest.RequireStatus(t, rec, http.StatusOK)

	if disp.Reads != 1 || disp.Calls != 0 {
		t.Errorf("reads = %d, mutations = %d; want the inspect to go through Call alone",
			disp.Reads, disp.Calls)
	}

	if disp.LastRead.Action != wire.ActionInspectSecret || disp.LastRead.TargetID != "sec-1" {
		t.Errorf("read = %+v, want %s on sec-1", disp.LastRead, wire.ActionInspectSecret)
	}

	apitest.RequireNoAuditRows(t, queries)
}
