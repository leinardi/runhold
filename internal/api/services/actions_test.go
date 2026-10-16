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
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"github.com/go-chi/chi/v5"

	"github.com/leinardi/runhold/internal/api/apitest"
	"github.com/leinardi/runhold/internal/api/services"
	"github.com/leinardi/runhold/internal/audit"
	"github.com/leinardi/runhold/internal/auth/identity"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/db/dbtest"
	"github.com/leinardi/runhold/internal/dispatcher"
	"github.com/leinardi/runhold/internal/imagecheck"
	"github.com/leinardi/runhold/internal/imagecheck/checkmodel"
	"github.com/leinardi/runhold/internal/labels"
	"github.com/leinardi/runhold/internal/testsync"
	"github.com/leinardi/runhold/internal/transport/hub"
	"github.com/leinardi/runhold/internal/transport/wire"
)

// svcNoopAuditor discards all audit events.
type svcNoopAuditor struct{}

func (svcNoopAuditor) Record(_ context.Context, _ *audit.Event) error { return nil }
func (svcNoopAuditor) PublishAudit(_ *audit.Event)                    {}

// setupActionDB returns a Queries backed by in-memory SQLite with a pre-inserted service and agent.
func setupActionDB(
	t *testing.T,
	agentID, serviceID, name string,
	svcLabels sql.NullString,
) *db.Queries {
	t.Helper()

	queries := dbtest.Queries(t)

	if agentID != "" {
		apitest.SeedAgent(t, queries, &db.InsertAgentParams{
			AgentID:   agentID,
			Hostname:  "test-host",
			SwarmRole: "manager",
		})
	}

	apitest.SeedService(t, queries, &db.UpsertServiceParams{
		ServiceID: serviceID,
		AgentID:   sql.NullString{String: agentID, Valid: agentID != ""},
		Name:      name,
		ImageRef:  "nginx:latest",
		Labels:    svcLabels,
	})

	return queries
}

