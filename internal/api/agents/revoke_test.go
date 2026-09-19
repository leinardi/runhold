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

package agents_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/leinardi/runhold/internal/api/agents"
	"github.com/leinardi/runhold/internal/api/apitest"
	"github.com/leinardi/runhold/internal/audit"
	"github.com/leinardi/runhold/internal/audit/audittest"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/db/dbtest"
)

// directFence runs the revocation inline and records that it was asked to. The hub's own fencing
// is covered where the lock is (internal/transport/hub); what matters here is that the handler
// hands its transaction to the fence rather than running it beside one.
type directFence struct {
	calls   int
	agentID string
}

func (fence *directFence) RevokeAgent(
	ctx context.Context,
	agentID string,
	commit func(context.Context) error,
) error {
	fence.calls++
	fence.agentID = agentID

	return commit(ctx)
}

// newTestHandler builds a Handler for the enrollment and listing tests, which need no fence and
// announce nothing.
func newTestHandler(
	queries *db.Queries,
	bootstrapToken string,
	limiter agents.EnrollLimiter,
) *agents.Handler {
	return agents.New(queries, bootstrapToken, limiter, &directFence{}, &audittest.Recorder{})
}

// postRevoke drives POST /api/agents/{agentId}/revoke with agentID bound as chi would bind it.
func postRevoke(t *testing.T, hdl *agents.Handler, agentID string) *httptest.ResponseRecorder {
	t.Helper()

	req := httptest.NewRequestWithContext(
		context.Background(),
		http.MethodPost,
		"/api/agents/"+agentID+"/revoke",
		http.NoBody,
	)

	routeCtx := chi.NewRouteContext()
	routeCtx.URLParams.Add("agentId", agentID)

	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, routeCtx))

	rec := httptest.NewRecorder()
	hdl.Revoke(rec, req)

	return rec
}

// seedRevocableAgent enrolls one agent for a revocation test and returns its ID.
func seedRevocableAgent(t *testing.T, queries *db.Queries) string {
	t.Helper()

	const agentID = "agent-to-revoke"

	apitest.SeedAgent(t, queries, &db.InsertAgentParams{AgentID: agentID, Hostname: "castor"})

	return agentID
}

// TestRevoke_WithdrawsTheCredentialAndRecordsIt is the happy path: the token hash is replaced with
// one nothing can verify against, the row keeps its identity, and the operation leaves an audit
// event that is announced once it is durable.
func TestRevoke_WithdrawsTheCredentialAndRecordsIt(t *testing.T) {
	t.Parallel()

	queries := dbtest.Queries(t)
	agentID := seedRevocableAgent(t, queries)

	before, err := queries.GetAgentByID(context.Background(), agentID)
	require.NoError(t, err)

	fence := &directFence{}
	recorder := &audittest.Recorder{}
	hdl := agents.New(queries, testBootstrap, allowAll{}, fence, recorder)

	rec := postRevoke(t, hdl, agentID)
	require.Equal(t, http.StatusNoContent, rec.Code)

	assert.Equal(t, 1, fence.calls, "the revocation must run inside the hub's fence")
	assert.Equal(t, agentID, fence.agentID)

	after, err := queries.GetAgentByID(context.Background(), agentID)
	require.NoError(t, err)
	require.True(t, after.RevokedAt.Valid, "revoked_at is not set")
	assert.NotEqual(t, before.TokenHash, after.TokenHash, "the old hash can still be verified")
	assert.Equal(t, before.Hostname, after.Hostname, "the row keeps its identity")

	published := recorder.Events()
	require.Len(t, published, 1, "exactly one announcement per revocation")
	assert.Equal(t, agents.ActionAgentRevoke, published[0].Action)
	assert.Equal(t, audit.TargetAgent, published[0].TargetType)
	assert.Equal(t, agentID, published[0].TargetID)
	assert.Equal(t, audit.ResultSuccess, published[0].Result)
	assert.Contains(t, published[0].PrevState, "castor", "the before-state names what was revoked")

	events, err := queries.ListAuditEvents(
		context.Background(),
		db.ListAuditEventsParams{Limit: 10},
	)
	require.NoError(t, err)
	require.Len(t, events, 1, "the audit row is written in the same transaction")
	assert.Equal(t, agents.ActionAgentRevoke, events[0].Action)
	assert.Equal(t, agentID, events[0].TargetID)
}

