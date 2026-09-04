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

package server_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/leinardi/runhold/internal/audit"
	"github.com/leinardi/runhold/internal/config"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/registry"
	"github.com/leinardi/runhold/internal/server"
	"github.com/leinardi/runhold/internal/transport/wire"
)

const (
	testBootstrapToken = "test-bootstrap-token"
	testEngineVersion  = "26.0.0"
	waitTimeout        = 5 * time.Second
	waitPoll           = 100 * time.Millisecond
)

// newLiveServer starts a real httptest.Server backed by an in-memory SQLite
// database with all migrations applied.
func newLiveServer(t *testing.T, bootstrapToken string) *httptest.Server {
	t.Helper()

	testSrv, _ := newLiveServerWithQueries(t, bootstrapToken)

	return testSrv
}

// newLiveServerWithQueries is newLiveServer for tests that also need to seed or inspect
// controller state the API itself cannot reach.
func newLiveServerWithQueries(
	t *testing.T,
	bootstrapToken string,
) (*httptest.Server, *db.Queries) {
	t.Helper()

	sqlDB, err := db.Open(context.Background(), ":memory:")
	require.NoError(t, err)

	t.Cleanup(func() { sqlDB.Close() })

	err = db.Migrate(context.Background(), sqlDB)
	require.NoError(t, err)

	queries := db.New(sqlDB)
	auditor := audit.New(queries)
	cfg := config.ServerConfig{Addr: ":0"}
	// Jobs are left disabled (Enabled gates scheduling only, not manual triggering — see
	// maintenance-scheduler roadmap §16.4a) so no live cron entry is registered here; a valid
	// timezone/schedule/target selector still exercises JobsFromConfig realistically instead of
	// relying on its zero-value defaults.
	maintenanceCfg := config.MaintenanceConfig{
		Timezone: "UTC",
		DigestRefresh: config.DigestRefreshJobConfig{
			Enabled:  false,
			Schedule: "0 4 * * *",
			Targets: config.TargetsConfig{
				SwarmServices: config.TargetSelectorConfig{Enabled: true},
			},
			Concurrency: 4,
		},
		ImageScan: config.ImageScanJobConfig{
			Enabled:  false,
			Schedule: "30 8 * * *",
		},
	}
	srv := server.New(
		cfg,
		config.AuthConfig{BootstrapToken: bootstrapToken},
		config.ImageConfig{},
		config.TerminalConfig{},
		maintenanceCfg,
		config.InventoryConfig{CompletenessStaleAfter: time.Minute},
		config.ResourcesConfig{ReclaimCandidateAfter: time.Hour},
		config.NotificationsConfig{},
		config.MetricsConfig{},
		config.AgentsConfig{},
		nil,
		auditor,
		queries,
		registry.New(nil, 0),
	)

	testSrv := httptest.NewServer(srv.Handler())
	t.Cleanup(testSrv.Close)

	return testSrv, queries
}

// doGet issues a GET request with a context, wrapping any errors.
func doGet(ctx context.Context, serverURL, path string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, serverURL+path, http.NoBody)
	if err != nil {
		return nil, fmt.Errorf("build get request: %w", err)
	}

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("execute get request: %w", err)
	}

	return resp, nil
}

// enrollTestAgent enrolls an agent via POST /api/agents/enroll and returns
// the assigned agentID and rawToken.
func enrollTestAgent(t *testing.T, serverURL, bootstrapToken string) (agentID, rawToken string) {
	t.Helper()

	body := struct {
		BootstrapToken string `json:"bootstrapToken"`
		Hostname       string `json:"hostname"`
		OS             string `json:"os"`
		Arch           string `json:"arch"`
		EngineVersion  string `json:"engineVersion"`
		SwarmRole      string `json:"swarmRole"`
	}{
		BootstrapToken: bootstrapToken,
		Hostname:       "test-host",
		OS:             "linux",
		Arch:           "amd64",
		EngineVersion:  testEngineVersion,
		SwarmRole:      "manager",
	}

	bodyJSON, err := json.Marshal(body)
	require.NoError(t, err)

	req, err := http.NewRequestWithContext(
		context.Background(),
		http.MethodPost,
		serverURL+"/api/agents/enroll",
		bytes.NewReader(bodyJSON),
	)
	require.NoError(t, err)

	req.Header.Set("Content-Type", "application/json")

	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)

	defer resp.Body.Close()

	require.Equal(t, http.StatusCreated, resp.StatusCode)

	var result struct {
		AgentID string `json:"agentId"`
		Token   string `json:"token"`
	}

	err = json.NewDecoder(resp.Body).Decode(&result)
	require.NoError(t, err)

	return result.AgentID, result.Token
}

