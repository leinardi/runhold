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
	"time"

	"github.com/leinardi/runhold/internal/api/apitest"
	"github.com/leinardi/runhold/internal/api/resourceremove/resourceremovetest"
	"github.com/leinardi/runhold/internal/api/volumes"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/db/dbtest"
	"github.com/leinardi/runhold/internal/dispatcher"
)

// coveredAgent is the agent every fixture volume in this package belongs to.
const coveredAgent = resourceremovetest.AgentID

// TestVolumesRemove_RequiresAgentID: a volume name is not an identity. The same name routinely
// exists on several nodes holding entirely different data, so a removal that does not say which
// node it means is rejected rather than resolved to whichever row matches first — guessing would
// destroy the wrong machine's data.
func TestVolumesRemove_RequiresAgentID(t *testing.T) {
	queries := dbtest.Queries(t)
	seedVolume(t, queries, "vol-1", sql.NullString{})

	disp := &apitest.RecordingDispatcher{}
	hdl := volumes.New(
		queries,
		apitest.TestProjector(queries),
		disp,
		dispatcher.NewRouter(apitest.Presence{Authority: "agent-1"}),
		nil,
	)

	rec := removeVolume(t, hdl, "vol-1", "")

	apitest.RequireStatus(t, rec, http.StatusBadRequest)

	if disp.Calls != 0 {
		t.Errorf("dispatched %d times; an unqualified volume name must reach no agent", disp.Calls)
	}
}

// TestVolumesRemove_WrongAgentIsNotFound: asking for the right name on the wrong node is a miss,
// not a fallback to the volume that does exist somewhere else.
func TestVolumesRemove_WrongAgentIsNotFound(t *testing.T) {
	queries := dbtest.Queries(t)
	seedVolume(t, queries, "vol-1", sql.NullString{})

	hdl := volumes.New(
		queries,
		apitest.TestProjector(queries),
		&apitest.RecordingDispatcher{},
		dispatcher.NewRouter(apitest.Presence{Authority: "agent-1"}),
		nil,
	)

	rec := removeVolume(t, hdl, "vol-1", "agent-2")

	apitest.RequireStatus(t, rec, http.StatusNotFound)
}

func removeVolume(
	t *testing.T,
	hdl *volumes.Handler,
	volumeName, agentID string,
) *httptest.ResponseRecorder {
	t.Helper()

	url := "/api/volumes/" + volumeName
	if agentID != "" {
		url += "?agentId=" + agentID
	}

	req := httptest.NewRequestWithContext(context.Background(), http.MethodDelete, url, http.NoBody)
	req = apitest.WithChiParam(req, "name", volumeName)

	rec := httptest.NewRecorder()
	hdl.Remove(rec, req)

	return rec
}

// seedVolume inserts one volume owned by coveredAgent, with the agent row its foreign key needs.
// The owner is fixed: every fixture in this package belongs to the same node, and a volume's
// identity being (name, node) is exercised by asking for the wrong node, not by seeding two. The
// conformance suite seeds its own agent row first, which SeedAgent treats as the same agent.
func seedVolume(tb testing.TB, queries *db.Queries, volumeName string, labels sql.NullString) {
	tb.Helper()

	agentID := coveredAgent
	now := time.Now().UTC()

	// volumes.agent_id is a foreign key, so the owning agent must exist first.
	apitest.SeedAgent(tb, queries, &db.InsertAgentParams{
		AgentID:    agentID,
		SwarmRole:  "manager",
		EnrolledAt: now,
	})

	err := queries.UpsertVolume(context.Background(), &db.UpsertVolumeParams{
		VolumeName:  volumeName,
		AgentID:     sql.NullString{String: agentID, Valid: true},
		Driver:      "local",
		Scope:       "local",
		Labels:      labels,
		CollectedAt: now.Format(time.RFC3339),
	})
	if err != nil {
		tb.Fatalf("seed volume: %v", err)
	}
}
