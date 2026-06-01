/*
 * This file is part of DriftLock.
 *
 * Copyright (c) 2026 Roberto Leinardi
 *
 * DriftLock is free software: you can redistribute it and/or modify
 * it under the terms of the GNU General Public License as published by
 * the Free Software Foundation, either version 3 of the License, or
 * (at your option) any later version.
 *
 * DriftLock is distributed in the hope that it will be useful,
 * but WITHOUT ANY WARRANTY; without even the implied warranty of
 * MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
 * GNU General Public License for more details.
 *
 * You should have received a copy of the GNU General Public License
 * along with DriftLock.  If not, see <http://www.gnu.org/licenses/>.
 */

package services_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"github.com/go-chi/chi/v5"

	"github.com/leinardi/driftlock/internal/api/services"
	"github.com/leinardi/driftlock/internal/audit"
	"github.com/leinardi/driftlock/internal/auth/identity"
	"github.com/leinardi/driftlock/internal/db"
	"github.com/leinardi/driftlock/internal/dispatcher"
	"github.com/leinardi/driftlock/internal/transport/hub"
	"github.com/leinardi/driftlock/internal/transport/wire"
)

// svcNoopAuditor discards all audit events.
type svcNoopAuditor struct{}

func (svcNoopAuditor) Record(_ context.Context, _ *audit.Event) error { return nil }

// setupActionDB returns a Queries backed by in-memory SQLite with a pre-inserted service and agent.
func setupActionDB(
	t *testing.T,
	agentID, serviceID, name string,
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
		//nolint:gosec // pre-computed bcrypt hash for test, not a real credential
		const tokenHash = "$2a$04$QXUmndpEvb66N5iMyaLwveLDXo0FBbJGwkxyT9xZONtDfvxOZnNM."

		err = queries.InsertAgent(ctx, &db.InsertAgentParams{
			AgentID:       agentID,
			TokenHash:     tokenHash,
			Hostname:      "test-host",
			OS:            "linux",
			Arch:          "amd64",
			EngineVersion: "27.0.0",
			SwarmRole:     "manager",
			EnrolledAt:    time.Now().UTC(),
		})
		if err != nil {
			t.Fatalf("insert agent: %v", err)
		}
	}

	err = queries.UpsertService(ctx, &db.UpsertServiceParams{
		ServiceID:   serviceID,
		AgentID:     sql.NullString{String: agentID, Valid: agentID != ""},
		Name:        name,
		Mode:        "replicated",
		ImageRef:    "nginx:latest",
		Labels:      labels,
		CollectedAt: time.Now().UTC().Format(time.RFC3339),
	})
	if err != nil {
		t.Fatalf("upsert service: %v", err)
	}

	return queries
}

// dialFakeAgent connects to the hub as a fake agent and returns the conn.
func dialFakeAgent(
	t *testing.T,
	agentHub *hub.Hub,
	agentID string,
) (*httptest.Server, *websocket.Conn) {
	t.Helper()

	mux := http.NewServeMux()
	mux.HandleFunc("/connect", agentHub.ConnectHandler)

	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	wsURL := "ws" + srv.URL[4:] + "/connect"

	conn, wsResp, err := websocket.Dial(context.Background(), wsURL, &websocket.DialOptions{
		HTTPHeader: http.Header{
			"Authorization": []string{"Bearer " + agentID + ":rawtoken"},
		},
	})
	if wsResp != nil && wsResp.Body != nil {
		wsResp.Body.Close()
	}

	if err != nil {
		t.Fatalf("dial: %v", err)
	}

	t.Cleanup(func() { conn.CloseNow() }) //nolint:errcheck // test cleanup

	time.Sleep(50 * time.Millisecond)

	return srv, conn
}

// newAdminCtx returns a context with an admin identity injected.
func newAdminCtx() context.Context {
	return identity.NewContext(context.Background(), identity.Identity{
		Actor:  "test-admin",
		Role:   identity.RoleAdmin,
		Source: "api_token",
	})
}

func TestServiceRestart_NotFound(t *testing.T) {
	t.Parallel()

	queries := setupActionDB(t, "agent1", "svc1", "myservice", sql.NullString{})
	hdl := services.New(queries, nil)

	router := chi.NewRouter()
	router.Post("/services/{id}/restart", hdl.Restart)

	req := httptest.NewRequestWithContext(
		newAdminCtx(),
		http.MethodPost,
		"/services/nonexistent/restart",
		http.NoBody,
	)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Errorf("status: got %d, want 404", rec.Code)
	}
}