// dialFakeAgent connects to the hub as a fake agent and returns the conn.
func dialFakeAgent(
	t *testing.T,
	agentHub *hub.Hub,
	agentID string,
) *websocket.Conn {
	t.Helper()

	// Read before the dial: a redial supersedes the registered session, so waiting for merely
	// "some session" would let the test proceed against the one it is about to replace.
	previous, _ := agentHub.CurrentSessionID(agentID)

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

	t.Cleanup(func() { conn.CloseNow() })

	testsync.WaitFor(t, time.Second, "the hub to register the new agent session", func() bool {
		current, ok := agentHub.CurrentSessionID(agentID)

		return ok && current != previous
	})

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
	hdl := services.New(queries, nil, nil, nil, nil, nil)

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
	hdl := services.New(queries, nil, nil, nil, nil, nil)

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

	svcLabels := sql.NullString{String: `{"runhold.prune.protect":"true"}`, Valid: true}
	queries := setupActionDB(t, "agent1", "svc-protected", "protected-svc", svcLabels)
	hdl := services.New(queries, nil, nil, nil, nil, nil)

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

	svcLabels := sql.NullString{String: `{"runhold.prune.protect":"true"}`, Valid: true}
	queries := setupActionDB(t, agentID, serviceID, "protected-svc", svcLabels)
	agentHub := hub.New(queries, nil)

	disp := dispatcher.New(agentHub, svcNoopAuditor{}, queries)
	hdl := services.New(queries, disp, nil, nil, nil, nil)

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

func (fkc *fakeImageChecker) CheckTargets(
	_ context.Context,
	targets []checkmodel.CheckTarget,
) ([]imagecheck.TargetCheck, error) {
	checks := make([]imagecheck.TargetCheck, len(targets))
	for idx := range checks {
		checks[idx] = imagecheck.TargetCheck{Result: fkc.result, Err: fkc.err}
	}

	return checks, nil
}

func (fkc *fakeImageChecker) RecheckImage(
	_ context.Context,
	_ *checkmodel.CheckTarget,
) (imagecheck.Result, error) {
	return fkc.result, fkc.err
}

func (*fakeImageChecker) Defaults() labels.Defaults {
	return labels.Defaults{}
}

// setupActionDBWithDigest is like setupActionDB but also stores the running image digest.
func setupActionDBWithDigest(
	t *testing.T,
	agentID, serviceID, imageDigest string,
) *db.Queries {
	t.Helper()

	queries := dbtest.Queries(t)

	if agentID != "" {
		apitest.SeedAgent(t, queries, &db.InsertAgentParams{
			AgentID:   agentID,
			Hostname:  "test-host",
			SwarmRole: "manager",
		})
	}

	apitest.SeedService(t, queries, &db.UpsertServiceParams{
		ServiceID:   serviceID,
		AgentID:     sql.NullString{String: agentID, Valid: agentID != ""},
		Name:        serviceID,
		ImageRef:    "nginx:latest",
		ImageDigest: sql.NullString{String: imageDigest, Valid: imageDigest != ""},
	})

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

	disp := dispatcher.New(agentHub, svcNoopAuditor{}, queries)
	hdl := services.New(queries, disp, nil, nil, nil, nil)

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

// An inspect is a read: it goes through the unaudited Call, so the document comes back and the
// append-only audit log is left exactly as it was.
//
// It also goes to the leader claimant, not to the row's agent_id: that column names the leader
// session whose snapshot last upserted the row, which after a leader change is a node that can no
// longer serve a manager-only inspect. The claim here is unconfirmed, which a read accepts.
func TestServiceInspect_ReturnsTheDocumentUnaudited(t *testing.T) {
	t.Parallel()

	const (
		staleAgentID = "agent-svc-former-leader"
		claimantID   = "agent-svc-inspect"
		serviceID    = "svc-inspect"
	)

	queries := setupActionDB(t, staleAgentID, serviceID, "inspected-svc", sql.NullString{})
	apitest.SeedAgent(t, queries, &db.InsertAgentParams{
		AgentID:   claimantID,
		Hostname:  "manager-host",
		SwarmRole: "manager",
	})

	agentHub := hub.New(queries, nil)
	// Environment values and a log driver's token, in the spec and the previous spec: what the
	// daemon returns and the browser must never see.
	actions := apitest.AnswerOnce(t, agentHub, claimantID, []byte(`{"ID":"svc-inspect",`+
		`"Spec":{"TaskTemplate":{"ContainerSpec":{"Env":["DB_PASSWORD=hunter2"]},`+
		`"LogDriver":{"Name":"splunk","Options":{"splunk-token":"tok","max-size":"10m"}}}},`+
		`"PreviousSpec":{"TaskTemplate":{"ContainerSpec":{"Env":["DB_PASSWORD=older"]}}}}`))

	disp := dispatcher.New(agentHub, svcNoopAuditor{}, queries)
	swarmRouter := dispatcher.NewRouter(apitest.Presence{Claimant: claimantID})
	hdl := services.New(queries, disp, swarmRouter, nil, nil, nil)

	rec := serveServiceInspect(t, hdl, serviceID)

	apitest.RequireStatus(t, rec, http.StatusOK)

	want := `{"ID":"svc-inspect",` +
		`"PreviousSpec":{"TaskTemplate":{"ContainerSpec":{"Env":["DB_PASSWORD=[redacted]"]}}},` +
		`"Spec":{"TaskTemplate":{"ContainerSpec":{"Env":["DB_PASSWORD=[redacted]"]},` +
		`"LogDriver":{"Name":"splunk","Options":{"max-size":"10m","splunk-token":"[redacted]"}}}}}`
	if rec.Body.String() != want {
		t.Errorf(
			"body = %s, want the daemon document with its secrets redacted, %s",
			rec.Body.String(),
			want,
		)
	}

	if action := <-actions; action != wire.ActionInspectService {
		t.Errorf("action = %q, want %q", action, wire.ActionInspectService)
	}

	apitest.RequireNoAuditRows(t, queries)
}

// With no connected agent claiming Swarm leadership there is no manager to ask, and the answer is
// the same 502 no_manager every other manager-only read gives — not a dispatch to the row's agent.
func TestServiceInspect_NoManager(t *testing.T) {
	t.Parallel()

	const (
		agentID   = "agent-svc-row"
		serviceID = "svc-inspect-no-manager"
	)

	queries := setupActionDB(t, agentID, serviceID, "inspected-svc", sql.NullString{})
	swarmRouter := dispatcher.NewRouter(apitest.NoSessions{})
	hdl := services.New(queries, nil, swarmRouter, nil, nil, nil)

	rec := serveServiceInspect(t, hdl, serviceID)

	apitest.RequireStatus(t, rec, http.StatusBadGateway)

	body := apitest.Decode[apitest.ActionErrorBody](t, rec)
	if body.Code != "no_manager" {
		t.Errorf("code = %q, want no_manager", body.Code)
	}
}

// The row lookup comes before routing, so an unknown service is a 404 even while a manager is
// there to ask.
func TestServiceInspect_NotFound(t *testing.T) {
	t.Parallel()

	queries := dbtest.Queries(t)
	swarmRouter := dispatcher.NewRouter(apitest.Presence{Claimant: "agent-svc-manager"})
	hdl := services.New(queries, nil, swarmRouter, nil, nil, nil)

	rec := serveServiceInspect(t, hdl, "svc-does-not-exist")

	apitest.RequireStatus(t, rec, http.StatusNotFound)
}

func serveServiceInspect(
	t *testing.T,
	hdl *services.Handler,
	serviceID string,
) *httptest.ResponseRecorder {
	t.Helper()

	router := chi.NewRouter()
	router.Get("/services/{id}/inspect", hdl.Inspect)

	ctx, cancel := context.WithTimeout(newAdminCtx(), 5*time.Second)
	defer cancel()

	req := httptest.NewRequestWithContext(
		ctx,
		http.MethodGet,
		"/services/"+serviceID+"/inspect",
		http.NoBody,
	)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	return rec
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
			UpdateState:  checkmodel.StateUpdateAvailable,
			RemoteDigest: "sha256:new",
		},
	}
	disp := dispatcher.New(agentHub, svcNoopAuditor{}, queries)
	hdl := services.New(queries, disp, nil, checker, nil, nil)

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

func TestRefreshDigest_RegistryFailure_NeverOverrideEligible(t *testing.T) {
	t.Parallel()

	states := []string{
		checkmodel.StateAuthFailed,
		checkmodel.StateForbidden,
		checkmodel.StateRegistryError,
		checkmodel.StateManifestMismatch,
	}

	for _, state := range states {
		t.Run(state, func(t *testing.T) {
			t.Parallel()

			agentID := "agent-nooverride-" + state
			serviceID := "svc-nooverride-" + state

			queries := setupActionDBWithDigest(t, agentID, serviceID, "sha256:old")
			checker := &fakeImageChecker{
				result: imagecheck.Result{
					UpdateState:  state,
					FailureClass: state,
					RemoteDigest: "",
				},
			}
			agentHub := hub.New(queries, nil)
			disp := dispatcher.New(agentHub, svcNoopAuditor{}, queries)
			hdl := services.New(queries, disp, nil, checker, nil, nil)

			router := chi.NewRouter()
			router.Post("/services/{id}/refresh-digest", hdl.RefreshDigest)

			for _, withOverride := range []bool{false, true} {
				t.Run(fmt.Sprintf("override=%v", withOverride), func(t *testing.T) {
					t.Parallel()

					ctx, cancel := context.WithTimeout(newAdminCtx(), 5*time.Second)
					defer cancel()

					req := httptest.NewRequestWithContext(
						ctx,
						http.MethodPost,
						"/services/"+serviceID+"/refresh-digest",
						http.NoBody,
					)
					if withOverride {
						req.Header.Set("X-Runhold-Override", "true")
					}

					rec := httptest.NewRecorder()
					router.ServeHTTP(rec, req)

					if rec.Code != http.StatusConflict {
						t.Errorf(
							"state=%q override=%v: status got %d, want 409",
							state,
							withOverride,
							rec.Code,
						)
					}

					var body struct {
						Code string `json:"code"`
					}

					_ = json.NewDecoder(rec.Body).Decode(&body)
					if body.Code != "not_override_eligible" {
						t.Errorf(
							"state=%q override=%v: code got %q, want %q",
							state,
							withOverride,
							body.Code,
							"not_override_eligible",
						)
					}
				})
			}
		})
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
			UpdateState:  checkmodel.StateSemverPinned,
			RemoteDigest: remoteDigest,
		},
	}
	disp := dispatcher.New(agentHub, svcNoopAuditor{}, queries)
	hdl := services.New(queries, disp, nil, checker, nil, nil)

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
			UpdateState:  checkmodel.StateMonitor,
			RemoteDigest: remoteDigest,
		},
	}
	disp := dispatcher.New(agentHub, svcNoopAuditor{}, queries)
	hdl := services.New(queries, disp, nil, checker, nil, nil)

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

