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
	"sync"
	"testing"
	"time"

	"github.com/leinardi/runhold/internal/api/volumes"
	"github.com/leinardi/runhold/internal/audit"
	"github.com/leinardi/runhold/internal/consumers"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/dispatchroute"
)

const (
	coveredAgent   = "agent-1"
	coveredSession = "session-covered"
)

// recordingAuditor captures the events the handler records itself.
type recordingAuditor struct {
	mu     sync.Mutex
	events []audit.Event
}

func (a *recordingAuditor) Record(_ context.Context, evt *audit.Event) error {
	a.mu.Lock()
	defer a.mu.Unlock()

	a.events = append(a.events, *evt)

	return nil
}

func (a *recordingAuditor) recorded() []audit.Event {
	a.mu.Lock()
	defer a.mu.Unlock()

	return append([]audit.Event(nil), a.events...)
}

// TestVolumesRemove_OverrideIsAuditedWithNodeQualifiedTarget covers the volume path specifically,
// because its identity differs from every other resource: protection comes from the projected
// verdict rather than the row's label JSON, and the audited target must name the node. A bare
// volume name in the override event would say a protected volume called "data" was removed, in a
// cluster where that names different data on every node.
func TestVolumesRemove_OverrideIsAuditedWithNodeQualifiedTarget(t *testing.T) {
	queries := openTestDB(t)
	seedProtectedVolume(t, queries, "vol-override")

	auditor := &recordingAuditor{}
	disp := &recordingDispatcher{}
	hdl := volumes.New(
		queries,
		safeProjector(t, queries),
		disp,
		dispatchroute.New(onlineAgents{}),
		auditor,
	)

	rec := removeVolumeWithOverride(t, hdl, "vol-override", coveredAgent)

	if rec.Code != http.StatusAccepted {
		t.Fatalf("status = %d, want %d (%s)", rec.Code, http.StatusAccepted, rec.Body.String())
	}

	events := auditor.recorded()
	if len(events) != 1 {
		t.Fatalf("recorded %d events, want exactly one prune.protect_override", len(events))
	}

	if events[0].Action != "prune.protect_override" {
		t.Errorf("action = %q, want prune.protect_override", events[0].Action)
	}

	if events[0].TargetID != coveredAgent+":vol-override" {
		t.Errorf("targetId = %q, want the node-qualified identity", events[0].TargetID)
	}
}

// TestVolumesRemove_ProtectedWithoutOverrideIsRefused: the label blocks by default, and a refused
// removal records no override.
func TestVolumesRemove_ProtectedWithoutOverrideIsRefused(t *testing.T) {
	queries := openTestDB(t)
	seedProtectedVolume(t, queries, "vol-protected")

	auditor := &recordingAuditor{}
	disp := &recordingDispatcher{}
	hdl := volumes.New(
		queries,
		safeProjector(t, queries),
		disp,
		dispatchroute.New(onlineAgents{}),
		auditor,
	)

	rec := removeVolume(t, hdl, "vol-protected", coveredAgent)

	if rec.Code != http.StatusConflict {
		t.Fatalf("status = %d, want %d (%s)", rec.Code, http.StatusConflict, rec.Body.String())
	}

	if disp.calls != 0 {
		t.Errorf("dispatched %d times; a protected volume must reach no agent", disp.calls)
	}

	if events := auditor.recorded(); len(events) != 0 {
		t.Errorf("recorded %d events for a refused removal, want none", len(events))
	}
}

func removeVolumeWithOverride(
	t *testing.T,
	hdl *volumes.Handler,
	volumeName, agentID string,
) *httptest.ResponseRecorder {
	t.Helper()

	req := httptest.NewRequestWithContext(
		context.Background(),
		http.MethodDelete,
		"/api/volumes/"+volumeName+"?agentId="+agentID,
		http.NoBody,
	)
	req.Header.Set("X-Runhold-Override", "true")
	req = withChi(req, "name", volumeName)

	rec := httptest.NewRecorder()
	hdl.Remove(rec, req)

	return rec
}

func seedProtectedVolume(t *testing.T, queries *db.Queries, volumeName string) {
	t.Helper()

	seedVolume(t, queries, volumeName)

	err := queries.UpsertVolume(context.Background(), &db.UpsertVolumeParams{
		VolumeName: volumeName,
		AgentID:    sql.NullString{String: coveredAgent, Valid: true},
		Driver:     "local",
		Scope:      "local",
		Labels: sql.NullString{
			String: "{\"runhold.prune.protect\":\"true\"}",
			Valid:  true,
		},
		CollectedAt: time.Now().UTC().Format(time.RFC3339),
	})
	if err != nil {
		t.Fatalf("label volume: %v", err)
	}
}

// safeProjector answers "safe" for the seeded volume, so these tests exercise the override rather
// than the safety gate.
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

type coveredSessions struct{}

func (coveredSessions) CurrentSessionID(string) (string, bool) { return coveredSession, true }

func (coveredSessions) ClusterAuthorityAgentID() (string, bool) { return coveredAgent, true }
