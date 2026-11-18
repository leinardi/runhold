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
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"github.com/stretchr/testify/require"

	"github.com/leinardi/runhold/internal/audit"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/opctx"
	"github.com/leinardi/runhold/internal/server"
	"github.com/leinardi/runhold/internal/transport/wire"
)

// promptAnswer bounds how long a disconnect may take to reach the client: far below the
// 30-second action budget, so an answer inside it can only have come from the disconnect.
const promptAnswer = time.Second

// silentAgent connects an enrolled agent with seeded inventory that takes every action request
// and never answers it. Each request's operation ID is sent on the returned channel.
func silentAgent(t *testing.T, testSrvURL string) (conn *websocket.Conn, requests <-chan string) {
	t.Helper()

	ctx := t.Context()

	agentID, rawToken := enrollTestAgent(t, testSrvURL, auditBootstrapToken)
	conn = dialTestAgent(t, ctx, testSrvURL, agentID, rawToken)

	sendTestMessage(t, ctx, conn, wire.TypeHello, wire.HelloPayload{
		Hostname:        "silent-host",
		OS:              "linux",
		Arch:            "amd64",
		EngineVersion:   testEngineVersion,
		SwarmRole:       "manager",
		DockerAvailable: true,
		SelfNodeID:      auditTestNodeID,
	})

	seedAuditInventory(t, ctx, testSrvURL, conn)

	operationIDs := make(chan string, 1)

	go func() {
		for {
			var env wire.Envelope

			if wsjson.Read(ctx, conn, &env) != nil {
				return
			}

			if env.Type == wire.TypeActionRequest {
				operationIDs <- env.ID
			}
		}
	}()

	return conn, operationIDs
}

// apiAnswer is one HTTP answer, read whole.
type apiAnswer struct {
	status     int
	retryAfter string
	code       string
	message    string
	err        error
}

// call issues method path against the server in the background and delivers its answer.
func call(ctx context.Context, testSrvURL, method, path string) <-chan apiAnswer {
	answers := make(chan apiAnswer, 1)

	go func() {
		req, err := http.NewRequestWithContext(ctx, method, testSrvURL+path, http.NoBody)
		if err != nil {
			answers <- apiAnswer{err: err}

			return
		}

		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			answers <- apiAnswer{err: err}

			return
		}

		defer resp.Body.Close()

		var body struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		}

		_ = json.NewDecoder(resp.Body).Decode(&body)

		answers <- apiAnswer{
			status:     resp.StatusCode,
			retryAfter: resp.Header.Get("Retry-After"),
			code:       body.Code,
			message:    body.Message,
		}
	}()

	return answers
}

func awaitRequest(t *testing.T, requests <-chan string) string {
	t.Helper()

	select {
	case operationID := <-requests:
		return operationID
	case <-time.After(waitTimeout):
		t.Fatal("the agent never received the action request")

		return ""
	}
}

func awaitAnswer(t *testing.T, answers <-chan apiAnswer, within time.Duration) apiAnswer {
	t.Helper()

	select {
	case answer := <-answers:
		require.NoError(t, answer.err)

		return answer
	case <-time.After(within):
		t.Fatalf("no answer within %v", within)

		return apiAnswer{}
	}
}

// requireDisconnectedRow asserts the operation settled indeterminate under agent_disconnected,
// with no quarantine (a container restart does not quarantine) and no intent left behind.
func requireDisconnectedRow(t *testing.T, queries *db.Queries, operationID string) {
	t.Helper()

	ctx := context.Background()

	event, err := queries.GetAuditEventByOperationID(ctx, operationID)
	require.NoError(t, err)
	require.Equal(t, string(audit.ResultIndeterminate), event.Result)
	require.Contains(t, event.Outcome.String, string(audit.ErrAgentDisconnected))
	require.Equal(t, "agent disconnected before replying", event.ErrorDetails.String)

	_, err = queries.GetActionQuarantine(ctx, string(audit.TargetContainer), auditTestContainerID)
	require.ErrorIs(t, err, db.ErrNoQuarantine, "a container restart does not quarantine")

	requireNoIntentFor(t, ctx, queries)
}

// recordingTarget runs the real server's shutdown steps, recording their order and how long the
// operation wait took.
type recordingTarget struct {
	*server.Server

	mu    sync.Mutex
	steps []string
	wait  time.Duration
}

func (rec *recordingTarget) CloseAdmission() {
	rec.note("close_admission")
	rec.Server.CloseAdmission()
}

func (rec *recordingTarget) DrainAgentSessions(ctx context.Context) error {
	rec.note("drain")

	return rec.Server.DrainAgentSessions(ctx) //nolint:wrapcheck // test pass-through
}

func (rec *recordingTarget) WaitOperations(ctx context.Context) error {
	rec.note("wait")

	started := time.Now()
	err := rec.Server.WaitOperations(ctx)
	rec.wait = time.Since(started)

	return err //nolint:wrapcheck // test pass-through
}

