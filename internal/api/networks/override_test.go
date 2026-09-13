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
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/leinardi/runhold/internal/api/apitest"
	"github.com/leinardi/runhold/internal/api/networks"
	"github.com/leinardi/runhold/internal/api/resourceremove/resourceremovetest"
	"github.com/leinardi/runhold/internal/audit/audittest"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/db/dbtest"
	"github.com/leinardi/runhold/internal/dispatcher"
)

// coveredAgent is the agent seedNetwork attaches every fixture network to.
const coveredAgent = resourceremovetest.AgentID

// errAuditStoreUnavailable stands in for any reason the audit write fails.
var errAuditStoreUnavailable = errors.New("audit store unavailable")

// TestNetworksRemove_RefusedOverrideRecordsNothing: an override is only an override once the
// removal it authorizes goes ahead. A request that carried the header and was then refused for
// unknown safety overrode nothing, and a success-marked event for it would be the wrong answer to
// "was a protected network ever removed under override?" — the more so because `unknown` is the
// default whenever inventory coverage is incomplete, making refusal the common case.
func TestNetworksRemove_RefusedOverrideRecordsNothing(t *testing.T) {
	queries := dbtest.Queries(t)
	seedProtectedNetwork(t, queries, "net-refused")

	auditor := &audittest.Recorder{}
	disp := &apitest.RecordingDispatcher{}
	hdl := networks.New(
		queries,
		apitest.TestProjector(queries), // no session evidence, so every answer is unknown
		disp,
		dispatcher.NewRouter(apitest.Presence{Authority: "agent-1"}),
		auditor,
	)

	rec := removeNetworkWithOverride(t, hdl, "net-refused")

	if code := errorCode(t, rec); code != "safety_unknown" {
		t.Fatalf(
			"code = %q, want safety_unknown — the override must not bypass the safety gate",
			code,
		)
	}

	if events := auditor.Events(); len(events) != 0 {
		t.Errorf("recorded %d events for a refused removal, want none", len(events))
	}

	if disp.Calls != 0 {
		t.Errorf("dispatched %d times, want 0", disp.Calls)
	}
}

// TestNetworksRemove_UnrecordableOverrideRefusesRemoval: the override is permitted because it is
// recorded. If the record cannot be written, the permission does not hold — the same fail-closed
// rule the action lifecycle applies to an intent it cannot insert.
func TestNetworksRemove_UnrecordableOverrideRefusesRemoval(t *testing.T) {
	queries := dbtest.Queries(t)
	seedProtectedNetwork(t, queries, "net-unrecordable")

	auditor := &audittest.Recorder{FailWith: errAuditStoreUnavailable}
	disp := &apitest.RecordingDispatcher{}
	hdl := networks.New(
		queries,
		resourceremovetest.SafeProjector(t, queries),
		disp,
		dispatcher.NewRouter(apitest.Presence{Authority: coveredAgent}),
		auditor,
	)

	rec := removeNetworkWithOverride(t, hdl, "net-unrecordable")

	apitest.RequireStatus(t, rec, http.StatusInternalServerError)

	if disp.Calls != 0 {
		t.Errorf("dispatched %d times; an unrecordable override must remove nothing", disp.Calls)
	}
}

// TestNetworksRemove_NoOverrideRecordsNothing: the event marks a decision an operator made. A
// removal that never touched the label must not produce one.
func TestNetworksRemove_NoOverrideRecordsNothing(t *testing.T) {
	queries := dbtest.Queries(t)
	seedNetwork(t, queries, "net-plain", "plain-net", "bridge", "local")

	auditor := &audittest.Recorder{}
	hdl := networks.New(
		queries,
		resourceremovetest.SafeProjector(t, queries),
		&apitest.RecordingDispatcher{},
		dispatcher.NewRouter(apitest.Presence{Authority: coveredAgent}),
		auditor,
	)

	removeNetwork(t, hdl, "net-plain")

	if events := auditor.Events(); len(events) != 0 {
		t.Errorf("recorded %d events, want none: nothing was overridden", len(events))
	}
}

func removeNetworkWithOverride(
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
	req.Header.Set("X-Runhold-Override", "true")
	req = apitest.WithChiParam(req, "id", networkID)

	rec := httptest.NewRecorder()
	hdl.Remove(rec, req)

	return rec
}

func seedProtectedNetwork(t *testing.T, queries *db.Queries, networkID string) {
	t.Helper()

	seedNetwork(t, queries, networkID, "protected-net", "bridge", "local")

	err := queries.UpsertNetwork(context.Background(), &db.UpsertNetworkParams{
		NetworkID: networkID,
		AgentID:   sql.NullString{String: coveredAgent, Valid: true},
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
}