// dialTestAgent upgrades a WebSocket connection to the hub using the agent bearer token.
func dialTestAgent(
	t *testing.T,
	ctx context.Context,
	serverURL, agentID, rawToken string,
) *websocket.Conn {
	t.Helper()

	bearer := agentID + ":" + rawToken

	//nolint:bodyclose // response body consumed internally by websocket upgrade handshake
	conn, _, err := websocket.Dial(ctx, serverURL+"/api/agents/connect", &websocket.DialOptions{
		HTTPHeader: map[string][]string{
			"Authorization": {"Bearer " + bearer},
		},
	})
	require.NoError(t, err)

	t.Cleanup(func() { conn.CloseNow() })

	return conn
}

// sendTestMessage serializes payload into a wire.Envelope and writes it to conn.
// Pass nil payload for message types that carry no body (e.g. heartbeat).
func sendTestMessage(
	t *testing.T,
	ctx context.Context,
	conn *websocket.Conn,
	msgType wire.MessageType,
	payload any,
) {
	t.Helper()

	env := wire.Envelope{
		Type: msgType,
		ID:   uuid.New().String(),
		TS:   time.Now().UTC(),
	}

	if payload != nil {
		data, marshalErr := json.Marshal(payload)
		require.NoError(t, marshalErr)

		env.Payload = data
	}

	err := wsjson.Write(ctx, conn, env)
	require.NoError(t, err)
}

// TestAgentEnrollAndList verifies the full enrollment flow: POST /api/agents/enroll
// returns a valid agent ID and GET /api/agents lists that agent.
func TestAgentEnrollAndList(t *testing.T) {
	t.Parallel()

	testSrv := newLiveServer(t, testBootstrapToken)
	agentID, _ := enrollTestAgent(t, testSrv.URL, testBootstrapToken)

	resp, err := doGet(context.Background(), testSrv.URL, "/api/agents")
	require.NoError(t, err)

	defer resp.Body.Close()

	require.Equal(t, http.StatusOK, resp.StatusCode)

	var agents []struct {
		AgentID  string `json:"agentId"`
		Hostname string `json:"hostname"`
		Status   string `json:"status"`
	}

	err = json.NewDecoder(resp.Body).Decode(&agents)
	require.NoError(t, err)

	require.Len(t, agents, 1)
	assert.Equal(t, agentID, agents[0].AgentID)
	assert.Equal(t, "test-host", agents[0].Hostname)
}

// TestAgentHeartbeatUpdatesLastSeen verifies that a heartbeat message from the
// agent triggers a last_seen_at update visible via GET /api/agents.
func TestAgentHeartbeatUpdatesLastSeen(t *testing.T) {
	t.Parallel()

	testSrv := newLiveServer(t, testBootstrapToken)
	agentID, rawToken := enrollTestAgent(t, testSrv.URL, testBootstrapToken)

	ctx, cancel := context.WithTimeout(context.Background(), waitTimeout)
	defer cancel()

	conn := dialTestAgent(t, ctx, testSrv.URL, agentID, rawToken)

	sendTestMessage(t, ctx, conn, wire.TypeHello, wire.HelloPayload{
		Hostname:      "test-host",
		OS:            "linux",
		Arch:          "amd64",
		EngineVersion: testEngineVersion,
		SwarmRole:     "manager",
	})

	sendTestMessage(t, ctx, conn, wire.TypeHeartbeat, nil)

	assert.Eventually(t, func() bool {
		agentResp, httpErr := doGet(context.Background(), testSrv.URL, "/api/agents")
		if httpErr != nil {
			return false
		}

		var agents []struct {
			AgentID    string  `json:"agentId"`
			LastSeenAt *string `json:"lastSeenAt"`
		}

		decodeErr := json.NewDecoder(agentResp.Body).Decode(&agents)
		agentResp.Body.Close()

		if decodeErr != nil {
			return false
		}

		for idx := range agents {
			if agents[idx].AgentID == agentID && agents[idx].LastSeenAt != nil {
				return true
			}
		}

		return false
	}, waitTimeout, waitPoll)
}