// TestRevoke_SecondRevocationIsAConflict: revoking an already-revoked agent changes nothing and,
// importantly, writes no second audit row crediting this caller with a withdrawal that had already
// happened.
func TestRevoke_SecondRevocationIsAConflict(t *testing.T) {
	t.Parallel()

	queries := dbtest.Queries(t)
	agentID := seedRevocableAgent(t, queries)

	recorder := &audittest.Recorder{}
	hdl := agents.New(queries, testBootstrap, allowAll{}, &directFence{}, recorder)

	require.Equal(t, http.StatusNoContent, postRevoke(t, hdl, agentID).Code)

	second := postRevoke(t, hdl, agentID)
	require.Equal(t, http.StatusConflict, second.Code)

	body := apitest.Decode[struct {
		Code string `json:"code"`
	}](t, second)
	assert.Equal(t, "agent_revoked", body.Code)

	events, err := queries.ListAuditEvents(
		context.Background(),
		db.ListAuditEventsParams{Limit: 10},
	)
	require.NoError(t, err)
	assert.Len(t, events, 1, "a refused revocation must not add a row")
}

// TestRevoke_UnknownAgentIsNotFound: an ID that names nothing is a 404, and nothing is audited for
// an agent that does not exist.
func TestRevoke_UnknownAgentIsNotFound(t *testing.T) {
	t.Parallel()

	queries := dbtest.Queries(t)
	recorder := &audittest.Recorder{}
	hdl := agents.New(queries, testBootstrap, allowAll{}, &directFence{}, recorder)

	rec := postRevoke(t, hdl, "no-such-agent")

	assert.Equal(t, http.StatusNotFound, rec.Code)
	assert.Empty(t, recorder.Events())
}

// TestRevoke_AuditFailureLeavesTheCredentialValid is the contract's failure half. The audit row
// shares the revocation's transaction, so a record that cannot be written rolls the revocation
// back: the token still verifies, and the request says it failed.
func TestRevoke_AuditFailureLeavesTheCredentialValid(t *testing.T) {
	t.Parallel()

	sqlDB := dbtest.Open(t)
	queries := db.New(sqlDB)

	const agentID = "agent-audit-fails"

	apitest.SeedAgent(t, queries, &db.InsertAgentParams{AgentID: agentID, Hostname: "pollux"})

	before, err := queries.GetAgentByID(context.Background(), agentID)
	require.NoError(t, err)

	// The audit table is removed rather than mocked away: the insert has to fail where it really
	// happens — inside the transaction — for the rollback to be the thing under test.
	_, err = sqlDB.ExecContext(context.Background(), "DROP TABLE audit_events")
	require.NoError(t, err)

	recorder := &audittest.Recorder{}
	hdl := agents.New(queries, testBootstrap, allowAll{}, &directFence{}, recorder)

	rec := postRevoke(t, hdl, agentID)
	require.Equal(t, http.StatusInternalServerError, rec.Code)

	after, err := queries.GetAgentByID(context.Background(), agentID)
	require.NoError(t, err)
	assert.False(t, after.RevokedAt.Valid, "a failed audit insert left the agent revoked")
	assert.Equal(t, before.TokenHash, after.TokenHash, "the credential was replaced anyway")
	assert.Empty(t, recorder.Events(), "an uncommitted revocation must not be announced")
}

