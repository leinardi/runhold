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

	"github.com/leinardi/runhold/internal/api/services"
	"github.com/leinardi/runhold/internal/audit"
	"github.com/leinardi/runhold/internal/auth/identity"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/dispatcher"
	"github.com/leinardi/runhold/internal/imagecheck"
	"github.com/leinardi/runhold/internal/transport/hub"
	"github.com/leinardi/runhold/internal/transport/wire"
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
) *websocket.Conn {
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

	return conn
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
	hdl := services.New(queries, nil, nil, nil)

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
	hdl := services.New(queries, nil, nil, nil)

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

	labels := sql.NullString{String: `{"runhold.prune.protect":"true"}`, Valid: true}
	queries := setupActionDB(t, "agent1", "svc-protected", "protected-svc", labels)
	hdl := services.New(queries, nil, nil, nil)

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

	labels := sql.NullString{String: `{"runhold.prune.protect":"true"}`, Valid: true}
	queries := setupActionDB(t, agentID, serviceID, "protected-svc", labels)
	agentHub := hub.New(queries, nil)

	disp := dispatcher.New(agentHub, svcNoopAuditor{})
	hdl := services.New(queries, disp, nil, nil)

	router := chi.NewRouter()
	router.Delete("/services/{id}", hdl.Remove)

	req := httptest.NewRequestWithContext(
		newAdminCtx(),
		http.MethodDelete,
		"/services/"+serviceID,
		http.NoBody,
	)
	req.Header.Set("X-Runhold-Override", "true")

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	// Agent not connected → 502, not 409 Conflict.
	if rec.Code == http.StatusConflict {
		t.Error("protect check should be bypassed with override header, but got 409")
	}
}

// fakeImageChecker is a stub imageChecker for unit tests.
type fakeImageChecker struct {
	result imagecheck.Result
	err    error
}

func (fkc *fakeImageChecker) Check(_ context.Context, _ *db.Service) (imagecheck.Result, error) {
	return fkc.result, fkc.err
}

func (fkc *fakeImageChecker) CheckForce(
	_ context.Context,
	_ *db.Service,
) (imagecheck.Result, error) {
	return fkc.result, fkc.err
}

// setupActionDBWithDigest is like setupActionDB but also stores the running image digest.
func setupActionDBWithDigest(
	t *testing.T,
	agentID, serviceID, imageDigest string,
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
		Name:        serviceID,
		Mode:        "replicated",
		ImageRef:    "nginx:latest",
		ImageDigest: sql.NullString{String: imageDigest, Valid: imageDigest != ""},
		CollectedAt: time.Now().UTC().Format(time.RFC3339),
	})
	if err != nil {
		t.Fatalf("upsert service: %v", err)
	}

	return queries
}