func TestRefreshDigest_Override_DigestOnlyPinned_Rejected(t *testing.T) {
	t.Parallel()

	const (
		agentID   = "agent-digest-only"
		serviceID = "svc-digest-only"
	)

	queries := setupActionDBWithDigest(t, agentID, serviceID, "sha256:running")
	checker := &fakeImageChecker{
		result: imagecheck.Result{
			UpdateState:  checkmodel.StatePinned,
			FailureClass: checkmodel.FailureClassDigestOnlyPinned,
			RemoteDigest: "",
		},
	}
	hdl := services.New(queries, nil, nil, checker, nil, nil)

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
		t.Errorf("status: got %d, want 409 (digest-only pin cannot be refreshed)", rec.Code)
	}

	var body struct {
		Code string `json:"code"`
	}

	_ = json.NewDecoder(rec.Body).Decode(&body)
	if body.Code != "digest_only_pinned" {
		t.Errorf("code: got %q, want %q", body.Code, "digest_only_pinned")
	}
}

func TestRefreshDigest_FailureClass_PropagatedToHistory(t *testing.T) {
	t.Parallel()

	const (
		agentID   = "agent-refresh-hist"
		serviceID = "svc-refresh-hist"
	)

	// Use StateMonitor + override=true + empty RemoteDigest (registry unreachable).
	// The handler allows monitor overrides through the eligibility switch, then short-circuits
	// at the no_remote_digest path, which writes a history row with outcome=skipped
	// and propagates the checker's FailureClass.
	queries := setupActionDBWithDigest(t, agentID, serviceID, "sha256:running")

	checker := &fakeImageChecker{
		result: imagecheck.Result{
			UpdateState:  checkmodel.StateMonitor,
			FailureClass: "registry_timeout",
			RemoteDigest: "",
		},
	}
	hdl := services.New(queries, nil, nil, checker, nil, nil)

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

	runs, histErr := queries.ListImageUpdateRunsByTarget(context.Background(), "service", serviceID)
	if histErr != nil {
		t.Fatalf("list history: %v", histErr)
	}

	if len(runs) == 0 {
		t.Fatal("expected at least one history row")
	}

	got := runs[0]

	if !got.FailureClass.Valid || got.FailureClass.String != "registry_timeout" {
		t.Errorf("failure_class: got %v, want %q", got.FailureClass, "registry_timeout")
	}
}

