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
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/leinardi/runhold/internal/agent/collector"
	"github.com/leinardi/runhold/internal/agent/dockerhealth"
	"github.com/leinardi/runhold/internal/agent/executor"
	"github.com/leinardi/runhold/internal/agent/logstream"
	"github.com/leinardi/runhold/internal/agent/termsession"
	"github.com/leinardi/runhold/internal/audit"
	"github.com/leinardi/runhold/internal/config"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/dockerclient"
	"github.com/leinardi/runhold/internal/registry"
	"github.com/leinardi/runhold/internal/server"
	agentTransport "github.com/leinardi/runhold/internal/transport/agent"
	"github.com/leinardi/runhold/internal/transport/wire"
	"github.com/leinardi/runhold/test/integration/fixtures"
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

// launchAgent runs an agent goroutine against the given controller URL and Docker host.
// The agent runs until t.Cleanup cancels its context.
// launchAgent starts an in-process agent against dockerHost and returns a stop function.
//
// The returned func is what lets a test observe what happens when an agent goes away — the v0.6
// coverage model turns on exactly that transition. Cleanup still cancels, so a test that ignores
// the return value behaves as before, and calling it twice is harmless.
func launchAgent(
	t *testing.T,
	controllerURL, agentID, rawToken, dockerHost string,
) context.CancelFunc {
	t.Helper()

	// Protocol version 0 on purpose: this fixture publishes no Compose declarations, and
	// wire.ProtocolVersion (>= ProtocolVersionComposeDeclarations) is a promise that it does — one
	// the consumers coverage algorithm reads as a broken promise rather than as an old agent,
	// turning every network and volume verdict on this agent into "unknown". A fixture advertises
	// only what it backs; see launchAgentAtProtocol for the tests that need a higher version.
	return launchAgentAtProtocol(t, controllerURL, agentID, rawToken, dockerHost, 0)
}

// launchAgentAtProtocol is launchAgent with an explicit advertised protocol version, for the tests
// whose subject is a version-gated behavior.
func launchAgentAtProtocol(
	t *testing.T,
	controllerURL, agentID, rawToken, dockerHost string,
	protocolVersion int,
) context.CancelFunc {
	t.Helper()

	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)

	dockerCli, err := dockerclient.NewWithHost(dockerHost)
	require.NoError(t, err, "agent docker client")
	t.Cleanup(func() { _ = dockerCli.Close() })

	info, err := dockerCli.Info(ctx)
	require.NoError(t, err, "agent docker info")

	hello := &wire.HelloPayload{
		Hostname:        info.Hostname,
		OS:              info.OS,
		Arch:            info.Arch,
		EngineVersion:   info.EngineVersion,
		SwarmRole:       info.SwarmRole,
		DockerAvailable: true,
		ProtocolVersion: protocolVersion,
	}

	probe := dockerhealth.New(dockerCli)
	go probe.Run(ctx)

	coll := collector.New(dockerCli, probe)
	exec := executor.New(dockerCli, coll.TriggerRefresh)
	logMgr := logstream.New(dockerCli)
	termMgr := termsession.New(dockerCli)

	agentClient := agentTransport.New(
		controllerURL,
		agentID,
		rawToken,
		hello,
		probe,
		coll,
		exec,
		logMgr,
		termMgr,
		nil,
	)
	go agentClient.Run(ctx)

	return cancel
}

