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
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/leinardi/runhold/internal/api/apitest"
	"github.com/leinardi/runhold/internal/api/containers"
	"github.com/leinardi/runhold/internal/audit"
	"github.com/leinardi/runhold/internal/audit/audittest"
	"github.com/leinardi/runhold/internal/auth/identity"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/db/dbtest"
	"github.com/leinardi/runhold/internal/dispatcher"
	"github.com/leinardi/runhold/internal/transport/hub"
	"github.com/leinardi/runhold/internal/transport/wire"
)

// setupContainerDB returns a Queries with an optionally enrolled agent and a container.
func setupContainerDB(
	t *testing.T,
	agentID, containerID, name string,
	labels sql.NullString,
) *db.Queries {
	t.Helper()

	queries := dbtest.Queries(t)

	if agentID != "" {
		apitest.SeedAgent(
			t,
			queries,
			&db.InsertAgentParams{AgentID: agentID, Hostname: "test-host"},
		)
	}

	apitest.SeedContainer(t, queries, &db.UpsertContainerParams{
		ContainerID: containerID,
		AgentID:     sql.NullString{String: agentID, Valid: agentID != ""},
		Name:        name,
		ImageRef:    "nginx:latest",
		Status:      "running",
		Labels:      labels,
	})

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

	hdl := containers.New(dbtest.Queries(t), nil, nil, nil)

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

	auditor := &audittest.Recorder{}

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

	events := auditor.Events()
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

	// The row renders "protect labels overridden" from this, not from its action name.
	outcome := events[0].Outcome
	if outcome == nil || outcome.Reason == nil {
		t.Fatalf("outcome = %+v, want a reason arm", outcome)
	}

	if outcome.Reason.Phase != audit.PhaseCleared ||
		outcome.Reason.Reason != audit.ReasonProtectOverridden {
		t.Errorf("outcome reason = %q/%q, want %q/%q",
			outcome.Reason.Phase, outcome.Reason.Reason,
			audit.PhaseCleared, audit.ReasonProtectOverridden)
	}

	if !outcome.Valid() {
		t.Error("the outcome must validate, or it is stored as NULL")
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

	auditor := &audittest.Recorder{}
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

	apitest.RequireStatus(t, rec, http.StatusConflict)

	if events := auditor.Events(); len(events) != 0 {
		t.Errorf("recorded %d events, want none: nothing was overridden", len(events))
	}
}

// contNoopAuditor discards the dispatcher's own audit events, leaving the recorder to see only
// what the handler records directly.
type contNoopAuditor struct{}

func (contNoopAuditor) Record(_ context.Context, _ *audit.Event) error { return nil }

func (contNoopAuditor) PublishAudit(_ *audit.Event) {}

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

// A payload that is not JSON cannot be redacted, so it is not sent: the raw bytes could carry every
// environment value the redaction exists to hide.
func TestContainerInspect_RefusesAPayloadItCannotRedact(t *testing.T) {
	t.Parallel()

	const (
		agentID     = "agent-ctr-garbled"
		containerID = "ctr-garbled"
	)

	queries := setupContainerDB(t, agentID, containerID, "garbled", sql.NullString{})
	agentHub := hub.New(queries, nil)
	apitest.AnswerOnce(t, agentHub, agentID, []byte(`{"Config":{"Env":["API_KEY=secret"]`))

	hdl := containers.New(queries, dispatcher.New(agentHub, contNoopAuditor{}, queries), nil, nil)

	router := chi.NewRouter()
	router.Get("/containers/{id}/inspect", hdl.Inspect)

	ctx, cancel := context.WithTimeout(newContAdminCtx(), 5*time.Second)
	defer cancel()

	req := httptest.NewRequestWithContext(
		ctx,
		http.MethodGet,
		"/containers/"+containerID+"/inspect",
		http.NoBody,
	)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	apitest.RequireStatus(t, rec, http.StatusBadGateway)

	if strings.Contains(rec.Body.String(), "secret") {
		t.Errorf("body = %s, want nothing of the payload", rec.Body.String())
	}
}

// An inspect is a read: it goes through the unaudited Call, so the document comes back and the
// append-only audit log is left exactly as it was.
func TestContainerInspect_ReturnsTheDocumentUnaudited(t *testing.T) {
	t.Parallel()

	const (
		agentID     = "agent-ctr-inspect"
		containerID = "ctr-inspect"
	)

	queries := setupContainerDB(t, agentID, containerID, "inspected", sql.NullString{})
	agentHub := hub.New(queries, nil)
	// An environment value and a log driver's token: what the daemon returns and the browser must
	// never see.
	actions := apitest.AnswerOnce(t, agentHub, agentID, []byte(`{"Id":"ctr-inspect",`+
		`"Config":{"Env":["API_KEY=secret","PATH=/usr/bin"]},`+
		`"HostConfig":{"LogConfig":{"Type":"loki","Config":{"loki-url":"https://u:p@loki","max-file":"3"}}}}`))

	disp := dispatcher.New(agentHub, contNoopAuditor{}, queries)
	hdl := containers.New(queries, disp, nil, nil)

	router := chi.NewRouter()
	router.Get("/containers/{id}/inspect", hdl.Inspect)

	ctx, cancel := context.WithTimeout(newContAdminCtx(), 5*time.Second)
	defer cancel()

	req := httptest.NewRequestWithContext(
		ctx,
		http.MethodGet,
		"/containers/"+containerID+"/inspect",
		http.NoBody,
	)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	apitest.RequireStatus(t, rec, http.StatusOK)

	want := `{"Config":{"Env":["API_KEY=[redacted]","PATH=[redacted]"]},` +
		`"HostConfig":{"LogConfig":{"Config":{"loki-url":"[redacted]","max-file":"3"},"Type":"loki"}},` +
		`"Id":"ctr-inspect"}`
	if rec.Body.String() != want {
		t.Errorf(
			"body = %s, want the daemon document with its secrets redacted, %s",
			rec.Body.String(),
			want,
		)
	}

	if action := <-actions; action != wire.ActionInspectContainer {
		t.Errorf("action = %q, want %q", action, wire.ActionInspectContainer)
	}

	apitest.RequireNoAuditRows(t, queries)
}
