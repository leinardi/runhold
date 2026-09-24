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

package logs_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"

	"github.com/leinardi/runhold/internal/api/apitest"
	"github.com/leinardi/runhold/internal/api/logs"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/db/dbtest"
	"github.com/leinardi/runhold/internal/dispatcher"
	"github.com/leinardi/runhold/internal/testsync"
	"github.com/leinardi/runhold/internal/transport/hub"
	"github.com/leinardi/runhold/internal/transport/wire"
)

const (
	agentLogsAgentID = "agent-logs-test"
	// Pre-computed bcrypt hash of "rawtoken" at MinCost — not a real credential.
	agentLogsTokenHash = "$2a$04$QXUmndpEvb66N5iMyaLwveLDXo0FBbJGwkxyT9xZONtDfvxOZnNM."
	agentLogsWait      = 5 * time.Second
)

// agentLogsFixture is a logs handler over a real hub, with one enrolled agent.
type agentLogsFixture struct {
	handler *logs.Handler
	queries *db.Queries
	srv     *httptest.Server
}

func newAgentLogsFixture(t *testing.T) *agentLogsFixture {
	t.Helper()

	return newAgentLogsFixtureWith(t)
}

func newAgentLogsFixtureWith(t *testing.T, opts ...hub.Option) *agentLogsFixture {
	t.Helper()

	return newLogsFixture(t, nil, opts...)
}

// newLogsFixture builds the fixture with the router routeFor makes over its hub. nil means a real
// router over that hub; the service-log tests override it to decide which agent is the manager.
// It is never nil in the handler, because this fixture's requests reach dispatch.
func newLogsFixture(
	t *testing.T,
	routeFor func(agentHub *hub.Hub) *dispatcher.Router,
	opts ...hub.Option,
) *agentLogsFixture {
	t.Helper()

	queries := dbtest.Queries(t)

	err := queries.InsertAgent(context.Background(), &db.InsertAgentParams{
		AgentID:       agentLogsAgentID,
		TokenHash:     agentLogsTokenHash,
		Hostname:      "castor",
		OS:            "linux",
		Arch:          "amd64",
		EngineVersion: "27.0.0",
		SwarmRole:     "worker",
		EnrolledAt:    time.Now().UTC(),
	})
	if err != nil {
		t.Fatalf("insert agent: %v", err)
	}

	agentHub := hub.New(queries, nil, opts...)

	mux := http.NewServeMux()
	mux.HandleFunc("/connect", agentHub.ConnectHandler)

	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	router := dispatcher.NewRouter(agentHub)
	if routeFor != nil {
		router = routeFor(agentHub)
	}

	return &agentLogsFixture{
		handler: logs.New(queries, agentHub, router),
		queries: queries,
		srv:     srv,
	}
}

// connect dials the agent and says hello with protocol, returning once the hub has recorded it.
func (fix *agentLogsFixture) connect(t *testing.T, protocol int) *websocket.Conn {
	t.Helper()

	ctx, cancel := context.WithTimeout(context.Background(), agentLogsWait)
	defer cancel()

	conn, wsResp, err := websocket.Dial(
		ctx,
		"ws"+fix.srv.URL[4:]+"/connect",
		&websocket.DialOptions{
			HTTPHeader: http.Header{
				"Authorization": []string{"Bearer " + agentLogsAgentID + ":rawtoken"},
			},
		},
	)
	if wsResp != nil && wsResp.Body != nil {
		wsResp.Body.Close()
	}

	if err != nil {
		t.Fatalf("dial: %v", err)
	}

	t.Cleanup(func() { conn.CloseNow() })

	hello, err := json.Marshal(wire.HelloPayload{Hostname: "castor", ProtocolVersion: protocol})
	if err != nil {
		t.Fatalf("marshal hello: %v", err)
	}

	err = wsjson.Write(ctx, conn, wire.Envelope{Type: wire.TypeHello, ID: "hello", Payload: hello})
	if err != nil {
		t.Fatalf("write hello: %v", err)
	}

	// The hello is handled after the session is registered; the stored protocol version is the
	// last thing it writes that a test can see.
	testsync.WaitFor(t, agentLogsWait, "the hello to be recorded", func() bool {
		agent, getErr := fix.queries.GetAgentByID(context.Background(), agentLogsAgentID)

		return getErr == nil && agent.ProtocolVersion == protocol
	})

	return conn
}