// launchAgentPerNode enrolls and launches one agent for every node of the shared cluster, then
// waits until the controller reports every node bound to an agent.
//
// A test needs this when it acts on nodes rather than on one Docker host: nodes.agent_id is derived
// from the agent_node_bindings mapping, where an agent claims only the Swarm node it is itself
// running on (hub.upsertNode, node_binding.go). A single manager agent therefore leaves the worker
// nodes it reports with no agent at all, and any node-scoped dispatch to them fails.
func launchAgentPerNode(t *testing.T, fix *ctrlFixture) {
	t.Helper()

	for _, node := range cluster.Nodes {
		agentID, rawToken := fix.enroll(t, testBootstrapToken, node.Name)
		launchAgent(t, fix.baseURL, agentID, rawToken, node.DockerHost)
	}

	bound := poll(t, inventoryWait, func() bool {
		var result []struct {
			AgentID *string `json:"agentId"`
		}

		fix.get(t, "/api/nodes", &result)

		if len(result) < len(cluster.Nodes) {
			return false
		}

		for idx := range result {
			if result[idx].AgentID == nil {
				return false
			}
		}

		return true
	})
	require.True(
		t,
		bound,
		"every one of the %d cluster nodes must be bound to an agent within %s",
		len(cluster.Nodes),
		inventoryWait,
	)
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

// --- Tests ---

// TestE2E_Healthz verifies that controller health endpoints respond correctly.
func TestE2E_Healthz(t *testing.T) {
	requireCluster(t)

	fix := newController(t, testBootstrapToken)

	assert.Equal(t, http.StatusOK, fix.get(t, "/healthz", nil))
	assert.Equal(t, http.StatusOK, fix.get(t, "/readyz", nil))
}

// TestE2E_Enrollment covers the enrollment lifecycle.
func TestE2E_Enrollment(t *testing.T) {
	requireCluster(t)

	fix := newController(t, testBootstrapToken)

	t.Run("valid_enroll_succeeds", func(subT *testing.T) {
		agentID, token := fix.enroll(subT, testBootstrapToken, "node-enroll-1")

		assert.NotEmpty(subT, agentID)
		assert.NotEmpty(subT, token)
	})

	t.Run("wrong_token_rejected", func(subT *testing.T) {
		body := map[string]string{
			"bootstrapToken": "wrong",
			"hostname":       "bad-node",
			"os":             "linux",
			"arch":           "amd64",
			"engineVersion":  "27.0.0",
			"swarmRole":      "worker",
		}

		fix.mustPost(subT, "/api/agents/enroll", body, http.StatusUnauthorized, nil)
	})

	t.Run("duplicate_hostname_reenrolls", func(subT *testing.T) {
		firstAgentID, firstToken := fix.enroll(subT, testBootstrapToken, "dup-node")

		body := map[string]string{
			"bootstrapToken": testBootstrapToken,
			"hostname":       "dup-node",
			"os":             "linux",
			"arch":           "amd64",
			"engineVersion":  "27.0.0",
			"swarmRole":      "manager",
		}

		var resp struct {
			AgentID string `json:"agentId"`
			Token   string `json:"token"`
		}

		fix.mustPost(subT, "/api/agents/enroll", body, http.StatusCreated, &resp)
		assert.Equal(subT, firstAgentID, resp.AgentID)
		assert.NotEmpty(subT, resp.Token)
		assert.NotEqual(subT, firstToken, resp.Token)
	})
}

// TestE2E_Auth exercises viewer and admin RBAC with api_tokens mode.
func TestE2E_Auth(t *testing.T) {
	requireCluster(t)

	viewerTokFile := t.TempDir() + "/viewer.token"
	adminTokFile := t.TempDir() + "/admin.token"

	require.NoError(t, os.WriteFile(viewerTokFile, []byte("viewer-tok"), 0o600))
	require.NoError(t, os.WriteFile(adminTokFile, []byte("admin-tok"), 0o600))

	sqlDB, err := db.Open(t.Context(), ":memory:")
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqlDB.Close() })

	err = db.Migrate(t.Context(), sqlDB)
	require.NoError(t, err)

	queries := db.New(sqlDB)
	auditor := audit.New(queries)

	authCfg := config.AuthConfig{
		BootstrapToken: testBootstrapToken,
		Mode:           config.AuthModeAPITokens,
		APITokens: []config.APITokenAuthConfig{
			{Name: "viewer", Role: "viewer", TokenFile: viewerTokFile},
			{Name: "admin", Role: "admin", TokenFile: adminTokFile},
		},
	}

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
		config.AgentsConfig{},
		config.TelemetryConfig{},
		nil,
		auditor,
		queries,
		registry.New(nil, 0),
	)
	testSrv := httptest.NewServer(srv.Handler())
	t.Cleanup(testSrv.Close)

	cli := testSrv.Client()
	baseURL := testSrv.URL

	t.Run("viewer_can_list_agents", func(subT *testing.T) {
		status := requestWithToken(subT, cli, baseURL, http.MethodGet, "/api/agents", "viewer-tok")
		assert.Equal(subT, http.StatusOK, status)
	})

	t.Run("viewer_cannot_restart_service", func(subT *testing.T) {
		status := requestWithToken(
			subT,
			cli,
			baseURL,
			http.MethodPost,
			"/api/services/fake-svc/restart",
			"viewer-tok",
		)
		assert.Equal(subT, http.StatusForbidden, status)
	})

	t.Run("admin_restart_unknown_returns_404", func(subT *testing.T) {
		status := requestWithToken(
			subT,
			cli,
			baseURL,
			http.MethodPost,
			"/api/services/fake-svc/restart",
			"admin-tok",
		)
		assert.Equal(subT, http.StatusNotFound, status)
	})

	t.Run("no_token_returns_401", func(subT *testing.T) {
		req, reqErr := http.NewRequestWithContext(
			subT.Context(),
			http.MethodGet,
			baseURL+"/api/agents",
			http.NoBody,
		)
		require.NoError(subT, reqErr)

		resp, respErr := cli.Do(req)
		require.NoError(subT, respErr)
		defer func() { _ = resp.Body.Close() }()

		assert.Equal(subT, http.StatusUnauthorized, resp.StatusCode)
	})
}

