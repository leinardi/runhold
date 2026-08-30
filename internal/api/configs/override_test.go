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
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/leinardi/runhold/internal/api/configs"
	"github.com/leinardi/runhold/internal/audit"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/dispatchroute"
)

// recordingAuditor captures the events the handler records itself. The action's own audit event is
// written by the dispatcher, which these tests replace with a stub.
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

// TestConfigsRemove_ProtectedWithoutOverrideIsRefused: the label blocks by default, and a refusal
// records no override — the event marks a decision, and nobody made one here.
func TestConfigsRemove_ProtectedWithoutOverrideIsRefused(t *testing.T) {
	queries := openTestDB(t)
	seedProtectedconfig(t, queries, "cfg-protected")

	auditor := &recordingAuditor{}
	disp := &recordingDispatcher{}
	hdl := configs.New(
		queries,
		safeProjector(t, queries),
		disp,
		dispatchroute.New(presence{authority: agentOne}),
		auditor,
	)

	rec := removeConfig(t, hdl, "cfg-protected")

	if rec.Code != http.StatusConflict {
		t.Fatalf("status = %d, want %d (%s)", rec.Code, http.StatusConflict, rec.Body.String())
	}

	if code := errorCode(t, rec); code != "protected" {
		t.Errorf("code = %q, want protected", code)
	}

	if disp.calls != 0 {
		t.Errorf("dispatched %d times; a protected config must reach no agent", disp.calls)
	}

	if events := auditor.recorded(); len(events) != 0 {
		t.Errorf("recorded %d events for a refused removal, want none", len(events))
	}
}

// TestConfigsRemove_OverrideIsAudited: an admin may drop the label for a manual removal, and
// labels.md requires that override to leave a prune.protect_override event behind. Without the
// event, honoring the label and quietly ignoring it are the same thing.
func TestConfigsRemove_OverrideIsAudited(t *testing.T) {
	queries := openTestDB(t)
	seedProtectedconfig(t, queries, "cfg-override")

	auditor := &recordingAuditor{}
	disp := &recordingDispatcher{}
	hdl := configs.New(
		queries,
		safeProjector(t, queries),
		disp,
		dispatchroute.New(presence{authority: agentOne}),
		auditor,
	)

	req := httptest.NewRequestWithContext(
		context.Background(),
		http.MethodDelete,
		"/api/configs/cfg-override",
		http.NoBody,
	)
	req.Header.Set("X-Runhold-Override", "true")
	req = withChi(req, "id", "cfg-override")

	rec := httptest.NewRecorder()
	hdl.Remove(rec, req)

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

	if events[0].TargetID != "cfg-override" {
		t.Errorf("targetId = %q, want cfg-override", events[0].TargetID)
	}
}

// seedProtectedconfig seeds a config carrying the prune-protect label.
func seedProtectedconfig(t *testing.T, queries *db.Queries, id string) {
	t.Helper()

	seedConfig(t, queries, id, "protected-config")

	err := queries.UpsertConfig(context.Background(), &db.UpsertConfigParams{
		ConfigID: id,
		AgentID:  sql.NullString{String: agentOne, Valid: true},
		Name:     "protected-config",
		Labels: sql.NullString{
			String: "{\"runhold.prune.protect\":\"true\"}",
			Valid:  true,
		},
		CollectedAt: time.Now().UTC().Format(time.RFC3339),
	})
	if err != nil {
		t.Fatalf("label config: %v", err)
	}
}
