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
	"github.com/leinardi/runhold/internal/auth/agenttoken"
	"github.com/leinardi/runhold/internal/config"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/db/dbtest"
	"github.com/leinardi/runhold/internal/registry"
	"github.com/leinardi/runhold/internal/server"
	"github.com/leinardi/runhold/internal/transport/wire"
)

const (
	testBootstrapToken = "test-bootstrap-token"
	testEngineVersion  = "26.0.0"
	waitTimeout        = 5 * time.Second
	waitPoll           = 100 * time.Millisecond
	// agentDialTimeout is the budget for an agent's connect handshake. The hub verifies the agent's
	// token with bcrypt at production cost (agenttoken.bcryptCost, 12) before it upgrades. Under the
	// race detector one verify alone takes over two seconds on an idle machine, and far longer while
	// the rest of the suite runs, so waitTimeout is not a budget it can be held to.
	agentDialTimeout = 30 * time.Second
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

	_, testSrv, queries := newLiveController(t, bootstrapToken)

	return testSrv, queries
}

// newLiveController is newLiveServerWithQueries for tests that also drive the *server.Server
// itself: its shutdown steps, or its test seams.
func newLiveController(
	t *testing.T,
	bootstrapToken string,
) (srv *server.Server, testSrv *httptest.Server, queries *db.Queries) {
	t.Helper()

	queries = dbtest.Queries(t)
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
	srv = server.New(
		&config.Config{
			Server: cfg,
			Auth:   config.AuthConfig{Mode: config.AuthModeNone, BootstrapToken: bootstrapToken},
			// Terminals are enabled with real limits: the audit-coverage suite drives the terminal
			// end endpoint through this server, and a zero limit would refuse every session.
			Terminal: config.TerminalConfig{
				Enabled:             true,
				DefaultShells:       []string{"/bin/sh"},
				MaxSessions:         8,
				MaxSessionsPerOwner: 8,
				MaxSessionsPerAgent: 8,
			},
			Maintenance: maintenanceCfg,
			Inventory:   config.InventoryConfig{CompletenessStaleAfter: time.Minute},
			Resources:   config.ResourcesConfig{ReclaimCandidateAfter: time.Hour},
		},
		auditor,
		queries,
		registry.New(nil, 0),
	)

	testSrv = httptest.NewServer(srv.Handler())
	t.Cleanup(testSrv.Close)

	return srv, testSrv, queries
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
		Hostname      string `json:"hostname"`
		OS            string `json:"os"`
		Arch          string `json:"arch"`
		EngineVersion string `json:"engineVersion"`
		SwarmRole     string `json:"swarmRole"`
	}{
		Hostname:      "test-host",
		OS:            "linux",
		Arch:          "amd64",
		EngineVersion: testEngineVersion,
		SwarmRole:     "manager",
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
	req.Header.Set("Authorization", "Bearer "+bootstrapToken)

	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)

	defer resp.Body.Close()

	require.Equal(t, http.StatusCreated, resp.StatusCode)

	var result struct {
		AgentID    string `json:"agentId"`
		AgentToken string `json:"agentToken"`
	}

	err = json.NewDecoder(resp.Body).Decode(&result)
	require.NoError(t, err)

	return result.AgentID, result.AgentToken
}

