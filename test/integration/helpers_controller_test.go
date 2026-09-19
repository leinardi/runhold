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
	// cleanupTimeout bounds each controller cleanup step that takes a context of its own.
	cleanupTimeout = 10 * time.Second
)

// ctrlFixture is an in-process controller + HTTP client for e2e assertions.
type ctrlFixture struct {
	baseURL string
	queries *db.Queries
	client  *http.Client
}

// controllerOpts is what a test needs of a controller that differs from the defaults. It is passed
// by pointer because it embeds several config structs — config.TerminalConfig on its own is
// already heavy enough that gocritic's hugeParam has to be silenced for it — and nil means every
// default. Every flag defaults to false, so nothing is implicitly turned on and each caller states
// what it needs.
type controllerOpts struct {
	// auth is the auth configuration. nil means {Mode: none, BootstrapToken: testBootstrapToken},
	// which is passthrough admin.
	auth          *config.AuthConfig
	terminal      config.TerminalConfig
	maintenance   config.MaintenanceConfig
	notifications config.NotificationsConfig
	agents        config.AgentsConfig
	// registries, when non-empty, builds the credential store and the configured-host list a
	// credential-facing case needs.
	registries []config.RegistryConfig
	// auditor builds the Auditor the server records through. nil means audit.New(queries). It is
	// called after the DB cleanup is registered and before the server is built, so a factory that
	// registers its own t.Cleanup has it run between the two.
	auditor func(t *testing.T, queries *db.Queries) audit.Auditor

	// debugEndpoints sets RUNHOLD_DEBUG_ENDPOINTS, which gates _debug/audit (server.go) and is
	// never set in a real deployment: it lets a test generate audit rows without driving a real
	// mutating action.
	debugEndpoints bool
	// startMaintenance starts the scheduler, so /api/jobs reports a real nextRun and manual
	// triggers exercise the full wiring rather than the Runner in isolation.
	startMaintenance bool
	// startNotifications starts the notifier, so configured routes and channels deliver.
	startNotifications bool
}

// newController spins up an in-process controller backed by an in-memory SQLite DB, and returns
// the server alongside the fixture for the cases that need what no HTTP route exposes
// (StopTerminal, StartMaintenance).
func newController(t *testing.T, opts *controllerOpts) (*ctrlFixture, *server.Server) {
	t.Helper()

	if opts == nil {
		opts = &controllerOpts{}
	}

	if opts.debugEndpoints {
		t.Setenv("RUNHOLD_DEBUG_ENDPOINTS", "true")
	}

	sqlDB, err := db.Open(t.Context(), ":memory:")
	require.NoError(t, err, "open in-memory DB")
	t.Cleanup(func() { _ = sqlDB.Close() })

	err = db.Migrate(t.Context(), sqlDB)
	require.NoError(t, err, "migrate DB")

	queries := db.New(sqlDB)

	auditor := audit.New(queries)
	if opts.auditor != nil {
		auditor = opts.auditor(t, queries)
	}

	authCfg := config.AuthConfig{Mode: config.AuthModeNone, BootstrapToken: testBootstrapToken}
	if opts.auth != nil {
		authCfg = *opts.auth
	}

	var credStore *registry.CredentialStore

	if len(opts.registries) > 0 {
		credStore, err = registry.NewCredentialStore(opts.registries)
		require.NoError(t, err, "build the credential store")
	}

	srv := server.New(
		&config.Config{
			Auth:          authCfg,
			Terminal:      opts.terminal,
			Maintenance:   opts.maintenance,
			Inventory:     config.InventoryConfig{CompletenessStaleAfter: time.Minute},
			Resources:     config.ResourcesConfig{ReclaimCandidateAfter: time.Hour},
			Notifications: opts.notifications,
			Agents:        opts.agents,
			Registries:    opts.registries,
		},
		auditor,
		queries,
		registry.New(credStore, 0),
	)

	// Registered before testSrv.Close so t.Cleanup runs them after it (LIFO), and after the DB's
	// own cleanup so they run before it. The resulting order is: agent cancel (registered later
	// still, by launchAgent), testSrv.Close, drain, terminal stop, DB close.
	//
	// It has to be this order. A session's teardown — the offline status write, the compose
	// capability clear, the log-stream cleanup and the terminal-sink disconnects that queue a
	// terminal.end audit record — runs in the hijacked WebSocket handler goroutine, and
	// httptest.Server.Close does not wait for hijacked connections. Without the drain, all of that
	// races sqlDB.Close and surfaces as "sql: database is closed" warnings and lost audit records.
	//
	// testSrv.Close still goes first: ConnectHandler authenticates (a DB read) before
	// websocket.Accept, so an agent redial in flight is not yet drainable. Close refuses new
	// connections and waits for every non-hijacked handler to return, which closes that window;
	// the drain then covers the hijacked ones. StopTerminal runs after the drain so every sink
	// disconnect has already fired and Manager.Close's audit drain covers the terminal.end records
	// it produces. Each cleanup builds its own context: t.Context() is already canceled by the time
	// cleanups run.
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), cleanupTimeout)
		defer cancel()

		srv.StopTerminal(ctx)
	})

	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), cleanupTimeout)
		defer cancel()

		drainErr := srv.DrainAgentSessions(ctx)
		if drainErr != nil {
			t.Logf("cleanup: drain agent sessions: %v", drainErr)
		}
	})

	testSrv := httptest.NewServer(srv.Handler())
	t.Cleanup(testSrv.Close)

	// Registered after the server's own cleanup so t.Cleanup runs them LIFO: notifications stop
	// first, then maintenance, then the server, then the drain, the terminal manager and the DB.
	if opts.startMaintenance {
		srv.StartMaintenance(context.Background())
		t.Cleanup(func() {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()

			srv.StopMaintenance(ctx)
		})
	}

	if opts.startNotifications {
		srv.StartNotifications(context.Background())
		t.Cleanup(func() {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()

			srv.StopNotifications(ctx)
		})
	}

	return &ctrlFixture{
		baseURL: testSrv.URL,
		queries: queries,
		client:  testSrv.Client(),
	}, srv
}

