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

package containers_test

import (
	"context"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/leinardi/runhold/internal/api/containers"
	"github.com/leinardi/runhold/internal/audit"
	"github.com/leinardi/runhold/internal/auth/identity"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/dispatcher"
	"github.com/leinardi/runhold/internal/transport/hub"
)

// setupContainerDB returns a Queries with an optionally enrolled agent and a container.
func setupContainerDB(
	t *testing.T,
	agentID, containerID, name string,
	labels sql.NullString,
) *db.Queries {
	t.Helper()

	sqlDB, err := db.Open(context.Background(), ":memory:")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}

	t.Cleanup(func() { sqlDB.Close() })

	ctx := context.Background()

	err = db.Migrate(ctx, sqlDB)
	if err != nil {
		t.Fatalf("migrate: %v", err)
	}

	queries := db.New(sqlDB)

	if agentID != "" {
		const tokenHash = "$2a$04$QXUmndpEvb66N5iMyaLwveLDXo0FBbJGwkxyT9xZONtDfvxOZnNM."

		err = queries.InsertAgent(ctx, &db.InsertAgentParams{
			AgentID:       agentID,
			TokenHash:     tokenHash,
			Hostname:      "test-host",
			OS:            "linux",
			Arch:          "amd64",
			EngineVersion: "27.0.0",
			SwarmRole:     "worker",
			EnrolledAt:    time.Now().UTC(),
		})
		if err != nil {
			t.Fatalf("insert agent: %v", err)
		}
	}

	err = queries.UpsertContainer(ctx, &db.UpsertContainerParams{
		ContainerID: containerID,
		AgentID:     sql.NullString{String: agentID, Valid: agentID != ""},
		Name:        name,
		ImageRef:    "nginx:latest",
		Status:      "running",
		Labels:      labels,
		CollectedAt: time.Now().UTC().Format(time.RFC3339),
	})
	if err != nil {
		t.Fatalf("upsert container: %v", err)
	}

	return queries
}

func newContAdminCtx() context.Context {
	return identity.NewContext(context.Background(), identity.Identity{
		Actor:  "test-admin",
		Role:   identity.RoleAdmin,
		Source: "api_token",
	})
}

func TestContainerRestart_NotFound(t *testing.T) {
	t.Parallel()

	hdl := containers.New(openTestDB(t), nil, nil, nil)

	router := chi.NewRouter()
	router.Post("/containers/{id}/restart", hdl.Restart)

	req := httptest.NewRequestWithContext(
		newContAdminCtx(),
		http.MethodPost,
		"/containers/nonexistent/restart",
		http.NoBody,
	)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Errorf("status: got %d, want 404", rec.Code)
	}
}

func TestContainerStop_SwarmManaged_Rejected(t *testing.T) {
	t.Parallel()

	labels := sql.NullString{
		String: `{"com.docker.swarm.service.id":"svc-abc"}`,
		Valid:  true,
	}
	queries := setupContainerDB(t, "agent1", "c-swarm", "swarm-container", labels)
	hdl := containers.New(queries, nil, nil, nil)

	router := chi.NewRouter()
	router.Post("/containers/{id}/stop", hdl.Stop)

	req := httptest.NewRequestWithContext(
		newContAdminCtx(),
		http.MethodPost,
		"/containers/c-swarm/stop",
		http.NoBody,
	)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusConflict {
		t.Errorf("status: got %d, want 409", rec.Code)
	}
}

func TestContainerRemove_Protected_Rejected(t *testing.T) {
	t.Parallel()

	labels := sql.NullString{
		String: `{"runhold.prune.protect":"true"}`,
		Valid:  true,
	}
	queries := setupContainerDB(t, "agent1", "c-protected", "protected-c", labels)
	hdl := containers.New(queries, nil, nil, nil)

	router := chi.NewRouter()
	router.Delete("/containers/{id}", hdl.Remove)

	req := httptest.NewRequestWithContext(
		newContAdminCtx(),
		http.MethodDelete,
		"/containers/c-protected",
		http.NoBody,
	)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusConflict {
		t.Errorf("status: got %d, want 409", rec.Code)
	}
}