// dialTestAgent upgrades a WebSocket connection to the hub using the agent bearer token.
func dialTestAgent(
	t *testing.T,
	ctx context.Context,
	serverURL, agentID, rawToken string,
) *websocket.Conn {
	t.Helper()

	bearer := agentID + ":" + rawToken

	// The handshake gets its own budget rather than ctx's deadline, which is sized for what the
	// test does over the connection. That only helps a caller that starts its clock after the dial
	// returns: the verify's time is still spent against any deadline already running.
	dialCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), agentDialTimeout)
	defer cancel()

	//nolint:bodyclose // response body consumed internally by websocket upgrade handshake
	conn, _, err := websocket.Dial(dialCtx, serverURL+"/api/agents/connect", &websocket.DialOptions{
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

// TestAgentDisplayNameFromHostname: an agent nobody has named is shown by the name its host answers
// to, and a hello arriving after that must not rewrite it — display_name is the operator's answer
// to what a host is called, and there is no endpoint to restore it if a hello overwrites it (the
// admin CLI that would carry one is out of scope for v0.7).
func TestAgentDisplayNameFromHostname(t *testing.T) {
	t.Parallel()

	testSrv := newLiveServer(t, testBootstrapToken)
	agentID, rawToken := enrollTestAgent(t, testSrv.URL, testBootstrapToken)

	readDisplayName := func() string {
		resp, httpErr := doGet(context.Background(), testSrv.URL, "/api/agents")
		require.NoError(t, httpErr)

		defer resp.Body.Close()

		var agents []struct {
			AgentID     string `json:"agentId"`
			Hostname    string `json:"hostname"`
			DisplayName string `json:"displayName"`
		}

		require.NoError(t, json.NewDecoder(resp.Body).Decode(&agents))
		require.Len(t, agents, 1)
		assert.Equal(t, agentID, agents[0].AgentID)

		return agents[0].DisplayName
	}

	assert.Equal(t, "test-host", readDisplayName(),
		"an agent enrolls named by its host, not blank")

	// waitTimeout bounds one assertion; this context spans the whole test (see
	// TestMutatingRoutesProduceAuditEvents).
	ctx := t.Context()

	conn := dialTestAgent(t, ctx, testSrv.URL, agentID, rawToken)

	// The host has been renamed since enrollment. The console keeps the name it already had.
	sendTestMessage(t, ctx, conn, wire.TypeHello, wire.HelloPayload{
		Hostname:        "test-host-renamed",
		OS:              "linux",
		Arch:            "amd64",
		EngineVersion:   testEngineVersion,
		SwarmRole:       "manager",
		DockerAvailable: true,
	})

	assert.Eventually(t, func() bool {
		resp, httpErr := doGet(context.Background(), testSrv.URL, "/api/agents")
		if httpErr != nil {
			return false
		}

		defer resp.Body.Close()

		var agents []struct {
			Hostname string `json:"hostname"`
		}

		if json.NewDecoder(resp.Body).Decode(&agents) != nil || len(agents) != 1 {
			return false
		}

		// Wait for the hello to have landed before judging what it did to the name.
		return agents[0].Hostname == "test-host-renamed"
	}, waitTimeout, waitPoll, "hello never updated the hostname")

	assert.Equal(t, "test-host", readDisplayName(),
		"a later hello must not overwrite the name the console already had")
}

// TestAgentDisplayNameFilledByHello is the other direction, and the only one that proves the hub
// ever writes: an agent whose row carries no name at all — migration 037 backfilled it from a
// hostname that was itself empty, or the row predates the column and was never named since — gets
// one from the next hello it sends. The row is seeded directly because enrollment always names an
// agent, so there is no API path that produces a blank display_name.
func TestAgentDisplayNameFilledByHello(t *testing.T) {
	t.Parallel()

	testSrv, queries := newLiveServerWithQueries(t, testBootstrapToken)
	// Seeding runs on its own context: the dial deadline below is a budget for the dial, and
	// spending part of it on migrations and inserts would make this test flaky under load rather
	// than measure anything.
	seedCtx := context.Background()

	rawToken, tokenHash, err := agenttoken.Generate()
	require.NoError(t, err)

	agentID := uuid.New().String()

	err = queries.InsertAgent(seedCtx, &db.InsertAgentParams{
		AgentID:       agentID,
		TokenHash:     tokenHash,
		Hostname:      "",
		DisplayName:   "",
		OS:            "linux",
		Arch:          "amd64",
		EngineVersion: testEngineVersion,
		SwarmRole:     "manager",
		EnrolledAt:    time.Now().UTC(),
	})
	require.NoError(t, err)

	seeded, err := queries.GetAgentByID(seedCtx, agentID)
	require.NoError(t, err)
	require.Empty(
		t,
		seeded.DisplayName,
		"the seeded row must start unnamed for this to prove anything",
	)

	// Dialed before the clock starts: the handshake's bcrypt verify has its own budget, and
	// waitTimeout is for the hello round trip.
	conn := dialTestAgent(t, seedCtx, testSrv.URL, agentID, rawToken)

	ctx, cancel := context.WithTimeout(seedCtx, waitTimeout)

	defer cancel()

	sendTestMessage(t, ctx, conn, wire.TypeHello, wire.HelloPayload{
		Hostname:        "pollux",
		OS:              "linux",
		Arch:            "amd64",
		EngineVersion:   testEngineVersion,
		SwarmRole:       "manager",
		DockerAvailable: true,
	})

	assert.Eventually(t, func() bool {
		named, getErr := queries.GetAgentByID(context.Background(), agentID)

		return getErr == nil && named.DisplayName == "pollux"
	}, waitTimeout, waitPoll, "an unnamed agent was never named by the hostname in its hello")

	// And the console reports what was written rather than falling back to hostname behind it.
	resp, err := doGet(context.Background(), testSrv.URL, "/api/agents")
	require.NoError(t, err)

	defer resp.Body.Close()

	var agents []struct {
		AgentID     string `json:"agentId"`
		DisplayName string `json:"displayName"`
	}

	require.NoError(t, json.NewDecoder(resp.Body).Decode(&agents))
	require.Len(t, agents, 1)
	assert.Equal(t, agentID, agents[0].AgentID)
	assert.Equal(t, "pollux", agents[0].DisplayName)
}

// TestAgentHeartbeatUpdatesLastSeen verifies that a heartbeat message from the
// agent triggers a last_seen_at update visible via GET /api/agents.
func TestAgentHeartbeatUpdatesLastSeen(t *testing.T) {
	t.Parallel()

	testSrv := newLiveServer(t, testBootstrapToken)
	agentID, rawToken := enrollTestAgent(t, testSrv.URL, testBootstrapToken)

	// waitTimeout bounds one assertion; this context spans the whole test (see
	// TestMutatingRoutesProduceAuditEvents).
	ctx := t.Context()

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

	// waitTimeout bounds one assertion; this context spans the whole test (see
	// TestMutatingRoutesProduceAuditEvents).
	ctx := t.Context()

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
