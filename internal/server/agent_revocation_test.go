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
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/leinardi/runhold/internal/audit"
	"github.com/leinardi/runhold/internal/config"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/registry"
	"github.com/leinardi/runhold/internal/server"
)

// TestAgentConnect_RevokedAgentIsRejected pins that agent authentication refuses a revoked row: the
// token the agent was issued at enrollment, valid a moment before, no longer opens a session.
func TestAgentConnect_RevokedAgentIsRejected(t *testing.T) {
	t.Parallel()

	const bootstrapToken = "revocation-bootstrap"

	testSrv, queries := newLiveServerWithQueries(t, bootstrapToken)
	agentID, rawToken := enrollTestAgent(t, testSrv.URL, bootstrapToken)

	changed, err := queries.RevokeAgent(context.Background(), agentID, time.Now())
	require.NoError(t, err)
	require.True(t, changed)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	conn, resp, err := websocket.Dial(ctx, "ws"+testSrv.URL[len("http"):]+"/api/agents/connect",
		&websocket.DialOptions{HTTPHeader: http.Header{
			"Authorization": {"Bearer " + agentID + ":" + rawToken},
		}})
	if err == nil {
		conn.CloseNow()
		t.Fatal("a revoked agent opened a session")
	}

	require.NotNil(t, resp)

	_ = resp.Body.Close()

	require.Equal(t, http.StatusUnauthorized, resp.StatusCode)
}

// postRevokeAgent drives the admin revoke endpoint and returns its status code.
func postRevokeAgent(t *testing.T, serverURL, agentID string) int {
	t.Helper()

	req, err := http.NewRequestWithContext(
		context.Background(),
		http.MethodPost,
		serverURL+"/api/agents/"+agentID+"/revoke",
		http.NoBody,
	)
	require.NoError(t, err)

	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)

	defer func() { _ = resp.Body.Close() }()

	return resp.StatusCode
}

// dialRevokedAgent attempts an agent upgrade and returns the HTTP status the controller answered
// with, failing the test if the upgrade unexpectedly succeeded.
func dialRevokedAgent(t *testing.T, serverURL, agentID, rawToken string) int {
	t.Helper()

	ctx, cancel := context.WithTimeout(context.Background(), waitTimeout)
	defer cancel()

	conn, resp, err := websocket.Dial(ctx, "ws"+serverURL[len("http"):]+"/api/agents/connect",
		&websocket.DialOptions{HTTPHeader: http.Header{
			"Authorization": {"Bearer " + agentID + ":" + rawToken},
		}})
	if err == nil {
		conn.CloseNow()
		t.Fatal("a revoked agent opened a session")
	}

	require.NotNil(t, resp)

	_ = resp.Body.Close()

	return resp.StatusCode
}

// TestRevokeAgent_EndToEnd walks the operator's whole path: a live agent is revoked through the
// admin endpoint, its token stops working, the same hostname enrolls again under the same agent ID,
// and the fresh credential opens a session.
func TestRevokeAgent_EndToEnd(t *testing.T) {
	t.Parallel()

	const bootstrapToken = "revoke-e2e-bootstrap"

	testSrv, queries := newLiveServerWithQueries(t, bootstrapToken)
	agentID, rawToken := enrollTestAgent(t, testSrv.URL, bootstrapToken)

	dialCtx, dialCancel := context.WithTimeout(context.Background(), waitTimeout)
	defer dialCancel()

	conn := dialTestAgent(t, dialCtx, "ws"+testSrv.URL[len("http"):], agentID, rawToken)

	require.Equal(t, http.StatusNoContent, postRevokeAgent(t, testSrv.URL, agentID))

	// The live session is gone: the socket was force-closed by the revocation itself.
	readCtx, readCancel := context.WithTimeout(context.Background(), waitTimeout)
	defer readCancel()

	_, _, readErr := conn.Read(readCtx)
	require.Error(t, readErr, "the revoked session must be closed")
	require.NoError(t, readCtx.Err(), "the read timed out instead of failing closed")

	require.Equal(t, http.StatusUnauthorized, dialRevokedAgent(t, testSrv.URL, agentID, rawToken))

	// Re-enrolling the same hostname reclaims the row rather than creating a second one.
	sameID, freshToken := enrollTestAgent(t, testSrv.URL, bootstrapToken)
	assert.Equal(t, agentID, sameID, "re-enrollment must keep the agent's identity")
	assert.NotEqual(t, rawToken, freshToken)

	reconnectCtx, reconnectCancel := context.WithTimeout(context.Background(), waitTimeout)
	defer reconnectCancel()

	reconnected := dialTestAgent(
		t,
		reconnectCtx,
		"ws"+testSrv.URL[len("http"):],
		sameID,
		freshToken,
	)
	defer reconnected.CloseNow()

	agentRec, err := queries.GetAgentByID(context.Background(), agentID)
	require.NoError(t, err)
	assert.False(t, agentRec.RevokedAt.Valid, "re-enrollment clears the revocation")
}

