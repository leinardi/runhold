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

	"github.com/coder/websocket/wsjson"

	"github.com/leinardi/runhold/internal/api/apitest"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/dispatcher"
	"github.com/leinardi/runhold/internal/transport/hub"
	"github.com/leinardi/runhold/internal/transport/wire"
)

const serviceLogsServiceID = "svc-logs-1"

// managerFixture is the real-hub fixture with the test agent as the leader claimant, and nobody
// holding confirmed authority: the state of a cluster in the minutes after a start, before the
// second leader snapshot. Service logs are a read, so that claim is enough.
func managerFixture(t *testing.T) *agentLogsFixture {
	t.Helper()

	fix := newLogsFixture(t, func(*hub.Hub) *dispatcher.Router {
		return dispatcher.NewRouter(apitest.Presence{Claimant: agentLogsAgentID})
	})
	apitest.SeedService(t, fix.queries, &db.UpsertServiceParams{ServiceID: serviceLogsServiceID})

	return fix
}

func (fix *agentLogsFixture) startService(
	t *testing.T,
	serviceID, body string,
) *httptest.ResponseRecorder {
	t.Helper()

	var reqBody io.Reader = http.NoBody
	if body != "" {
		reqBody = strings.NewReader(body)
	}

	req := httptest.NewRequestWithContext(context.Background(), http.MethodPost,
		"/api/services/"+serviceID+"/logs", reqBody)
	req = apitest.WithChiParam(req, "id", serviceID)

	rec := httptest.NewRecorder()
	fix.handler.StartServiceLogs(rec, req)

	return rec
}

// With no connected agent claiming Swarm leadership there is no manager to ask.
func TestStartServiceLogs_NoManager(t *testing.T) {
	t.Parallel()

	fix := newLogsFixture(t, func(*hub.Hub) *dispatcher.Router {
		return dispatcher.NewRouter(apitest.NoSessions{})
	})
	apitest.SeedService(t, fix.queries, &db.UpsertServiceParams{ServiceID: serviceLogsServiceID})

	rec := fix.startService(t, serviceLogsServiceID, "")

	apitest.RequireStatus(t, rec, http.StatusBadGateway)

	if code := decodeErrBody(t, rec); code != "no_manager" {
		t.Errorf("code: got %q, want no_manager", code)
	}
}

func TestStartServiceLogs_UnknownService(t *testing.T) {
	t.Parallel()

	rec := managerFixture(t).startService(t, "nobody", "")

	apitest.RequireStatus(t, rec, http.StatusNotFound)
}

func TestStartServiceLogs_OldAgentIsRefused(t *testing.T) {
	t.Parallel()

	fix := managerFixture(t)
	fix.connect(t, wire.ProtocolVersionServiceLogs-1)

	rec := fix.startService(t, serviceLogsServiceID, "")

	apitest.RequireStatus(t, rec, http.StatusConflict)

	if code := decodeErrBody(t, rec); code != "agent_unsupported" {
		t.Errorf("code: got %q, want agent_unsupported", code)
	}
}

func TestStartServiceLogs_ManagerNotConnected(t *testing.T) {
	t.Parallel()

	rec := managerFixture(t).startService(t, serviceLogsServiceID, "")

	apitest.RequireStatus(t, rec, http.StatusBadGateway)

	if code := decodeErrBody(t, rec); code != "agent_unavailable" {
		t.Errorf("code: got %q, want agent_unavailable", code)
	}
}

// The start action reaches the leader claimant even though its claim is not confirmed.
func TestStartServiceLogs_AsksTheLeaderClaimant(t *testing.T) {
	t.Parallel()

	fix := managerFixture(t)
	conn := fix.connect(t, wire.ProtocolVersionServiceLogs)

	rec := fix.startService(
		t,
		serviceLogsServiceID,
		`{"tail":"20","follow":false,"since":"2026-03-01T09:00:00Z","until":"2026-03-01T10:00:00Z"}`,
	)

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

		want := map[string]string{
			"stream_id": body.StreamID, "tail": "20", "follow": "false", "timestamps": "true",
			"since": "2026-03-01T09:00:00Z", "until": "2026-03-01T10:00:00Z",
		}

		if action.Action != wire.ActionServiceLogsStart || action.TargetID != serviceLogsServiceID {
			t.Fatalf("agent was asked %s of %q, want servicelogs.start of %s",
				action.Action, action.TargetID, serviceLogsServiceID)
		}

		for key, value := range want {
			if action.Params[key] != value {
				t.Errorf("param %s = %q, want %q", key, action.Params[key], value)
			}
		}

		return
	}
}