func TestServiceRestart_Success(t *testing.T) {
	t.Parallel()

	const (
		agentID   = "agent-svc-success"
		serviceID = "svc-success"
	)

	queries := setupActionDB(t, agentID, serviceID, "my-svc", sql.NullString{})
	agentHub := hub.New(queries, nil)
	conn := dialFakeAgent(t, agentHub, agentID)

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
	hdl := services.New(queries, disp, nil, nil)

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

func TestRefreshDigest_HappyPath(t *testing.T) {
	t.Parallel()

	const (
		agentID   = "agent-refresh-happy"
		serviceID = "svc-refresh-happy"
	)

	queries := setupActionDBWithDigest(t, agentID, serviceID, "sha256:old")
	agentHub := hub.New(queries, nil)
	conn := dialFakeAgent(t, agentHub, agentID)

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

	checker := &fakeImageChecker{
		result: imagecheck.Result{
			UpdateState:  imagecheck.StateUpdateAvailable,
			RemoteDigest: "sha256:new",
		},
	}
	disp := dispatcher.New(agentHub, svcNoopAuditor{})
	hdl := services.New(queries, disp, checker, nil)

	router := chi.NewRouter()
	router.Post("/services/{id}/refresh-digest", hdl.RefreshDigest)

	ctx, cancel := context.WithTimeout(newAdminCtx(), 5*time.Second)
	defer cancel()

	req := httptest.NewRequestWithContext(
		ctx,
		http.MethodPost,
		"/services/"+serviceID+"/refresh-digest",
		http.NoBody,
	)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusAccepted {
		t.Errorf("status: got %d, want 202", rec.Code)
	}
}

func TestRefreshDigest_PolicyBlocked_WithoutOverride(t *testing.T) {
	t.Parallel()

	const (
		agentID   = "agent-refresh-blocked"
		serviceID = "svc-refresh-blocked"
	)

	queries := setupActionDBWithDigest(t, agentID, serviceID, "sha256:old")
	checker := &fakeImageChecker{
		result: imagecheck.Result{
			UpdateState:  imagecheck.StateAuthFailed,
			FailureClass: "auth",
		},
	}
	hdl := services.New(queries, nil, checker, nil)

	router := chi.NewRouter()
	router.Post("/services/{id}/refresh-digest", hdl.RefreshDigest)

	req := httptest.NewRequestWithContext(
		newAdminCtx(),
		http.MethodPost,
		"/services/"+serviceID+"/refresh-digest",
		http.NoBody,
	)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusConflict {
		t.Errorf("status: got %d, want 409 (policy gate should block without override)", rec.Code)
	}
}

func TestRefreshDigest_Override_AuthFailed_Rejected(t *testing.T) {
	t.Parallel()

	const (
		agentID   = "agent-refresh-override"
		serviceID = "svc-refresh-override"
	)

	// Override bypasses policy gates (pinned/monitor) but not registry failures.
	// When RemoteDigest is empty (registry unreachable), the handler must return 409
	// regardless of the override header.
	queries := setupActionDBWithDigest(t, agentID, serviceID, "sha256:running")
	agentHub := hub.New(queries, nil)

	checker := &fakeImageChecker{
		result: imagecheck.Result{
			UpdateState:  imagecheck.StateAuthFailed,
			FailureClass: "auth",
			RemoteDigest: "",
		},
	}
	disp := dispatcher.New(agentHub, svcNoopAuditor{})
	hdl := services.New(queries, disp, checker, nil)

	router := chi.NewRouter()
	router.Post("/services/{id}/refresh-digest", hdl.RefreshDigest)

	ctx, cancel := context.WithTimeout(newAdminCtx(), 5*time.Second)
	defer cancel()

	req := httptest.NewRequestWithContext(
		ctx,
		http.MethodPost,
		"/services/"+serviceID+"/refresh-digest",
		http.NoBody,
	)
	req.Header.Set("X-Runhold-Override", "true")

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusConflict {
		t.Errorf(
			"status: got %d, want 409 (registry unreachable — override must not dispatch)",
			rec.Code,
		)
	}
}

func TestRefreshDigest_Override_Pinned_Dispatched(t *testing.T) {
	t.Parallel()

	const (
		agentID      = "agent-override-pinned"
		serviceID    = "svc-override-pinned"
		remoteDigest = "sha256:pinnedremote000000000000000000000000000000000000000000000000000"
	)

	// CheckForce returns StateSemverPinned with a populated RemoteDigest — force refresh
	// must proceed past the policy gate and dispatch successfully.
	queries := setupActionDBWithDigest(t, agentID, serviceID, "sha256:old")
	agentHub := hub.New(queries, nil)
	conn := dialFakeAgent(t, agentHub, agentID)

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

	checker := &fakeImageChecker{
		result: imagecheck.Result{
			UpdateState:  imagecheck.StateSemverPinned,
			RemoteDigest: remoteDigest,
		},
	}
	disp := dispatcher.New(agentHub, svcNoopAuditor{})
	hdl := services.New(queries, disp, checker, nil)

	router := chi.NewRouter()
	router.Post("/services/{id}/refresh-digest", hdl.RefreshDigest)

	ctx, cancel := context.WithTimeout(newAdminCtx(), 5*time.Second)
	defer cancel()

	req := httptest.NewRequestWithContext(
		ctx,
		http.MethodPost,
		"/services/"+serviceID+"/refresh-digest",
		http.NoBody,
	)
	req.Header.Set("X-Runhold-Override", "true")

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusAccepted {
		t.Errorf(
			"status: got %d, want 202 (force refresh on semver-pinned must dispatch)",
			rec.Code,
		)
	}
}

func TestRefreshDigest_Override_Monitor_Dispatched(t *testing.T) {
	t.Parallel()

	const (
		agentID      = "agent-override-monitor"
		serviceID    = "svc-override-monitor"
		remoteDigest = "sha256:monitorremote00000000000000000000000000000000000000000000000000"
	)

	// CheckForce returns StateMonitor with a populated RemoteDigest — force refresh
	// must proceed past the policy gate and dispatch successfully.
	queries := setupActionDBWithDigest(t, agentID, serviceID, "sha256:old")
	agentHub := hub.New(queries, nil)
	conn := dialFakeAgent(t, agentHub, agentID)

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

	checker := &fakeImageChecker{
		result: imagecheck.Result{
			UpdateState:  imagecheck.StateMonitor,
			RemoteDigest: remoteDigest,
		},
	}
	disp := dispatcher.New(agentHub, svcNoopAuditor{})
	hdl := services.New(queries, disp, checker, nil)

	router := chi.NewRouter()
	router.Post("/services/{id}/refresh-digest", hdl.RefreshDigest)

	ctx, cancel := context.WithTimeout(newAdminCtx(), 5*time.Second)
	defer cancel()

	req := httptest.NewRequestWithContext(
		ctx,
		http.MethodPost,
		"/services/"+serviceID+"/refresh-digest",
		http.NoBody,
	)
	req.Header.Set("X-Runhold-Override", "true")

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusAccepted {
		t.Errorf("status: got %d, want 202 (force refresh on monitor must dispatch)", rec.Code)
	}
}

func TestRefreshDigest_FailureClass_PropagatedToHistory(t *testing.T) {
	t.Parallel()

	const (
		agentID   = "agent-refresh-hist"
		serviceID = "svc-refresh-hist"
	)

	queries := setupActionDBWithDigest(t, agentID, serviceID, "sha256:running")
	agentHub := hub.New(queries, nil)
	conn := dialFakeAgent(t, agentHub, agentID)

	// Fake agent returns failure so outcome == "failed" and failure_class is propagated.
	go func() {
		ctx := context.Background()

		var reqEnv wire.Envelope

		readErr := wsjson.Read(ctx, conn, &reqEnv)
		if readErr != nil {
			return
		}

		payload, marshalErr := json.Marshal(wire.ActionResultPayload{
			OperationID: reqEnv.ID,
			Status:      wire.ActionStatusFailure,
			Error: &wire.ErrorPayload{
				Code:    wire.ErrorCode("refresh_failed"),
				Message: "docker update rejected",
			},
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

	checker := &fakeImageChecker{
		result: imagecheck.Result{
			UpdateState:  imagecheck.StateAuthFailed,
			FailureClass: "auth",
			RemoteDigest: "",
		},
	}
	disp := dispatcher.New(agentHub, svcNoopAuditor{})
	hdl := services.New(queries, disp, checker, nil)

	router := chi.NewRouter()
	router.Post("/services/{id}/refresh-digest", hdl.RefreshDigest)

	ctx, cancel := context.WithTimeout(newAdminCtx(), 5*time.Second)
	defer cancel()

	req := httptest.NewRequestWithContext(
		ctx,
		http.MethodPost,
		"/services/"+serviceID+"/refresh-digest",
		http.NoBody,
	)
	req.Header.Set("X-Runhold-Override", "true")

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	_ = rec.Code // response code is not the focus of this test

	runs, histErr := queries.ListImageUpdateRunsByService(context.Background(), serviceID)
	if histErr != nil {
		t.Fatalf("list history: %v", histErr)
	}

	if len(runs) == 0 {
		t.Fatal("expected at least one history row")
	}

	got := runs[0]

	if !got.FailureClass.Valid || got.FailureClass.String != "auth" {
		t.Errorf("failure_class: got %v, want %q", got.FailureClass, "auth")
	}
}