// TestInventorySnapshotPopulatesNodes verifies that an inventory.snapshot
// message from the agent persists node records retrievable via GET /api/nodes.
func TestInventorySnapshotPopulatesNodes(t *testing.T) {
	t.Parallel()

	testSrv := newLiveServer(t, testBootstrapToken)
	agentID, rawToken := enrollTestAgent(t, testSrv.URL, testBootstrapToken)

	ctx, cancel := context.WithTimeout(context.Background(), waitTimeout)
	defer cancel()

	conn := dialTestAgent(t, ctx, testSrv.URL, agentID, rawToken)

	sendTestMessage(t, ctx, conn, wire.TypeHello, wire.HelloPayload{
		Hostname:      "manager-1",
		OS:            "linux",
		Arch:          "amd64",
		EngineVersion: testEngineVersion,
		SwarmRole:     "manager",
		// DockerAvailable must be true: node-binding treats a Docker-unavailable report as
		// "unknown", regardless of SelfNodeID (see node_binding.go's "unknown" state), and a real
		// agent could never learn its own SwarmNodeID without Docker being reachable in the first
		// place.
		DockerAvailable: true,
		// This agent's own node is node-aaa (the manager below) — reported so the controller
		// binds this agent to it (internal/transport/hub/node_binding.go) and populates the
		// node's agentId from that binding rather than from the reporting agent's own ID.
		SelfNodeID: "node-aaa",
	})

	snapshot := wire.InventorySnapshotPayload{
		CollectedAt: time.Now().UTC().Format(time.RFC3339),
		Nodes: []wire.NodeRecord{
			{
				NodeID:        "node-aaa",
				Hostname:      "manager-1",
				Role:          "manager",
				Availability:  "active",
				Status:        "ready",
				ManagerStatus: "leader",
				EngineVersion: testEngineVersion,
				OS:            "linux",
				Arch:          "amd64",
				Addr:          "10.0.0.1",
			},
			{
				NodeID:        "node-bbb",
				Hostname:      "worker-1",
				Role:          "worker",
				Availability:  "active",
				Status:        "ready",
				EngineVersion: testEngineVersion,
				OS:            "linux",
				Arch:          "amd64",
				Addr:          "10.0.0.2",
			},
		},
	}

	sendTestMessage(t, ctx, conn, wire.TypeInventorySnapshot, snapshot)

	// Wait until both nodes are visible via the API.
	assert.Eventually(t, func() bool {
		nodesResp, httpErr := doGet(context.Background(), testSrv.URL, "/api/nodes")
		if httpErr != nil {
			return false
		}

		var nodes []struct {
			NodeID string `json:"nodeId"`
		}

		decodeErr := json.NewDecoder(nodesResp.Body).Decode(&nodes)
		nodesResp.Body.Close()

		return decodeErr == nil && len(nodes) == 2
	}, waitTimeout, waitPoll)

	// Full assertion on node fields.
	nodesResp, err := doGet(context.Background(), testSrv.URL, "/api/nodes")
	require.NoError(t, err)

	defer nodesResp.Body.Close()

	var nodes []struct {
		NodeID        string  `json:"nodeId"`
		AgentID       *string `json:"agentId"`
		Hostname      string  `json:"hostname"`
		Role          string  `json:"role"`
		Availability  string  `json:"availability"`
		Status        string  `json:"status"`
		ManagerStatus *string `json:"managerStatus"`
		EngineVersion string  `json:"engineVersion"`
		Addr          *string `json:"addr"`
		LastSeenAt    *string `json:"lastSeenAt"`
	}

	err = json.NewDecoder(nodesResp.Body).Decode(&nodes)
	require.NoError(t, err)

	require.Len(t, nodes, 2)

	// Nodes ordered by hostname ASC: manager-1 before worker-1.
	mgr := nodes[0]
	assert.Equal(t, "node-aaa", mgr.NodeID)
	assert.Equal(t, "manager-1", mgr.Hostname)
	assert.Equal(t, "manager", mgr.Role)
	assert.Equal(t, "active", mgr.Availability)
	assert.Equal(t, "ready", mgr.Status)
	require.NotNil(t, mgr.ManagerStatus)
	assert.Equal(t, "leader", *mgr.ManagerStatus)
	require.NotNil(t, mgr.AgentID)
	assert.Equal(t, agentID, *mgr.AgentID)
	require.NotNil(t, mgr.LastSeenAt)

	wrk := nodes[1]
	assert.Equal(t, "node-bbb", wrk.NodeID)
	assert.Equal(t, "worker-1", wrk.Hostname)
	assert.Equal(t, "worker", wrk.Role)
	assert.Nil(t, wrk.ManagerStatus)
}