func (fix *agentLogsFixture) start(t *testing.T, body string) *httptest.ResponseRecorder {
	t.Helper()

	var reqBody io.Reader = http.NoBody
	if body != "" {
		reqBody = strings.NewReader(body)
	}

	req := httptest.NewRequestWithContext(context.Background(), http.MethodPost,
		"/api/agents/"+agentLogsAgentID+"/logs", reqBody)

	req = apitest.WithChiParam(req, "agentId", agentLogsAgentID)

	rec := httptest.NewRecorder()
	fix.handler.StartAgentLogs(rec, req)

	return rec
}

func TestStartAgentLogs_RejectsAMalformedBody(t *testing.T) {
	t.Parallel()

	cases := map[string]string{
		"not json":           "{not json",
		"trailing garbage":   `{"tail":5}garbage`,
		"container-only key": `{"since":"2026-01-01T00:00:00Z"}`,
		"tail as a string":   `{"tail":"all"}`,
	}

	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			rec := newAgentLogsFixture(t).start(t, body)

			apitest.RequireStatus(t, rec, http.StatusBadRequest)

			if code := decodeErrBody(t, rec); code != "invalid_body" {
				t.Errorf("code: got %q, want invalid_body", code)
			}
		})
	}
}

func TestStartAgentLogs_RejectsANegativeTail(t *testing.T) {
	t.Parallel()

	rec := newAgentLogsFixture(t).start(t, `{"tail":-1}`)

	apitest.RequireStatus(t, rec, http.StatusBadRequest)

	if code := decodeErrBody(t, rec); code != "invalid_param" {
		t.Errorf("code: got %q, want invalid_param", code)
	}
}

func TestStartAgentLogs_UnknownAgent(t *testing.T) {
	t.Parallel()

	fix := newAgentLogsFixture(t)

	req := httptest.NewRequestWithContext(context.Background(), http.MethodPost,
		"/api/agents/nobody/logs", http.NoBody)
	req = apitest.WithChiParam(req, "agentId", "nobody")

	rec := httptest.NewRecorder()
	fix.handler.StartAgentLogs(rec, req)

	apitest.RequireStatus(t, rec, http.StatusNotFound)
}

func TestStartAgentLogs_AgentNotConnected(t *testing.T) {
	t.Parallel()

	rec := newAgentLogsFixture(t).start(t, "")

	apitest.RequireStatus(t, rec, http.StatusBadGateway)

	if code := decodeErrBody(t, rec); code != "agent_unavailable" {
		t.Errorf("code: got %q, want agent_unavailable", code)
	}
}

// The stored row can say a newer protocol than the live session speaks — an agent downgraded and
// reconnected — and the session is what the agent will actually answer with.
func TestStartAgentLogs_TheLiveSessionDecidesSupport(t *testing.T) {
	t.Parallel()

	fix := newAgentLogsFixture(t)
	fix.connect(t, wire.ProtocolVersionAgentLogs-1)

	err := fix.queries.SetAgentProtocolVersion(
		context.Background(),
		agentLogsAgentID,
		wire.ProtocolVersionAgentLogs,
	)
	if err != nil {
		t.Fatalf("set stored protocol version: %v", err)
	}

	rec := fix.start(t, "")

	apitest.RequireStatus(t, rec, http.StatusConflict)

	if code := decodeErrBody(t, rec); code != "agent_unsupported" {
		t.Errorf("code: got %q, want agent_unsupported", code)
	}
}