func TestRefreshHistory_Decision_Applied(t *testing.T) {
	t.Parallel()

	const (
		agentID   = "agent-refresh-dec"
		serviceID = "svc-refresh-dec"
	)

	queries := setupActionDBWithDigest(t, agentID, serviceID, "sha256:old")
	agentHub := hub.New(queries, nil)
	conn := dialFakeAgent(t, agentHub, agentID)

	go func() {
		ctx := context.Background()

		var reqEnv wire.Envelope

		err := wsjson.Read(ctx, conn, &reqEnv)
		if err != nil {
			return
		}

		payload, err2 := json.Marshal(wire.ActionResultPayload{
			OperationID: reqEnv.ID,
			Status:      wire.ActionStatusSuccess,
		})
		if err2 != nil {
			t.Errorf("marshal result payload: %v", err2)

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
			UpdateState:  checkmodel.StateUpdateAvailable,
			RemoteDigest: "sha256:new",
		},
	}
	disp := dispatcher.New(agentHub, svcNoopAuditor{}, queries)
	hdl := services.New(queries, disp, nil, checker, nil, nil)

	router := chi.NewRouter()
	router.Post("/services/{id}/refresh-digest", hdl.RefreshDigest)
	router.Get("/services/{id}/refresh-history", hdl.RefreshHistory)

	refreshCtx, cancel := context.WithTimeout(newAdminCtx(), 5*time.Second)
	defer cancel()

	postReq := httptest.NewRequestWithContext(
		refreshCtx,
		http.MethodPost,
		"/services/"+serviceID+"/refresh-digest",
		http.NoBody,
	)
	postRec := httptest.NewRecorder()
	router.ServeHTTP(postRec, postReq)

	apitest.RequireStatus(t, postRec, http.StatusAccepted)

	histReq := httptest.NewRequestWithContext(
		context.Background(),
		http.MethodGet,
		"/services/"+serviceID+"/refresh-history",
		http.NoBody,
	)
	histRec := httptest.NewRecorder()
	router.ServeHTTP(histRec, histReq)

	resp := apitest.Decode[struct {
		Items []struct {
			Outcome    string  `json:"outcome"`
			Decision   string  `json:"decision"`
			TargetType string  `json:"targetType"`
			TargetID   string  `json:"targetId"`
			TargetName *string `json:"targetName"`
			ServiceID  *string `json:"serviceId"`
		} `json:"items"`
	}](t, histRec)

	if len(resp.Items) == 0 {
		t.Fatal("expected at least one history item")
	}

	item := resp.Items[0]

	// The generic identity is what the row is filed under now, and `serviceId` stays beside it for
	// the targets that have one: every existing client reads that field, and a Swarm refresh losing
	// it would break them for no gain.
	if item.TargetType != "service" || item.TargetID != serviceID {
		t.Errorf("target = %q/%q, want service/%s", item.TargetType, item.TargetID, serviceID)
	}

	if item.ServiceID == nil || *item.ServiceID != serviceID {
		t.Errorf("serviceId = %v, want %q", item.ServiceID, serviceID)
	}

	if item.TargetName == nil || *item.TargetName == "" {
		t.Error("targetName is absent; a run recorded today knows what it acted on")
	}

	if item.Outcome != "applied" {
		t.Errorf("outcome: got %q, want %q", item.Outcome, "applied")
	}

	if item.Decision != "applied" {
		t.Errorf("decision: got %q, want %q", item.Decision, "applied")
	}
}

