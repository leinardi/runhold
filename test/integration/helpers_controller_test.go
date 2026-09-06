//go:build integration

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

package integration_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/leinardi/runhold/internal/audit"
	"github.com/leinardi/runhold/internal/config"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/registry"
	"github.com/leinardi/runhold/internal/server"
)

const (
	testBootstrapToken = "e2e-bootstrap-token"
	inventoryWait      = 30 * time.Second
	inventoryTick      = 500 * time.Millisecond
)

// ctrlFixture is an in-process controller + HTTP client for e2e assertions.
type ctrlFixture struct {
	baseURL string
	queries *db.Queries
	client  *http.Client
}

// newController spins up an in-process controller backed by an in-memory SQLite DB.
// Auth mode is empty (passthrough admin) so all routes are accessible.
func newController(t *testing.T, bootstrapTok string) *ctrlFixture {
	t.Helper()

	return newControllerWithAgents(t, bootstrapTok, config.AgentsConfig{})
}

// newControllerWithAgents is newController with an explicit agent-liveness configuration, for the
// tests that need a probe cadence they can observe inside a test's lifetime rather than the
// 30-second default.
func newControllerWithAgents(
	t *testing.T,
	bootstrapTok string,
	agentsCfg config.AgentsConfig,
) *ctrlFixture {
	t.Helper()

	// _debug/audit is gated behind this env var (server.go) and never set in a real deployment;
	// e2e tests need it to generate audit rows without driving a real mutating action.
	t.Setenv("RUNHOLD_DEBUG_ENDPOINTS", "true")

	sqlDB, err := db.Open(t.Context(), ":memory:")
	require.NoError(t, err, "open in-memory DB")
	t.Cleanup(func() { _ = sqlDB.Close() })

	err = db.Migrate(t.Context(), sqlDB)
	require.NoError(t, err, "migrate DB")

	queries := db.New(sqlDB)
	auditor := audit.New(queries)

	authCfg := config.AuthConfig{BootstrapToken: bootstrapTok}
	srv := server.New(
		config.ServerConfig{},
		authCfg,
		config.ImageConfig{},
		config.TerminalConfig{},
		config.MaintenanceConfig{},
		config.InventoryConfig{CompletenessStaleAfter: time.Minute},
		config.ResourcesConfig{ReclaimCandidateAfter: time.Hour},
		config.NotificationsConfig{},
		config.MetricsConfig{},
		agentsCfg,
		config.TelemetryConfig{},
		nil,
		auditor,
		queries,
		registry.New(nil, 0),
	)

	testSrv := httptest.NewServer(srv.Handler())
	t.Cleanup(testSrv.Close)

	return &ctrlFixture{
		baseURL: testSrv.URL,
		queries: queries,
		client:  testSrv.Client(),
	}
}

// newControllerWithTerminal spins up an in-process controller with passthrough-admin auth
// (like newController) but an explicit TerminalConfig, since newController hardcodes a
// disabled/zero-value one.
func newControllerWithTerminal(t *testing.T, termCfg config.TerminalConfig) *ctrlFixture {
	t.Helper()

	sqlDB, err := db.Open(t.Context(), ":memory:")
	require.NoError(t, err, "open in-memory DB")
	t.Cleanup(func() { _ = sqlDB.Close() })

	err = db.Migrate(t.Context(), sqlDB)
	require.NoError(t, err, "migrate DB")

	queries := db.New(sqlDB)
	auditor := audit.New(queries)

	authCfg := config.AuthConfig{BootstrapToken: testBootstrapToken}
	srv := server.New(
		config.ServerConfig{},
		authCfg,
		config.ImageConfig{},
		termCfg,
		config.MaintenanceConfig{},
		config.InventoryConfig{CompletenessStaleAfter: time.Minute},
		config.ResourcesConfig{ReclaimCandidateAfter: time.Hour},
		config.NotificationsConfig{},
		config.MetricsConfig{},
		config.AgentsConfig{},
		config.TelemetryConfig{},
		nil,
		auditor,
		queries,
		registry.New(nil, 0),
	)

	testSrv := httptest.NewServer(srv.Handler())
	t.Cleanup(testSrv.Close)

	return &ctrlFixture{
		baseURL: testSrv.URL,
		queries: queries,
		client:  testSrv.Client(),
	}
}

// newMaintenanceController spins up an in-process controller like newController, but with a
// caller-supplied MaintenanceConfig and its scheduler started — so /api/jobs reports a real
// nextRun and manual job triggers exercise the full v0.4a wiring (server.New + StartMaintenance),
// not just the Runner in isolation.
func newMaintenanceController(
	t *testing.T,
	bootstrapTok string,
	maintCfg config.MaintenanceConfig,
) (*ctrlFixture, *server.Server) {
	t.Helper()

	return newMaintenanceControllerWithNotifications(
		t, bootstrapTok, maintCfg, config.NotificationsConfig{},
	)
}

