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
	"sync"
	"testing"
	"time"

	"github.com/leinardi/runhold/internal/api/networks"
	"github.com/leinardi/runhold/internal/audit"
	"github.com/leinardi/runhold/internal/consumers"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/dispatchroute"
)

// errAuditStoreUnavailable stands in for any reason the audit write fails.
var errAuditStoreUnavailable = errors.New("audit store unavailable")

// recordingAuditor captures the events a handler records itself. The action's own audit event is
// written by the dispatcher, which these tests replace with a stub.
type recordingAuditor struct {
	mu       sync.Mutex
	events   []audit.Event
	failWith error
}

func (a *recordingAuditor) Record(_ context.Context, evt *audit.Event) error {
	a.mu.Lock()
	defer a.mu.Unlock()

	if a.failWith != nil {
		return a.failWith
	}

	a.events = append(a.events, *evt)

	return nil
}

func (a *recordingAuditor) recorded() []audit.Event {
	a.mu.Lock()
	defer a.mu.Unlock()

	return append([]audit.Event(nil), a.events...)
}

// TestNetworksRemove_OverrideIsAudited is the whole reason overriding the protect label is allowed
// at all: labels.md permits an admin to drop the label for a manual action *and* requires the
// override to leave a prune.protect_override event behind. An override nobody can see afterwards
// is indistinguishable from not honoring the label.
func TestNetworksRemove_OverrideIsAudited(t *testing.T) {
	queries := openTestDB(t)
	seedProtectedNetwork(t, queries, "net-override")

	auditor := &recordingAuditor{}
	disp := &recordingDispatcher{}
	hdl := networks.New(
		queries,
		safeProjector(t, queries),
		disp,
		dispatchroute.New(onlineAgents{authority: coveredAgent}),
		auditor,
	)

	rec := removeNetworkWithOverride(t, hdl, "net-override")

	if rec.Code != http.StatusAccepted {
		t.Fatalf("status = %d, want %d (%s)", rec.Code, http.StatusAccepted, rec.Body.String())
	}

	if disp.calls != 1 {
		t.Fatalf("dispatched %d times, want 1", disp.calls)
	}

	events := auditor.recorded()
	if len(events) != 1 {
		t.Fatalf("recorded %d events, want exactly one prune.protect_override", len(events))
	}

	if events[0].Action != "prune.protect_override" {
		t.Errorf("action = %q, want prune.protect_override", events[0].Action)
	}

	if events[0].TargetID != "net-override" {
		t.Errorf("targetId = %q, want net-override", events[0].TargetID)
	}
}

// TestNetworksRemove_RefusedOverrideRecordsNothing: an override is only an override once the
// removal it authorizes goes ahead. A request that carried the header and was then refused for
// unknown safety overrode nothing, and a success-marked event for it would be the wrong answer to
// "was a protected network ever removed under override?" — the more so because `unknown` is the
// default whenever inventory coverage is incomplete, making refusal the common case.
func TestNetworksRemove_RefusedOverrideRecordsNothing(t *testing.T) {
	queries := openTestDB(t)
	seedProtectedNetwork(t, queries, "net-refused")

	auditor := &recordingAuditor{}
	disp := &recordingDispatcher{}
	hdl := networks.New(
		queries,
		testProjector(queries), // no session evidence, so every answer is unknown
		disp,
		dispatchroute.New(onlineAgents{authority: "agent-1"}),
		auditor,
	)

	rec := removeNetworkWithOverride(t, hdl, "net-refused")

	if code := errorCode(t, rec); code != "safety_unknown" {
		t.Fatalf(
			"code = %q, want safety_unknown — the override must not bypass the safety gate",
			code,
		)
	}

	if events := auditor.recorded(); len(events) != 0 {
		t.Errorf("recorded %d events for a refused removal, want none", len(events))
	}

	if disp.calls != 0 {
		t.Errorf("dispatched %d times, want 0", disp.calls)
	}
}

// TestNetworksRemove_UnrecordableOverrideRefusesRemoval: the override is permitted because it is
// recorded. If the record cannot be written, the permission does not hold — the same fail-closed
// rule the action lifecycle applies to an intent it cannot insert.
func TestNetworksRemove_UnrecordableOverrideRefusesRemoval(t *testing.T) {
	queries := openTestDB(t)
	seedProtectedNetwork(t, queries, "net-unrecordable")

	auditor := &recordingAuditor{failWith: errAuditStoreUnavailable}
	disp := &recordingDispatcher{}
	hdl := networks.New(
		queries,
		safeProjector(t, queries),
		disp,
		dispatchroute.New(onlineAgents{authority: coveredAgent}),
		auditor,
	)

	rec := removeNetworkWithOverride(t, hdl, "net-unrecordable")

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want %d (%s)",
			rec.Code, http.StatusInternalServerError, rec.Body.String())
	}

	if disp.calls != 0 {
		t.Errorf("dispatched %d times; an unrecordable override must remove nothing", disp.calls)
	}
}

// TestNetworksRemove_NoOverrideRecordsNothing: the event marks a decision an operator made. A
// removal that never touched the label must not produce one.
func TestNetworksRemove_NoOverrideRecordsNothing(t *testing.T) {
	queries := openTestDB(t)
	seedNetwork(t, queries, "net-plain", "plain-net", "bridge", "local")

	auditor := &recordingAuditor{}
	hdl := networks.New(
		queries,
		safeProjector(t, queries),
		&recordingDispatcher{},
		dispatchroute.New(onlineAgents{authority: coveredAgent}),
		auditor,
	)

	removeNetwork(t, hdl, "net-plain")

	if events := auditor.recorded(); len(events) != 0 {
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
	req = withChi(req, "id", networkID)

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

// safeProjector answers "safe": the coverage rows it seeds are what the completeness model needs,
// recorded explicitly so a test about the override is not silently testing the safety gate.
func safeProjector(t *testing.T, queries *db.Queries) *consumers.Projector {
	t.Helper()

	ctx := context.Background()
	now := time.Now().UTC().Format(time.RFC3339)

	err := queries.UpdateAgentStatus(ctx, db.UpdateAgentStatusParams{
		AgentID: coveredAgent,
		Status:  "online",
	})
	if err != nil {
		t.Fatalf("mark agent online: %v", err)
	}

	for _, kind := range []string{"container", "service", "network", "volume", "config", "secret"} {
		covErr := queries.UpsertInventoryCoverage(ctx, &db.UpsertInventoryCoverageParams{
			AgentID:     coveredAgent,
			Kind:        kind,
			SessionID:   coveredSession,
			Generation:  1,
			Complete:    true,
			CollectedAt: now,
		})
		if covErr != nil {
			t.Fatalf("seed coverage for %s: %v", kind, covErr)
		}
	}

	return consumers.New(queries, coveredSessions{}, time.Minute, time.Hour)
}

// coveredSessions matches the seeded coverage rows: the agent's live session is the one that
// recorded them, and it holds confirmed cluster authority.
type coveredSessions struct{}

func (coveredSessions) CurrentSessionID(string) (string, bool) { return coveredSession, true }

func (coveredSessions) ClusterAuthorityAgentID() (string, bool) { return coveredAgent, true }

const (
	// coveredAgent is the agent seedNetwork attaches every fixture network to.
	coveredAgent   = "agent-1"
	coveredSession = "session-covered"
)