// TestRefreshDigest_Pinned_KeepsItsAnswers: pinned states have a class of their own now, and the
// endpoint still answers each the way a client expects — a semver pin is a policy gate an override
// lifts, a digest pin has no tag to follow — without dispatching either.
func TestRefreshDigest_Pinned_KeepsItsAnswers(t *testing.T) {
	t.Parallel()

	for state, wantCode := range map[string]string{
		checkmodel.StateSemverPinned: "policy_blocked",
		checkmodel.StatePinned:       "not_eligible",
	} {
		t.Run(state, func(t *testing.T) {
			t.Parallel()

			agentID, serviceID := "agent-"+state, "svc-"+state

			queries := setupActionDBWithDigest(t, agentID, serviceID, "sha256:running")
			checker := &fakeImageChecker{result: imagecheck.Result{UpdateState: state}}
			// No dispatcher: a handler that tried to dispatch would panic rather than pass.
			hdl := services.New(queries, nil, nil, checker, nil, nil)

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

			if rec.Code != http.StatusConflict {
				t.Fatalf("status: got %d, want 409", rec.Code)
			}

			var body struct {
				Code string `json:"code"`
			}

			_ = json.NewDecoder(rec.Body).Decode(&body)

			if body.Code != wantCode {
				t.Errorf("code: got %q, want %q", body.Code, wantCode)
			}
		})
	}
}