// newMaintenanceControllerWithNotifications is newMaintenanceController plus a caller-supplied
// NotificationsConfig, so a test can also exercise the v0.4c notifier (routes + channels) wired
// into the same real server.New + StartMaintenance path.
func newMaintenanceControllerWithNotifications(
	t *testing.T,
	bootstrapTok string,
	maintCfg config.MaintenanceConfig,
	notifCfg config.NotificationsConfig,
) (*ctrlFixture, *server.Server) {
	t.Helper()

	sqlDB, err := db.Open(t.Context(), ":memory:")
	require.NoError(t, err, "open in-memory DB")
	t.Cleanup(func() { _ = sqlDB.Close() })

	err = db.Migrate(t.Context(), sqlDB)
	require.NoError(t, err, "migrate DB")

	queries := db.New(sqlDB)
	auditor := audit.New(queries)

	authCfg := config.AuthConfig{BootstrapToken: bootstrapTok}
	srv := server.New(
		config.ServerConfig{},
		authCfg,
		config.ImageConfig{},
		config.TerminalConfig{},
		maintCfg,
		config.InventoryConfig{CompletenessStaleAfter: time.Minute},
		config.ResourcesConfig{ReclaimCandidateAfter: time.Hour},
		notifCfg,
		config.MetricsConfig{},
		config.AgentsConfig{},
		config.TelemetryConfig{},
		nil,
		auditor,
		queries,
		registry.New(nil, 0),
	)

	testSrv := httptest.NewServer(srv.Handler())
	t.Cleanup(testSrv.Close)

	srv.StartMaintenance(context.Background())
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		srv.StopMaintenance(ctx)
	})

	srv.StartNotifications(context.Background())
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		srv.StopNotifications(ctx)
	})

	return &ctrlFixture{baseURL: testSrv.URL, queries: queries, client: testSrv.Client()}, srv
}

// newControllerWithRegistries is newController with configured registry credentials, which is what
// a credential-facing case needs and no other fixture provides.
func newControllerWithRegistries(
	t *testing.T,
	registries []config.RegistryConfig,
) *ctrlFixture {
	t.Helper()

	sqlDB, err := db.Open(t.Context(), ":memory:")
	require.NoError(t, err, "open in-memory DB")
	t.Cleanup(func() { _ = sqlDB.Close() })

	err = db.Migrate(t.Context(), sqlDB)
	require.NoError(t, err, "migrate DB")

	queries := db.New(sqlDB)

	credStore, err := registry.NewCredentialStore(registries)
	require.NoError(t, err, "build the credential store")

	hosts := make([]string, 0, len(registries))
	for _, reg := range registries {
		hosts = append(hosts, reg.Host)
	}

	srv := server.New(
		config.ServerConfig{},
		config.AuthConfig{BootstrapToken: testBootstrapToken},
		config.ImageConfig{},
		config.TerminalConfig{},
		config.MaintenanceConfig{},
		config.InventoryConfig{CompletenessStaleAfter: time.Minute},
		config.ResourcesConfig{ReclaimCandidateAfter: time.Hour},
		config.NotificationsConfig{},
		config.MetricsConfig{},
		config.AgentsConfig{},
		config.TelemetryConfig{},
		hosts,
		audit.New(queries),
		queries,
		registry.New(credStore, 0),
	)

	testSrv := httptest.NewServer(srv.Handler())
	t.Cleanup(testSrv.Close)

	return &ctrlFixture{
		baseURL: testSrv.URL,
		queries: queries,
		client:  testSrv.Client(),
	}
}

// newSessionController builds a controller with two admin API tokens and returns the server itself
// alongside the fixture: the shutdown subtest needs StopTerminal, which no HTTP route exposes.
//
//nolint:gocritic // hugeParam: by-value config mirrors server.New and every other test fixture
func newSessionController(
	t *testing.T,
	termCfg config.TerminalConfig,
) (*ctrlFixture, *server.Server) {
	t.Helper()

	ownerFile := filepath.Join(t.TempDir(), "owner.token")
	otherFile := filepath.Join(t.TempDir(), "other.token")
	require.NoError(t, os.WriteFile(ownerFile, []byte(sessionOwnerToken), 0o600))
	require.NoError(t, os.WriteFile(otherFile, []byte(sessionOtherToken), 0o600))

	sqlDB, err := db.Open(t.Context(), ":memory:")
	require.NoError(t, err, "open in-memory DB")
	t.Cleanup(func() { _ = sqlDB.Close() })

	require.NoError(t, db.Migrate(t.Context(), sqlDB), "migrate DB")

	queries := db.New(sqlDB)
	authCfg := config.AuthConfig{
		BootstrapToken: testBootstrapToken,
		Mode:           config.AuthModeAPITokens,
		APITokens: []config.APITokenAuthConfig{
			{Name: sessionOwnerActor, Role: "admin", TokenFile: ownerFile},
			{Name: sessionOtherActor, Role: "admin", TokenFile: otherFile},
		},
	}

	srv := server.New(
		config.ServerConfig{},
		authCfg,
		config.ImageConfig{},
		termCfg,
		config.MaintenanceConfig{},
		config.InventoryConfig{CompletenessStaleAfter: time.Minute},
		config.ResourcesConfig{ReclaimCandidateAfter: time.Hour},
		config.NotificationsConfig{},
		config.MetricsConfig{},
		config.AgentsConfig{},
		config.TelemetryConfig{},
		nil,
		audit.New(queries),
		queries,
		registry.New(nil, 0),
	)

	testSrv := httptest.NewServer(srv.Handler())
	t.Cleanup(testSrv.Close)

	return &ctrlFixture{
		baseURL: testSrv.URL,
		queries: queries,
		client:  testSrv.Client(),
	}, srv
}

