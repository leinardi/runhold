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

package volumes_test

import (
	"context"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/leinardi/runhold/internal/api/apitest"
	"github.com/leinardi/runhold/internal/api/volumes"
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
		OutputRef: &wire.OutputRef{Inline: []byte(`{"Name":"vol-1"}`)},
	}, nil
}

func inspectVolume(
	t *testing.T,
	hdl *volumes.Handler,
	volumeName, agentID string,
) *httptest.ResponseRecorder {
	t.Helper()

	url := "/api/volumes/" + volumeName + "/inspect"
	if agentID != "" {
		url += "?agentId=" + agentID
	}

	req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, url, http.NoBody)
	req = apitest.WithChiParam(req, "name", volumeName)

	rec := httptest.NewRecorder()
	hdl.Inspect(rec, req)

	return rec
}

func inspectHandler(queries *db.Queries, disp *answeringDispatcher) *volumes.Handler {
	return volumes.New(
		queries,
		apitest.TestProjector(queries),
		disp,
		dispatcher.NewRouter(apitest.Presence{Authority: "agent-1"}),
		nil,
	)
}

// A volume name is not an identity, on a read as much as on a removal: the same name routinely
// exists on several nodes holding entirely different data, and answering with whichever row
// matched first would describe another machine's volume under this one's name.
func TestVolumesInspect_RequiresAgentID(t *testing.T) {
	queries := dbtest.Queries(t)
	seedVolume(t, queries, "vol-1", sql.NullString{})

	disp := &answeringDispatcher{}
	rec := inspectVolume(t, inspectHandler(queries, disp), "vol-1", "")

	apitest.RequireStatus(t, rec, http.StatusBadRequest)

	if disp.calls != 0 {
		t.Errorf("dispatched %d times; an unqualified volume name must reach no agent", disp.calls)
	}
}

// A read goes through the unaudited Call: it takes no lease and writes no audit row.
func TestVolumesInspect_ReturnsTheDaemonDocumentUnaudited(t *testing.T) {
	queries := dbtest.Queries(t)
	seedVolume(t, queries, "vol-1", sql.NullString{})

	disp := &answeringDispatcher{}
	rec := inspectVolume(t, inspectHandler(queries, disp), "vol-1", coveredAgent)

	apitest.RequireStatus(t, rec, http.StatusOK)

	if rec.Body.String() != `{"Name":"vol-1"}` {
		t.Errorf("body = %s, want the daemon document unchanged", rec.Body.String())
	}

	if disp.calls != 1 || disp.runs != 0 {
		t.Errorf("reads = %d, mutations = %d; want the inspect to go through Call alone",
			disp.calls, disp.runs)
	}

	apitest.RequireNoAuditRows(t, queries)

	// The bare name reaches the agent; the node is chosen by routing, which is which agent is asked.
	if disp.last.TargetID != "vol-1" {
		t.Errorf("target = %q, want the bare volume name on the wire", disp.last.TargetID)
	}

	if disp.last.AgentID != coveredAgent {
		t.Errorf("agent = %q, want the volume's own node %q", disp.last.AgentID, coveredAgent)
	}
}

func TestVolumesInspect_WrongAgentIsNotFound(t *testing.T) {
	queries := dbtest.Queries(t)
	seedVolume(t, queries, "vol-1", sql.NullString{})

	disp := &answeringDispatcher{}
	rec := inspectVolume(t, inspectHandler(queries, disp), "vol-1", "agent-2")

	apitest.RequireStatus(t, rec, http.StatusNotFound)

	if disp.calls != 0 {
		t.Errorf("dispatched %d times for a volume that does not exist on that node", disp.calls)
	}
}