// TestE2E_InventoryAndAudit verifies that an agent connects, sends inventory,
// and the audit endpoints reflect recorded events.
func TestE2E_InventoryAndAudit(t *testing.T) {
	requireCluster(t)

	fix := newController(t, testBootstrapToken)

	agentID, rawToken := fix.enroll(t, testBootstrapToken, cluster.Manager.Name)
	launchAgent(t, fix.baseURL, agentID, rawToken, cluster.Manager.DockerHost)

	// Wait for the agent to appear in /api/agents.
	agentUp := poll(t, inventoryWait, func() bool {
		var result []map[string]any

		fix.get(t, "/api/agents", &result)

		return len(result) > 0
	})

	require.True(t, agentUp, "agent must appear in /api/agents within %s", inventoryWait)

	t.Run("nodes_populated", func(subT *testing.T) {
		ok := poll(subT, inventoryWait, func() bool {
			var result []map[string]any

			fix.get(subT, "/api/nodes", &result)

			return len(result) > 0
		})

		assert.True(subT, ok, "nodes inventory must be populated")
	})

	t.Run("audit_list_after_debug_event", func(subT *testing.T) {
		status, _ := fix.request(subT, http.MethodPost, "/api/_debug/audit", nil)
		require.Equal(subT, http.StatusCreated, status, "debug audit write")

		var result struct {
			Events []struct {
				OperationID string `json:"operationId"`
			} `json:"events"`
			Meta struct {
				Total int `json:"total"`
			} `json:"meta"`
		}

		fix.get(subT, "/api/audit", &result)
		assert.Greater(subT, result.Meta.Total, 0)
	})

	t.Run("audit_get_by_operation_id", func(subT *testing.T) {
		// Record one more debug event so we have something to fetch.
		status, _ := fix.request(subT, http.MethodPost, "/api/_debug/audit", nil)
		require.Equal(subT, http.StatusCreated, status)

		var listResult struct {
			Events []struct {
				OperationID string `json:"operationId"`
			} `json:"events"`
		}

		fix.get(subT, "/api/audit", &listResult)
		require.NotEmpty(subT, listResult.Events)

		opID := listResult.Events[0].OperationID
		status = fix.get(subT, "/api/audit/"+opID, nil)
		assert.Equal(subT, http.StatusOK, status, "GET /api/audit/%s", opID)
	})

	t.Run("audit_not_found_returns_404", func(subT *testing.T) {
		status := fix.get(subT, "/api/audit/nonexistent-op-id", nil)
		assert.Equal(subT, http.StatusNotFound, status)
	})

	t.Run("audit_filter_by_actor", func(subT *testing.T) {
		var result struct {
			Events []map[string]any `json:"events"`
			Meta   struct {
				Total int `json:"total"`
			} `json:"meta"`
		}

		fix.get(subT, "/api/audit?actor=debug", &result)
		// The debug endpoint writes actor="debug"; ensure filter works.
		for _, evt := range result.Events {
			assert.Equal(subT, "debug", evt["actor"])
		}
	})
}

// TestE2E_InventoryRead verifies that all inventory list endpoints return 200.
func TestE2E_InventoryRead(t *testing.T) {
	requireCluster(t)

	fix := newController(t, testBootstrapToken)

	endpoints := []string{
		"/api/nodes",
		"/api/services",
		"/api/tasks",
		"/api/containers",
		"/api/networks",
		"/api/volumes",
		"/api/configs",
		"/api/secrets",
	}

	for _, ep := range endpoints {
		ep := ep
		t.Run(fmt.Sprintf("GET_%s_returns_200", ep), func(subT *testing.T) {
			status := fix.get(subT, ep, nil)
			assert.Equal(subT, http.StatusOK, status)
		})
	}
}