// TestRevokeAgent_SurvivesControllerRestart: revocation is a fact of the database, not of the
// process that applied it. A restarted controller must refuse the old credential just as the one
// that revoked it did.
func TestRevokeAgent_SurvivesControllerRestart(t *testing.T) {
	t.Parallel()

	const bootstrapToken = "revoke-restart-bootstrap"

	testSrv, queries := newLiveServerWithQueries(t, bootstrapToken)
	agentID, rawToken := enrollTestAgent(t, testSrv.URL, bootstrapToken)

	require.Equal(t, http.StatusNoContent, postRevokeAgent(t, testSrv.URL, agentID))

	// A second controller over the same database stands in for a restart.
	restarted := newServerOverQueries(t, queries, bootstrapToken)

	assert.Equal(t, http.StatusUnauthorized, dialRevokedAgent(t, restarted.URL, agentID, rawToken))
}

// TestRevokeAgent_IsNotAnOutage: an intentional revocation must not leave the console reporting a
// problem or the fleet summary counting a permanently offline agent. Status keeps its connection
// meaning; revoked is reported on its own.
func TestRevokeAgent_IsNotAnOutage(t *testing.T) {
	t.Parallel()

	const bootstrapToken = "revoke-projection-bootstrap"

	testSrv, _ := newLiveServerWithQueries(t, bootstrapToken)
	agentID, _ := enrollTestAgent(t, testSrv.URL, bootstrapToken)

	ctx, cancel := context.WithTimeout(context.Background(), waitTimeout)
	defer cancel()

	// An enrolled but never-connected agent is offline, so before the revocation it is a problem
	// and one of the offline count — which is what makes the assertions after it meaningful.
	require.True(t, hasAgentProblem(t, ctx, testSrv.URL, agentID))

	before := readAgentCounts(t, ctx, testSrv.URL)
	require.Equal(t, int64(1), before.Offline)
	require.Zero(t, before.Revoked)

	require.Equal(t, http.StatusNoContent, postRevokeAgent(t, testSrv.URL, agentID))

	assert.False(t, hasAgentProblem(t, ctx, testSrv.URL, agentID),
		"a revoked agent must not be reported as a problem")

	after := readAgentCounts(t, ctx, testSrv.URL)
	assert.Zero(t, after.Offline, "a revoked agent is not an offline one")
	assert.Zero(t, after.Total, "the fleet total excludes revoked agents")
	assert.Equal(t, int64(1), after.Revoked)

	// The revocation is still visible where it belongs: on the agent itself.
	agentList := readAgents(t, ctx, testSrv.URL)
	require.Len(t, agentList, 1)
	assert.Equal(t, "offline", agentList[0].Status, "status keeps its connection meaning")
	require.NotNil(t, agentList[0].RevokedAt)
}

