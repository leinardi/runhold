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
	"strings"
	"testing"
	"time"

	"github.com/leinardi/runhold/internal/api/configs"
	"github.com/leinardi/runhold/internal/consumers"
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

// presence describes who is connected and whether anyone holds confirmed cluster authority.
type presence struct{ authority string }

func (presence) CurrentSessionID(
	agentID string,
) (string, bool) {
	return "session-" + agentID, true
}

func (p presence) ClusterAuthorityAgentID() (string, bool) {
	return p.authority, p.authority != ""
}

// TestConfigsRemove_UnknownSafetyIsRefused: the test projector has no session evidence, so the
// answer is `unknown` — which is not a weaker `safe`. A config a service might still be
// referencing must not be removed because Runhold could not see the references.
func TestConfigsRemove_UnknownSafetyIsRefused(t *testing.T) {
	queries := openTestDB(t)
	seedConfig(t, queries, "cfg-1", "config-one")

	disp := &recordingDispatcher{}
	hdl := configs.New(
		queries,
		testProjector(queries),
		disp,
		dispatchroute.New(presence{authority: "agent-1"}),
		nil,
	)

	rec := removeConfig(t, hdl, "cfg-1")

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

// TestConfigsRemove_WithoutAConfirmedManagerIsRefused: configs live in the Raft store, so the
// removal needs a manager Runhold has actually confirmed. Without one it is refused rather than
// aimed at whichever agent happens to be connected — the answer is 502, since nothing is wrong
// with the request itself.
func TestConfigsRemove_WithoutAConfirmedManagerIsRefused(t *testing.T) {
	queries := openTestDB(t)
	seedConfig(t, queries, "cfg-1", "config-one")

	disp := &recordingDispatcher{}
	hdl := configs.New(
		queries,
		safeProjector(t, queries),
		disp,
		dispatchroute.New(presence{}),
		nil,
	)

	rec := removeConfig(t, hdl, "cfg-1")

	if rec.Code != http.StatusBadGateway {
		t.Fatalf("status = %d, want %d (%s)", rec.Code, http.StatusBadGateway, rec.Body.String())
	}

	if code := errorCode(t, rec); code != "no_manager" {
		t.Errorf("code = %q, want no_manager", code)
	}

	if disp.calls != 0 {
		t.Errorf("dispatched %d times; an unroutable removal must reach no agent", disp.calls)
	}
}

func TestConfigsRemove_NotFound(t *testing.T) {
	queries := openTestDB(t)

	hdl := configs.New(
		queries,
		testProjector(queries),
		&recordingDispatcher{},
		dispatchroute.New(presence{authority: "agent-1"}),
		nil,
	)

	rec := removeConfig(t, hdl, "no-such-config")

	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusNotFound)
	}
}

func removeConfig(t *testing.T, hdl *configs.Handler, id string) *httptest.ResponseRecorder {
	t.Helper()

	req := httptest.NewRequestWithContext(
		context.Background(),
		http.MethodDelete,
		"/api/configs/"+id,
		http.NoBody,
	)
	req = withChi(req, "id", id)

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

// seedConfig inserts one config owned by agentOne, with the agent row its foreign key needs.
func seedConfig(t *testing.T, queries *db.Queries, id, name string) {
	t.Helper()

	ctx := context.Background()
	now := time.Now().UTC()

	const tokenHash = "$2a$04$QXUmndpEvb66N5iMyaLwveLDXo0FBbJGwkxyT9xZONtDfvxOZnNM."

	err := queries.InsertAgent(ctx, &db.InsertAgentParams{
		AgentID:       agentOne,
		TokenHash:     tokenHash,
		Hostname:      "manager-host",
		OS:            "linux",
		Arch:          "amd64",
		EngineVersion: "27.0.0",
		SwarmRole:     "manager",
		EnrolledAt:    now,
	})
	if err != nil && !strings.Contains(err.Error(), "UNIQUE") {
		t.Fatalf("insert agent: %v", err)
	}

	// Agents are inserted offline; coverage from a non-online agent is never usable, so the
	// safe-projector case below would otherwise be testing the safety gate rather than routing.
	err = queries.UpdateAgentStatus(ctx, db.UpdateAgentStatusParams{
		AgentID: agentOne,
		Status:  "online",
	})
	if err != nil {
		t.Fatalf("mark agent online: %v", err)
	}

	err = queries.UpsertConfig(ctx, &db.UpsertConfigParams{
		ConfigID:    id,
		AgentID:     sql.NullString{String: agentOne, Valid: true},
		Name:        name,
		CollectedAt: now.Format(time.RFC3339),
	})
	if err != nil {
		t.Fatalf("seed config: %v", err)
	}
}

// safeProjector answers "safe" for the seeded config: the coverage rows below are what the
// completeness model requires, and they are recorded here explicitly so a test about routing is
// not silently testing the safety gate instead.
func safeProjector(t *testing.T, queries *db.Queries) *consumers.Projector {
	t.Helper()

	ctx := context.Background()
	now := time.Now().UTC().Format(time.RFC3339)

	for _, kind := range []string{"container", "service", "network", "volume", "config", "secret"} {
		err := queries.UpsertInventoryCoverage(ctx, &db.UpsertInventoryCoverageParams{
			AgentID:     agentOne,
			Kind:        kind,
			SessionID:   coveredSession,
			Generation:  1,
			Complete:    true,
			CollectedAt: now,
		})
		if err != nil {
			t.Fatalf("seed coverage for %s: %v", kind, err)
		}
	}

	return consumers.New(queries, coveredSessions{}, time.Minute, time.Hour)
}

// coveredSessions matches the seeded coverage rows: the agent's live session is the one that
// recorded them, and it holds confirmed cluster authority — the two facts the coverage algorithm
// deliberately does not persist.
type coveredSessions struct{}

func (coveredSessions) CurrentSessionID(string) (string, bool) { return coveredSession, true }

func (coveredSessions) ClusterAuthorityAgentID() (string, bool) { return agentOne, true }

const (
	agentOne       = "agent-1"
	coveredSession = "session-covered"
)