// newSessionController builds a controller with two admin API tokens: ownership is per identity,
// and the not_owner path cannot be exercised at all with a single fixed identity.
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

	return newController(t, &controllerOpts{
		auth: &config.AuthConfig{
			BootstrapToken: testBootstrapToken,
			Mode:           config.AuthModeAPITokens,
			APITokens: []config.APITokenAuthConfig{
				{Name: sessionOwnerActor, Role: "admin", TokenFile: ownerFile},
				{Name: sessionOtherActor, Role: "admin", TokenFile: otherFile},
			},
		},
		terminal: termCfg,
	})
}

// enroll enrolls an agent under testBootstrapToken -- the only bootstrap token any case enrolls
// with -- and returns the agentId and raw token.
func (fix *ctrlFixture) enroll(t *testing.T, hostname string) (agentID, rawToken string) {
	t.Helper()

	body := map[string]string{
		"hostname":      hostname,
		"os":            "linux",
		"arch":          "amd64",
		"engineVersion": "27.0.0",
		"swarmRole":     "manager",
	}

	var resp enrollResult

	fix.postEnroll(t, testBootstrapToken, body, http.StatusCreated, &resp)

	return resp.AgentID, resp.AgentToken
}

// enrollResult is the body of a successful enrollment.
type enrollResult struct {
	AgentID    string `json:"agentId"`
	AgentToken string `json:"agentToken"`
}

// postEnroll POSTs an enrollment body with bootstrapToken as the bearer token, asserts the status
// and optionally decodes the response.
func (fix *ctrlFixture) postEnroll(
	t *testing.T,
	bootstrapToken string,
	body map[string]string,
	wantStatus int,
	out any,
) {
	t.Helper()

	data, err := json.Marshal(body)
	require.NoError(t, err)

	req, err := http.NewRequestWithContext(
		t.Context(),
		http.MethodPost,
		fix.baseURL+"/api/agents/enroll",
		bytes.NewReader(data),
	)
	require.NoError(t, err)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+bootstrapToken)

	resp, err := fix.client.Do(req)
	require.NoError(t, err, "POST /api/agents/enroll")

	defer func() { _ = resp.Body.Close() }()

	assert.Equal(t, wantStatus, resp.StatusCode, "POST /api/agents/enroll")

	if out != nil && resp.StatusCode == wantStatus {
		require.NoError(t, json.NewDecoder(resp.Body).Decode(out), "decode enroll response")
	}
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
func (fix *ctrlFixture) request(
	t *testing.T,
	method, path string,
	reqBody any,
) (status int, body []byte) {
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

	body, err = io.ReadAll(resp.Body)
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
