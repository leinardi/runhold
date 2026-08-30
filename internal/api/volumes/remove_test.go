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
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/leinardi/runhold/internal/api/volumes"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/dispatcher"
	"github.com/leinardi/runhold/internal/dispatchroute"
	"github.com/leinardi/runhold/internal/transport/wire"
)

// recordingDispatcher counts dispatches so a test can prove a refused removal reached no agent.
type recordingDispatcher struct {
	calls int
}

func (d *recordingDispatcher) Run(
	_ context.Context,
	_ *dispatcher.Options,
) (wire.ActionResultPayload, error) {
	d.calls++

	return wire.ActionResultPayload{Status: wire.ActionStatusSuccess}, nil
}

type onlineAgents struct{}

func (onlineAgents) CurrentSessionID(agentID string) (string, bool) {
	return "session-" + agentID, true
}

func (onlineAgents) ClusterAuthorityAgentID() (string, bool) { return "agent-1", true }

// TestVolumesRemove_RequiresAgentID: a volume name is not an identity. The same name routinely
// exists on several nodes holding entirely different data, so a removal that does not say which
// node it means is rejected rather than resolved to whichever row matches first — guessing would
// destroy the wrong machine's data.
func TestVolumesRemove_RequiresAgentID(t *testing.T) {
	queries := openTestDB(t)
	seedVolume(t, queries, "vol-1")

	disp := &recordingDispatcher{}
	hdl := volumes.New(
		queries,
		testProjector(queries),
		disp,
		dispatchroute.New(onlineAgents{}),
		nil,
	)

	rec := removeVolume(t, hdl, "vol-1", "")

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d (%s)", rec.Code, http.StatusBadRequest, rec.Body.String())
	}

	if disp.calls != 0 {
		t.Errorf("dispatched %d times; an unqualified volume name must reach no agent", disp.calls)
	}
}

// TestVolumesRemove_UnknownSafetyIsRefused: the test projector has no session evidence, so the
// answer is `unknown` — never a basis for deleting someone's data.
func TestVolumesRemove_UnknownSafetyIsRefused(t *testing.T) {
	queries := openTestDB(t)
	seedVolume(t, queries, "vol-1")

	disp := &recordingDispatcher{}
	hdl := volumes.New(
		queries,
		testProjector(queries),
		disp,
		dispatchroute.New(onlineAgents{}),
		nil,
	)

	rec := removeVolume(t, hdl, "vol-1", "agent-1")

	if rec.Code != http.StatusConflict {
		t.Fatalf("status = %d, want %d (%s)", rec.Code, http.StatusConflict, rec.Body.String())
	}

	var body struct {
		Code string `json:"code"`
	}

	if json.Unmarshal(rec.Body.Bytes(), &body) != nil {
		t.Fatalf("decode error body: %s", rec.Body.String())
	}

	if body.Code != "safety_unknown" {
		t.Errorf("code = %q, want safety_unknown", body.Code)
	}

	if disp.calls != 0 {
		t.Errorf("dispatched %d times; a refused removal must reach no agent", disp.calls)
	}
}

// TestVolumesRemove_WrongAgentIsNotFound: asking for the right name on the wrong node is a miss,
// not a fallback to the volume that does exist somewhere else.
func TestVolumesRemove_WrongAgentIsNotFound(t *testing.T) {
	queries := openTestDB(t)
	seedVolume(t, queries, "vol-1")

	hdl := volumes.New(
		queries,
		testProjector(queries),
		&recordingDispatcher{},
		dispatchroute.New(onlineAgents{}),
		nil,
	)

	rec := removeVolume(t, hdl, "vol-1", "agent-2")

	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want %d (%s)", rec.Code, http.StatusNotFound, rec.Body.String())
	}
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
	req = withChi(req, "name", volumeName)

	rec := httptest.NewRecorder()
	hdl.Remove(rec, req)

	return rec
}

// seedVolume inserts one volume owned by coveredAgent, with the agent row its foreign key needs.
// The owner is fixed: every fixture in this package belongs to the same node, and a volume's
// identity being (name, node) is exercised by asking for the wrong node, not by seeding two.
func seedVolume(t *testing.T, queries *db.Queries, volumeName string) {
	t.Helper()

	agentID := coveredAgent

	// volumes.agent_id is a foreign key, so the owning agent must exist first.
	const tokenHash = "$2a$04$QXUmndpEvb66N5iMyaLwveLDXo0FBbJGwkxyT9xZONtDfvxOZnNM."

	now := time.Now().UTC()

	err := queries.InsertAgent(context.Background(), &db.InsertAgentParams{
		AgentID:       agentID,
		TokenHash:     tokenHash,
		Hostname:      agentID + "-host",
		OS:            "linux",
		Arch:          "amd64",
		EngineVersion: "27.0.0",
		SwarmRole:     "manager",
		EnrolledAt:    now,
	})
	if err != nil {
		t.Fatalf("insert agent: %v", err)
	}

	err = queries.UpsertVolume(context.Background(), &db.UpsertVolumeParams{
		VolumeName:  volumeName,
		AgentID:     sql.NullString{String: agentID, Valid: true},
		Driver:      "local",
		Scope:       "local",
		CollectedAt: now.Format(time.RFC3339),
	})
	if err != nil {
		t.Fatalf("seed volume: %v", err)
	}
}