func TestServiceRestart_NoAgent(t *testing.T) {
	t.Parallel()

	// Service with no agent ID.
	queries := setupActionDB(t, "", "svc-noagent", "orphan", sql.NullString{})
	hdl := services.New(queries, nil)

	router := chi.NewRouter()
	router.Post("/services/{id}/restart", hdl.Restart)

	req := httptest.NewRequestWithContext(
		newAdminCtx(),
		http.MethodPost,
		"/services/svc-noagent/restart",
		http.NoBody,
	)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadGateway {
		t.Errorf("status: got %d, want 502", rec.Code)
	}
}

func TestServiceRemove_Protected_Rejected(t *testing.T) {
	t.Parallel()

	labels := sql.NullString{String: `{"driftlock.prune.protect":"true"}`, Valid: true}
	queries := setupActionDB(t, "agent1", "svc-protected", "protected-svc", labels)
	hdl := services.New(queries, nil)

	router := chi.NewRouter()
	router.Delete("/services/{id}", hdl.Remove)

	req := httptest.NewRequestWithContext(
		newAdminCtx(),
		http.MethodDelete,
		"/services/svc-protected",
		http.NoBody,
	)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusConflict {
		t.Errorf("status: got %d, want 409", rec.Code)
	}
}

func TestServiceRemove_Protected_WithOverride_BypassesCheck(t *testing.T) {
	t.Parallel()

	const (
		agentID   = "agent-override"
		serviceID = "svc-prot-override"
	)

	labels := sql.NullString{String: `{"driftlock.prune.protect":"true"}`, Valid: true}
	queries := setupActionDB(t, agentID, serviceID, "protected-svc", labels)
	agentHub := hub.New(queries, nil)

	disp := dispatcher.New(agentHub, svcNoopAuditor{})
	hdl := services.New(queries, disp)

	router := chi.NewRouter()
	router.Delete("/services/{id}", hdl.Remove)

	req := httptest.NewRequestWithContext(
		newAdminCtx(),
		http.MethodDelete,
		"/services/"+serviceID,
		http.NoBody,
	)
	req.Header.Set("X-Driftlock-Override", "true")

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	// Agent not connected → 502, not 409 Conflict.
	if rec.Code == http.StatusConflict {
		t.Error("protect check should be bypassed with override header, but got 409")
	}
}

func TestServiceRestart_Success(t *testing.T) {
	t.Parallel()

	const (
		agentID   = "agent-svc-success"
		serviceID = "svc-success"
	)

	queries := setupActionDB(t, agentID, serviceID, "my-svc", sql.NullString{})
	agentHub := hub.New(queries, nil)
	_, conn := dialFakeAgent(t, agentHub, agentID)

	// Fake agent: read action.request, reply action.result success.
	go func() {
		ctx := context.Background()

		var reqEnv wire.Envelope

		readErr := wsjson.Read(ctx, conn, &reqEnv)
		if readErr != nil {
			return
		}

		payload, marshalErr := json.Marshal(wire.ActionResultPayload{
			OperationID: reqEnv.ID,
			Status:      wire.ActionStatusSuccess,
		})
		if marshalErr != nil {
			return
		}

		_ = wsjson.Write(ctx, conn, wire.Envelope{
			Type:    wire.TypeActionResult,
			ID:      reqEnv.ID,
			Payload: payload,
		})
	}()

	disp := dispatcher.New(agentHub, svcNoopAuditor{})
	hdl := services.New(queries, disp)

	router := chi.NewRouter()
	router.Post("/services/{id}/restart", hdl.Restart)

	ctx, cancel := context.WithTimeout(newAdminCtx(), 5*time.Second)
	defer cancel()

	req := httptest.NewRequestWithContext(
		ctx,
		http.MethodPost,
		"/services/"+serviceID+"/restart",
		http.NoBody,
	)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusAccepted {
		t.Errorf("status: got %d, want 202", rec.Code)
	}

	if rec.Header().Get("Location") == "" {
		t.Error("expected Location header in 202 response")
	}
}