// TestContainerRemove_ProtectOverride_IsAudited covers a defect that shipped in v0.1 and stood
// until v0.6: X-Runhold-Override dropped runhold.prune.protect and recorded nothing, so the only
// trace a protected container had been removed deliberately was the removal itself. labels.md has
// always required the override to produce a prune.protect_override event — without it, honoring
// the label and quietly ignoring it look the same in the audit log.
func TestContainerRemove_ProtectOverride_IsAudited(t *testing.T) {
	t.Parallel()

	labels := sql.NullString{
		String: `{"runhold.prune.protect":"true"}`,
		Valid:  true,
	}
	queries := setupContainerDB(t, "agent-override", "c-override", "override-c", labels)

	auditor := &recordingAuditor{}

	// A real dispatcher over a hub with no connected agent: the removal gets past the label check
	// and then fails to reach an agent, which is a response rather than a panic — so this test can
	// assert on the status as well as on what was recorded.
	disp := dispatcher.New(hub.New(queries, nil), contNoopAuditor{}, queries)
	hdl := containers.New(queries, disp, auditor, nil)

	router := chi.NewRouter()
	router.Delete("/containers/{id}", hdl.Remove)

	req := httptest.NewRequestWithContext(
		newContAdminCtx(),
		http.MethodDelete,
		"/containers/c-override",
		http.NoBody,
	)
	req.Header.Set("X-Runhold-Override", "true")

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code == http.StatusConflict {
		t.Fatalf(
			"status 409: the override did not get past the protect label (%s)",
			rec.Body.String(),
		)
	}

	events := auditor.recorded()
	if len(events) != 1 {
		t.Fatalf("recorded %d events, want exactly one prune.protect_override", len(events))
	}

	if events[0].Action != "prune.protect_override" {
		t.Errorf("action = %q, want prune.protect_override", events[0].Action)
	}

	if events[0].TargetID != "c-override" {
		t.Errorf("targetId = %q, want c-override", events[0].TargetID)
	}

	if events[0].Actor != "test-admin" {
		t.Errorf("actor = %q, want the admin who overrode it", events[0].Actor)
	}
}

// TestContainerRemove_ProtectedWithoutOverride_RecordsNothing: the event marks a decision. A
// removal refused by the label made no such decision, so it must leave no override behind.
func TestContainerRemove_ProtectedWithoutOverride_RecordsNothing(t *testing.T) {
	t.Parallel()

	labels := sql.NullString{
		String: `{"runhold.prune.protect":"true"}`,
		Valid:  true,
	}
	queries := setupContainerDB(t, "agent-refused", "c-refused", "refused-c", labels)

	auditor := &recordingAuditor{}
	hdl := containers.New(queries, nil, auditor, nil)

	router := chi.NewRouter()
	router.Delete("/containers/{id}", hdl.Remove)

	req := httptest.NewRequestWithContext(
		newContAdminCtx(),
		http.MethodDelete,
		"/containers/c-refused",
		http.NoBody,
	)

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusConflict {
		t.Fatalf("status: got %d, want 409", rec.Code)
	}

	if events := auditor.recorded(); len(events) != 0 {
		t.Errorf("recorded %d events, want none: nothing was overridden", len(events))
	}
}

// contNoopAuditor discards the dispatcher's own audit events, leaving recordingAuditor to see only
// what the handler records directly.
type contNoopAuditor struct{}

func (contNoopAuditor) Record(_ context.Context, _ *audit.Event) error { return nil }

func (contNoopAuditor) PublishAudit(_ *audit.Event) {}

// recordingAuditor captures the events the handler records itself — the action's own event is
// written by the dispatcher through its own auditor.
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

func TestContainerRemove_SwarmManaged_WithOverride_BypassesCheck(t *testing.T) {
	t.Parallel()

	labels := sql.NullString{
		String: `{"com.docker.swarm.service.id":"svc-xyz"}`,
		Valid:  true,
	}
	queries := setupContainerDB(t, "agent2", "c-swarm-override", "swarm-c", labels)
	hdl := containers.New(queries, nil, nil, nil)

	router := chi.NewRouter()
	router.Delete("/containers/{id}", hdl.Remove)

	req := httptest.NewRequestWithContext(
		newContAdminCtx(),
		http.MethodDelete,
		"/containers/c-swarm-override",
		http.NoBody,
	)
	req.Header.Set("X-Runhold-Override", "true")

	rec := httptest.NewRecorder()

	// nil dispatcher → handler will panic if it gets past checks.
	// Recover any panic so the test can check the response code.
	defer func() { recover() }() //nolint:errcheck // intentional: any panic means check was bypassed

	router.ServeHTTP(rec, req)

	if rec.Code == http.StatusConflict {
		t.Error("swarm check should be bypassed with override header, but got 409")
	}
}

func TestContainerStop_NoAgent(t *testing.T) {
	t.Parallel()

	queries := setupContainerDB(t, "", "c-noagent", "orphan-c", sql.NullString{})
	hdl := containers.New(queries, nil, nil, nil)

	router := chi.NewRouter()
	router.Post("/containers/{id}/stop", hdl.Stop)

	req := httptest.NewRequestWithContext(
		newContAdminCtx(),
		http.MethodPost,
		"/containers/c-noagent/stop",
		http.NoBody,
	)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadGateway {
		t.Errorf("status: got %d, want 502", rec.Code)
	}
}