func (rec *recordingTarget) note(step string) {
	rec.mu.Lock()
	defer rec.mu.Unlock()

	rec.steps = append(rec.steps, step)
}

// A mutation waiting on a silent agent at shutdown is woken by the drain, not by its deadline,
// and its indeterminate row is written before the database would close.
func TestShutdown_SilentAgentSettlesBeforeTheDatabaseCloses(t *testing.T) {
	t.Parallel()

	srv, testSrv, queries := newLiveController(t, auditBootstrapToken)
	ctx := t.Context()

	_, requests := silentAgent(t, testSrv.URL)

	_ = call(ctx, testSrv.URL, http.MethodPost, "/api/containers/"+auditTestContainerID+"/restart")
	operationID := awaitRequest(t, requests)

	rec := &recordingTarget{Server: srv}
	budgets := server.ShutdownBudgets{
		Grace:    10 * time.Second,
		Terminal: time.Second,
		Reserve:  5 * time.Second,
	}

	err := server.RunShutdown(rec, func(context.Context) error { return nil }, budgets)
	require.NoError(t, err)

	require.Equal(t, []string{"close_admission", "drain", "wait"}, rec.steps)
	require.Less(t, rec.wait, promptAnswer,
		"the wait ended on its deadline, not because the drain woke the dispatch")

	requireDisconnectedRow(t, queries, operationID)
}

// An agent that drops mid-action outside shutdown ends the wait at once: the client gets 502
// agent_disconnected naming the operation, whose row is indeterminate.
func TestAgentDrop_MutationAnswers502NamingTheOperation(t *testing.T) {
	t.Parallel()

	testSrv, queries := newLiveServerWithQueries(t, auditBootstrapToken)
	ctx := t.Context()

	conn, requests := silentAgent(t, testSrv.URL)

	answers := call(ctx, testSrv.URL, http.MethodPost,
		"/api/containers/"+auditTestContainerID+"/restart")
	operationID := awaitRequest(t, requests)

	conn.CloseNow()

	answer := awaitAnswer(t, answers, promptAnswer)
	require.Equal(t, http.StatusBadGateway, answer.status)
	require.Equal(t, "agent_disconnected", answer.code)
	require.Contains(t, answer.message, operationID)
	require.Contains(t, answer.message, "may have taken effect")

	requireDisconnectedRow(t, queries, operationID)
}

// A read whose agent drops answers 502 agent_disconnected at once, and leaves no audit row, no
// intent and no quarantine: a read changed nothing.
func TestAgentDrop_ReadAnswers502AndRecordsNothing(t *testing.T) {
	t.Parallel()

	testSrv, queries := newLiveServerWithQueries(t, auditBootstrapToken)
	ctx := t.Context()

	conn, requests := silentAgent(t, testSrv.URL)

	answers := call(ctx, testSrv.URL, http.MethodGet,
		"/api/containers/"+auditTestContainerID+"/inspect")
	operationID := awaitRequest(t, requests)

	conn.CloseNow()

	answer := awaitAnswer(t, answers, promptAnswer)
	require.Equal(t, http.StatusBadGateway, answer.status)
	require.Equal(t, "agent_disconnected", answer.code)
	require.NotContains(t, answer.message, "may have taken effect")

	_, err := queries.GetAuditEventByOperationID(context.Background(), operationID)
	require.Error(t, err, "a read must not be audited")

	_, err = queries.GetActionQuarantine(
		context.Background(), string(audit.TargetContainer), auditTestContainerID,
	)
	require.ErrorIs(t, err, db.ErrNoQuarantine)

	requireNoIntentFor(t, context.Background(), queries)
}

// A handler paused just before its registration, with admission closed meanwhile, is refused:
// the client gets 503 shutting_down with Retry-After, and no intent was ever recorded.
func TestAdmission_ClosedBeforeRegistrationAnswers503(t *testing.T) {
	t.Parallel()

	srv, testSrv, queries := newLiveController(t, auditBootstrapToken)
	ctx := t.Context()

	_, requests := silentAgent(t, testSrv.URL)

	paused := make(chan struct{})
	resume := make(chan struct{})

	var pauseOnce sync.Once

	srv.SetOperationTrackerForTest(opctx.NewTracker(opctx.WithAdmissionHook(func() {
		pauseOnce.Do(func() {
			close(paused)
			<-resume
		})
	})))

	answers := call(ctx, testSrv.URL, http.MethodPost,
		"/api/containers/"+auditTestContainerID+"/restart")

	select {
	case <-paused:
	case <-time.After(waitTimeout):
		t.Fatal("the handler never reached its registration")
	}

	srv.CloseAdmission()
	close(resume)

	answer := awaitAnswer(t, answers, waitTimeout)
	require.Equal(t, http.StatusServiceUnavailable, answer.status)
	require.Equal(t, "shutting_down", answer.code)
	require.Equal(t, "5", answer.retryAfter)

	requireNoIntentFor(t, context.Background(), queries)

	select {
	case operationID := <-requests:
		t.Fatalf("a refused operation reached the agent: %s", operationID)
	default:
	}
}