// TestE2E_Mutations verifies that a service restart is dispatched to a live
// agent and that a corresponding audit row is created and retrievable via the API.
func TestE2E_Mutations(t *testing.T) {
	requireCluster(t)

	fix := newController(t, testBootstrapToken)
	dockerServiceID := fixtures.DeployNginxReplicated(t, cluster)
	agentID, rawToken := fix.enroll(t, testBootstrapToken, cluster.Manager.Name)
	launchAgent(t, fix.baseURL, agentID, rawToken, cluster.Manager.DockerHost)

	// Wait for the agent to appear.
	agentUp := poll(t, inventoryWait, func() bool {
		var result []map[string]any

		fix.get(t, "/api/agents", &result)

		return len(result) > 0
	})
	require.True(t, agentUp, "agent must appear in /api/agents within %s", inventoryWait)

	// Wait for the deployed Swarm service to appear in inventory.
	svcFound := poll(t, inventoryWait, func() bool {
		var result struct {
			Items []struct {
				ServiceID string `json:"serviceId"`
			} `json:"items"`
		}

		fix.get(t, "/api/services", &result)

		for _, item := range result.Items {
			if item.ServiceID == dockerServiceID {
				return true
			}
		}

		return false
	})
	require.True(
		t,
		svcFound,
		"service %s must appear in /api/services within %s",
		dockerServiceID,
		inventoryWait,
	)

	t.Run("service_restart_returns_202_and_creates_audit", func(subT *testing.T) {
		var accepted struct {
			OperationID string `json:"operationId"`
			Status      string `json:"status"`
		}

		fix.mustPost(
			subT,
			"/api/services/"+dockerServiceID+"/restart",
			nil,
			http.StatusAccepted,
			&accepted,
		)
		assert.NotEmpty(subT, accepted.OperationID, "operationId must be set in 202 response")
		assert.Equal(subT, "accepted", accepted.Status)

		// Dispatcher writes the audit row synchronously before returning 202.
		var auditRow map[string]any
		auditStatus := fix.get(subT, "/api/audit/"+accepted.OperationID, &auditRow)
		require.Equal(
			subT,
			http.StatusOK,
			auditStatus,
			"audit row for operation %s must exist",
			accepted.OperationID,
		)
		assert.Equal(subT, "service.restart", auditRow["action"])
	})
}

// TestE2E_ProtectLabel verifies that the protect-label and swarm-managed guards
// return 409 before any dispatch reaches the agent.
func TestE2E_ProtectLabel(t *testing.T) {
	requireCluster(t)

	fix := newController(t, testBootstrapToken)

	t.Run("service_remove_blocked_by_protect_label", func(subT *testing.T) {
		realAgentID, _ := fix.enroll(subT, testBootstrapToken, "protect-svc-node")
		upsertErr := fix.queries.UpsertService(subT.Context(), &db.UpsertServiceParams{
			ServiceID:   "svc-protect-001",
			AgentID:     sql.NullString{String: realAgentID, Valid: true},
			Name:        "protected-svc",
			Mode:        "replicated",
			ImageRef:    "nginx:alpine",
			CollectedAt: time.Now().UTC().Format(time.RFC3339),
			Labels:      sql.NullString{String: `{"runhold.prune.protect":"true"}`, Valid: true},
		})
		require.NoError(subT, upsertErr, "upsert protected service")

		status, body := fix.request(subT, http.MethodDelete, "/api/services/svc-protect-001", nil)
		assert.Equal(
			subT,
			http.StatusConflict,
			status,
			"DELETE protected service: %s",
			string(body),
		)
	})

	t.Run("swarm_managed_container_stop_returns_409", func(subT *testing.T) {
		realAgentID, _ := fix.enroll(subT, testBootstrapToken, "protect-ctr-node")
		upsertErr := fix.queries.UpsertContainer(subT.Context(), &db.UpsertContainerParams{
			ContainerID:  "ctr-swarm-001",
			AgentID:      sql.NullString{String: realAgentID, Valid: true},
			Name:         "swarm-ctr",
			ImageRef:     "nginx:alpine",
			Status:       "running",
			RestartCount: 0,
			CollectedAt:  time.Now().UTC().Format(time.RFC3339),
			Labels: sql.NullString{
				String: `{"com.docker.swarm.service.id":"svc-abc"}`,
				Valid:  true,
			},
			SwarmServiceID: sql.NullString{String: "svc-abc", Valid: true},
		})
		require.NoError(subT, upsertErr, "upsert swarm-managed container")

		status, body := fix.request(
			subT,
			http.MethodPost,
			"/api/containers/ctr-swarm-001/stop",
			nil,
		)
		assert.Equal(
			subT,
			http.StatusConflict,
			status,
			"POST swarm container stop: %s",
			string(body),
		)
	})
}