// enroll enrolls an agent and returns the agentId and raw token.
func (fix *ctrlFixture) enroll(
	t *testing.T,
	bootstrapTok, hostname string,
) (agentID, rawToken string) {
	t.Helper()

	body := map[string]string{
		"bootstrapToken": bootstrapTok,
		"hostname":       hostname,
		"os":             "linux",
		"arch":           "amd64",
		"engineVersion":  "27.0.0",
		"swarmRole":      "manager",
	}

	var resp struct {
		AgentID string `json:"agentId"`
		Token   string `json:"token"`
	}

	fix.mustPost(t, "/api/agents/enroll", body, http.StatusCreated, &resp)

	return resp.AgentID, resp.Token
}

// mustPost POSTs JSON, asserts status, and optionally decodes the response.
func (fix *ctrlFixture) mustPost(t *testing.T, path string, body any, wantStatus int, out any) {
	t.Helper()

	data, err := json.Marshal(body)
	require.NoError(t, err)

	req, err := http.NewRequestWithContext(
		t.Context(),
		http.MethodPost,
		fix.baseURL+path,
		bytes.NewReader(data),
	)
	require.NoError(t, err)
	req.Header.Set("Content-Type", "application/json")

	resp, err := fix.client.Do(req)
	require.NoError(t, err, "POST %s", path)
	defer func() { _ = resp.Body.Close() }()

	assert.Equal(t, wantStatus, resp.StatusCode, "POST %s", path)

	if out != nil && resp.StatusCode == wantStatus {
		require.NoError(t, json.NewDecoder(resp.Body).Decode(out), "decode POST %s response", path)
	}
}

// get GETs the path and returns the status code; decodes into out if non-nil and 200.
func (fix *ctrlFixture) get(t *testing.T, path string, out any) int {
	t.Helper()

	req, err := http.NewRequestWithContext(
		t.Context(),
		http.MethodGet,
		fix.baseURL+path,
		http.NoBody,
	)
	require.NoError(t, err)

	resp, err := fix.client.Do(req)
	require.NoError(t, err, "GET %s", path)
	defer func() { _ = resp.Body.Close() }()

	if out != nil && resp.StatusCode == http.StatusOK {
		require.NoError(t, json.NewDecoder(resp.Body).Decode(out), "decode GET %s response", path)
	}

	return resp.StatusCode
}

// request performs an arbitrary HTTP request and returns status + body bytes.
func (fix *ctrlFixture) request(t *testing.T, method, path string, reqBody any) (int, []byte) {
	t.Helper()

	var bodyReader io.Reader = http.NoBody
	if reqBody != nil {
		data, err := json.Marshal(reqBody)
		require.NoError(t, err)
		bodyReader = bytes.NewReader(data)
	}

	req, err := http.NewRequestWithContext(t.Context(), method, fix.baseURL+path, bodyReader)
	require.NoError(t, err)
	if reqBody != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := fix.client.Do(req)
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()

	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)

	return resp.StatusCode, body
}

// requestWithToken performs an HTTP request with a Bearer token.
func requestWithToken(t *testing.T, client *http.Client, baseURL, method, path, token string) int {
	t.Helper()

	req, err := http.NewRequestWithContext(t.Context(), method, baseURL+path, http.NoBody)
	require.NoError(t, err)
	req.Header.Set("Authorization", "Bearer "+token)

	resp, err := client.Do(req)
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()

	return resp.StatusCode
}

// poll calls fn repeatedly until it returns true or the timeout expires.
func poll(t *testing.T, timeout time.Duration, fn func() bool) bool {
	t.Helper()

	deadline := time.Now().Add(timeout)

	for time.Now().Before(deadline) {
		if fn() {
			return true
		}

		time.Sleep(inventoryTick)
	}

	return false
}