func TestStartAgentLogs_StartsAndAsksTheAgentWithDefaults(t *testing.T) {
	t.Parallel()

	fix := newAgentLogsFixture(t)
	conn := fix.connect(t, wire.ProtocolVersionAgentLogs)

	rec := fix.start(t, "")

	apitest.RequireStatus(t, rec, http.StatusOK)

	body := apitest.Decode[struct {
		StreamID string `json:"streamId"`
	}](t, rec)

	ctx, cancel := context.WithTimeout(context.Background(), agentLogsWait)
	defer cancel()

	for {
		var env wire.Envelope

		err := wsjson.Read(ctx, conn, &env)
		if err != nil {
			t.Fatalf("read the start action: %v", err)
		}

		if env.Type != wire.TypeActionRequest {
			continue
		}

		var action wire.ActionRequestPayload

		err = json.Unmarshal(env.Payload, &action)
		if err != nil {
			t.Fatalf("decode action: %v", err)
		}

		var start wire.AgentLogsStartPayload

		err = json.Unmarshal([]byte(action.Params[wire.AgentLogsStartParam]), &start)
		if err != nil {
			t.Fatalf("decode start params: %v", err)
		}

		if action.Action != wire.ActionAgentLogsStart || start.StreamID != body.StreamID ||
			start.Tail != 500 || !start.Follow {
			t.Errorf("agent was asked %s %+v, want agentlogs.start of %s, tail 500, following",
				action.Action, start, body.StreamID)
		}

		return
	}
}

func TestStartAgentLogs_FifthStreamIsRefused(t *testing.T) {
	t.Parallel()

	fix := newAgentLogsFixture(t)
	fix.connect(t, wire.ProtocolVersionAgentLogs)

	for i := range hub.MaxAgentLogStreamsPerAgent {
		rec := fix.start(t, "")
		if rec.Code != http.StatusOK {
			t.Fatalf("stream %d: status %d, want 200 (body %s)", i+1, rec.Code, rec.Body.String())
		}
	}

	rec := fix.start(t, "")

	apitest.RequireStatus(t, rec, http.StatusTooManyRequests)

	if code := decodeErrBody(t, rec); code != "too_many_streams" {
		t.Errorf("code: got %q, want too_many_streams", code)
	}
}

func (fix *agentLogsFixture) renew(t *testing.T, streamID string) int {
	t.Helper()

	req := httptest.NewRequestWithContext(context.Background(), http.MethodPost,
		"/api/streams/"+streamID+"/keepalive", http.NoBody)
	req = apitest.WithChiParam(req, "streamId", streamID)

	rec := httptest.NewRecorder()
	fix.handler.RenewStream(rec, req)

	return rec.Code
}

// A stream whose browser went away without stopping it is reclaimed once its lease runs out, so it
// cannot keep the agent's four slots full; one that is renewed keeps its slot.
func TestStartAgentLogs_AbandonedStreamsDoNotHoldTheCap(t *testing.T) {
	t.Parallel()

	now := time.Now()
	fix := newAgentLogsFixtureWith(t, hub.WithStreamClock(func() time.Time { return now }))
	fix.connect(t, wire.ProtocolVersionAgentLogs)

	streamIDs := make([]string, 0, hub.MaxAgentLogStreamsPerAgent)

	for range hub.MaxAgentLogStreamsPerAgent {
		rec := fix.start(t, "")
		apitest.RequireStatus(t, rec, http.StatusOK)

		streamIDs = append(streamIDs, apitest.Decode[struct {
			StreamID string `json:"streamId"`
		}](t, rec).StreamID)
	}

	apitest.RequireStatus(t, fix.start(t, ""), http.StatusTooManyRequests)

	if code := fix.renew(t, streamIDs[0]); code != http.StatusNoContent {
		t.Fatalf("renew an open stream: status %d, want 204", code)
	}

	if code := fix.renew(t, "never-started"); code != http.StatusNotFound {
		t.Fatalf("renew an unknown stream: status %d, want 404", code)
	}

	now = now.Add(hub.AgentStreamLease + time.Second)

	apitest.RequireStatus(t, fix.start(t, ""), http.StatusOK)
}