// TestE2E_Stream verifies that the browser WebSocket event stream delivers
// audit.event messages when an audit row is written via the debug endpoint.
func TestE2E_Stream(t *testing.T) {
	requireCluster(t)

	fix := newController(t, testBootstrapToken)

	wsURL := "ws" + strings.TrimPrefix(fix.baseURL, "http") + "/api/stream/events"

	wsCtx, wsCancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer wsCancel()

	//nolint:bodyclose // body is hijacked by the WebSocket library after upgrade
	conn, _, dialErr := websocket.Dial(wsCtx, wsURL, nil)
	require.NoError(t, dialErr, "dial WS event stream")
	defer conn.CloseNow()

	// POST a debug audit event; the busAuditor wrapping publishes it on the event bus.
	debugStatus, _ := fix.request(t, http.MethodPost, "/api/_debug/audit", nil)
	require.Equal(t, http.StatusCreated, debugStatus, "debug audit write")

	// Drain WS messages until we find an audit.event notification.
	found := false

	for {
		var msg struct {
			Type string `json:"type"`
		}

		readErr := wsjson.Read(wsCtx, conn, &msg)
		if readErr != nil {
			break
		}

		if msg.Type == "audit.event" {
			found = true

			break
		}
	}

	assert.True(t, found, "expected audit.event on WS stream after debug audit write")
}

// TestE2E_Logs verifies that a container log stream is started, delivers at
// least one logs.chunk via the browser event stream WebSocket, and is cleanly
// stopped via the DELETE /api/streams/{streamId} endpoint.
func TestE2E_Logs(t *testing.T) {
	requireCluster(t)

	fix := newController(t, testBootstrapToken)

	// A global service guarantees a running task on the manager node,
	// which the manager agent will collect into inventory.
	totalNodes := cluster.Spec.Managers + cluster.Spec.Workers
	_ = fixtures.DeployNginxGlobal(t, cluster, totalNodes)

	agentID, rawToken := fix.enroll(t, testBootstrapToken, cluster.Manager.Name)
	launchAgent(t, fix.baseURL, agentID, rawToken, cluster.Manager.DockerHost)

	// Wait for at least one container to appear in inventory.
	var containerID string

	containerUp := poll(t, inventoryWait, func() bool {
		var result struct {
			Items []struct {
				ContainerID string `json:"containerId"`
			} `json:"items"`
		}

		fix.get(t, "/api/containers", &result)

		if len(result.Items) > 0 {
			containerID = result.Items[0].ContainerID

			return true
		}

		return false
	})
	require.True(
		t,
		containerUp,
		"containers must appear in /api/containers within %s",
		inventoryWait,
	)

	// Connect to the browser event stream.
	wsURL := "ws" + strings.TrimPrefix(fix.baseURL, "http") + "/api/stream/events"

	wsCtx, wsCancel := context.WithTimeout(t.Context(), inventoryWait)
	defer wsCancel()

	//nolint:bodyclose // body is hijacked by the WebSocket library after upgrade
	conn, _, dialErr := websocket.Dial(wsCtx, wsURL, nil)
	require.NoError(t, dialErr, "dial WS event stream")
	defer conn.CloseNow()

	// Start a container log stream; nginx emits startup lines that arrive immediately.
	var streamResp struct {
		StreamID string `json:"streamId"`
	}

	fix.mustPost(t, "/api/containers/"+containerID+"/logs", nil, http.StatusOK, &streamResp)
	require.NotEmpty(t, streamResp.StreamID, "log streamId must be set")

	// Drain WS messages until a logs.chunk for our stream arrives.
	found := false

	for {
		var msg struct {
			Type    string `json:"type"`
			Payload struct {
				StreamID string `json:"streamId"`
			} `json:"payload"`
		}

		readErr := wsjson.Read(wsCtx, conn, &msg)
		if readErr != nil {
			break
		}

		if msg.Type == "logs.chunk" && msg.Payload.StreamID == streamResp.StreamID {
			found = true

			break
		}
	}

	assert.True(t, found, "expected logs.chunk for stream %s on WS", streamResp.StreamID)

	// Stop the log stream.
	stopStatus, _ := fix.request(t, http.MethodDelete, "/api/streams/"+streamResp.StreamID, nil)
	assert.Equal(t, http.StatusNoContent, stopStatus, "DELETE /api/streams/%s", streamResp.StreamID)
}