// TestRevokeAgent_RequiresAnExistingLiveAgent covers the two refusals: an unknown agent is a 404,
// and revoking twice is a conflict rather than a silent success.
func TestRevokeAgent_RequiresAnExistingLiveAgent(t *testing.T) {
	t.Parallel()

	const bootstrapToken = "revoke-refusal-bootstrap"

	testSrv, _ := newLiveServerWithQueries(t, bootstrapToken)
	agentID, _ := enrollTestAgent(t, testSrv.URL, bootstrapToken)

	assert.Equal(t, http.StatusNotFound, postRevokeAgent(t, testSrv.URL, "no-such-agent"))
	assert.Equal(t, http.StatusNoContent, postRevokeAgent(t, testSrv.URL, agentID))
	assert.Equal(t, http.StatusConflict, postRevokeAgent(t, testSrv.URL, agentID))
}

// agentCounts is the fleet summary as a client reads it.
type agentCounts struct {
	Total    int64 `json:"total"`
	Online   int64 `json:"online"`
	Degraded int64 `json:"degraded"`
	Offline  int64 `json:"offline"`
	Revoked  int64 `json:"revoked"`
}

// readAgentCounts reads the controller status summary's agent section.
func readAgentCounts(t *testing.T, ctx context.Context, serverURL string) agentCounts {
	t.Helper()

	resp, err := doGet(ctx, serverURL, "/api/controller/status")
	require.NoError(t, err)

	defer func() { _ = resp.Body.Close() }()

	require.Equal(t, http.StatusOK, resp.StatusCode)

	var body struct {
		Agents *agentCounts `json:"agents"`
	}

	require.NoError(t, json.NewDecoder(resp.Body).Decode(&body))
	require.NotNil(t, body.Agents, "the summary must have been able to count")

	return *body.Agents
}

// agentRow is the part of GET /api/agents these tests assert on.
type agentRow struct {
	AgentID   string  `json:"agentId"`
	Status    string  `json:"status"`
	RevokedAt *string `json:"revokedAt"`
}

// readAgents reads the agent list.
func readAgents(t *testing.T, ctx context.Context, serverURL string) []agentRow {
	t.Helper()

	resp, err := doGet(ctx, serverURL, "/api/agents")
	require.NoError(t, err)

	defer func() { _ = resp.Body.Close() }()

	require.Equal(t, http.StatusOK, resp.StatusCode)

	var rows []agentRow

	require.NoError(t, json.NewDecoder(resp.Body).Decode(&rows))

	return rows
}

// hasAgentProblem reports whether the problems feed carries a row for agentID.
func hasAgentProblem(t *testing.T, ctx context.Context, serverURL, agentID string) bool {
	t.Helper()

	resp, err := doGet(ctx, serverURL, "/api/problems")
	require.NoError(t, err)

	defer func() { _ = resp.Body.Close() }()

	require.Equal(t, http.StatusOK, resp.StatusCode)

	var body struct {
		Items []struct {
			TargetType string `json:"targetType"`
			TargetID   string `json:"targetId"`
		} `json:"items"`
	}

	require.NoError(t, json.NewDecoder(resp.Body).Decode(&body))

	for _, item := range body.Items {
		if item.TargetType == string(audit.TargetAgent) && item.TargetID == agentID {
			return true
		}
	}

	return false
}

// newServerOverQueries starts a second controller on an existing database, standing in for a
// restart of the one that wrote it.
func newServerOverQueries(
	t *testing.T,
	queries *db.Queries,
	bootstrapToken string,
) *httptest.Server {
	t.Helper()

	srv := server.New(
		&config.Config{
			Server: config.ServerConfig{Addr: ":0"},
			Auth: config.AuthConfig{
				Mode:           config.AuthModeNone,
				BootstrapToken: bootstrapToken,
			},
			Maintenance: config.MaintenanceConfig{Timezone: "UTC"},
			Inventory:   config.InventoryConfig{CompletenessStaleAfter: time.Minute},
			Resources:   config.ResourcesConfig{ReclaimCandidateAfter: time.Hour},
		},
		audit.New(queries),
		queries,
		registry.New(nil, 0),
	)

	testSrv := httptest.NewServer(srv.Handler())
	t.Cleanup(testSrv.Close)

	return testSrv
}