// TestRevoke_ReenrollmentReusesTheIdentity ties the two halves together, as an operator meets
// them: revoke a host, enroll the same hostname again, and its history is still its own.
func TestRevoke_ReenrollmentReusesTheIdentity(t *testing.T) {
	t.Parallel()

	queries := dbtest.Queries(t)
	hdl := agents.New(queries, testBootstrap, allowAll{}, &directFence{}, &audittest.Recorder{})

	first := postEnroll(t, hdl, testBootstrap, validEnrollBody)
	require.Equal(t, http.StatusCreated, first.status)

	conflict := postEnroll(t, hdl, testBootstrap, validEnrollBody)
	require.Equal(t, http.StatusConflict, conflict.status)

	require.Equal(t, http.StatusNoContent, postRevoke(t, hdl, first.agentID).Code)

	again := postEnroll(t, hdl, testBootstrap, validEnrollBody)
	require.Equal(t, http.StatusCreated, again.status)
	assert.Equal(t, first.agentID, again.agentID, "re-enrollment must keep the agent's identity")
	assert.NotEqual(t, first.agentToken, again.agentToken, "a fresh credential is issued")

	after, err := queries.GetAgentByID(context.Background(), first.agentID)
	require.NoError(t, err)
	assert.False(t, after.RevokedAt.Valid, "re-enrollment clears the revocation")
}

// TestList_ReportsRevokedAt: revocation is a fact of its own in the projection, alongside a status
// that keeps its connection meaning.
func TestList_ReportsRevokedAt(t *testing.T) {
	t.Parallel()

	queries := dbtest.Queries(t)
	apitest.SeedAgent(t, queries, &db.InsertAgentParams{AgentID: "agent-live", Hostname: "castor"})
	apitest.SeedAgent(
		t,
		queries,
		&db.InsertAgentParams{AgentID: "agent-gone", Hostname: "pollux"},
	)

	revokedAt := time.Now().UTC().Truncate(time.Second)

	changed, err := queries.RevokeAgent(context.Background(), "agent-gone", revokedAt)
	require.NoError(t, err)
	require.True(t, changed)

	req := httptest.NewRequestWithContext(
		context.Background(),
		http.MethodGet,
		"/api/agents",
		http.NoBody,
	)
	rec := httptest.NewRecorder()
	newTestHandler(queries, "", allowAll{}).List(rec, req)

	require.Equal(t, http.StatusOK, rec.Code)

	body := apitest.Decode[[]struct {
		AgentID   string  `json:"agentId"`
		Status    string  `json:"status"`
		RevokedAt *string `json:"revokedAt"`
	}](t, rec)

	reported := map[string]*string{}
	statuses := map[string]string{}

	for _, agent := range body {
		reported[agent.AgentID] = agent.RevokedAt
		statuses[agent.AgentID] = agent.Status
	}

	assert.Nil(t, reported["agent-live"], "a live agent has no revocation to report")
	require.NotNil(t, reported["agent-gone"])
	assert.Equal(t, revokedAt.Format(time.RFC3339), *reported["agent-gone"])
	assert.Equal(t, "offline", statuses["agent-gone"], "status keeps its connection meaning")
}

// TestRevoke_CountsExcludeRevoked pins the summary projection at the source: the status counts
// stop including an agent once its credential is withdrawn, and the revoked number picks it up.
func TestRevoke_CountsExcludeRevoked(t *testing.T) {
	t.Parallel()

	queries := dbtest.Queries(t)
	agentID := seedRevocableAgent(t, queries)
	hdl := agents.New(queries, testBootstrap, allowAll{}, &directFence{}, &audittest.Recorder{})

	counts, err := queries.CountAgentsByStatus(context.Background())
	require.NoError(t, err)
	require.Equal(t, int64(1), counts["offline"])

	require.Equal(t, http.StatusNoContent, postRevoke(t, hdl, agentID).Code)

	counts, err = queries.CountAgentsByStatus(context.Background())
	require.NoError(t, err)
	assert.Zero(t, counts["offline"], "a revoked agent is not an offline one")

	revoked, err := queries.CountRevokedAgents(context.Background())
	require.NoError(t, err)
	assert.Equal(t, int64(1), revoked)
}
