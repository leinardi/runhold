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

package containers_test

import (
	"database/sql"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/leinardi/runhold/internal/api/apitest"
	"github.com/leinardi/runhold/internal/api/containers"
	"github.com/leinardi/runhold/internal/dispatcher"
	"github.com/leinardi/runhold/internal/transport/hub"
	"github.com/leinardi/runhold/internal/transport/wire"
)

// containerActions is every container action that answers through the shared accepted/failed
// writers. Inspect is not one of them: it returns the agent's raw Docker JSON, not an operation.
var containerActions = []struct {
	name string
	// route is the pattern the action is registered under, and method the verb it answers.
	method  string
	route   string
	path    string
	handler func(*containers.Handler) http.HandlerFunc
	// acceptedMessage is the message the 202 carries, the one thing about the response that is
	// allowed to differ between actions.
	acceptedMessage string
}{
	{
		name:   "restart",
		method: http.MethodPost,
		route:  "/containers/{id}/restart",
		path:   "/containers/c-resp/restart",
		handler: func(hdl *containers.Handler) http.HandlerFunc {
			return hdl.Restart
		},
		acceptedMessage: "container restart accepted",
	},
	{
		name:   "stop",
		method: http.MethodPost,
		route:  "/containers/{id}/stop",
		path:   "/containers/c-resp/stop",
		handler: func(hdl *containers.Handler) http.HandlerFunc {
			return hdl.Stop
		},
		acceptedMessage: "container stop accepted",
	},
	{
		name:   "remove",
		method: http.MethodDelete,
		route:  "/containers/{id}",
		path:   "/containers/c-resp",
		handler: func(hdl *containers.Handler) http.HandlerFunc {
			return hdl.Remove
		},
		acceptedMessage: "container remove accepted",
	},
}

// serveContainerAction drives one action against a fake agent whose single answer is chosen by
// agent, and returns the recorded response.
func serveContainerAction(
	t *testing.T,
	method, route, path string,
	handlerFor func(*containers.Handler) http.HandlerFunc,
	agent func(*testing.T, *hub.Hub, string),
) *httptest.ResponseRecorder {
	t.Helper()

	const agentID = "agent-resp"

	queries := setupContainerDB(t, agentID, "c-resp", "resp-c", sql.NullString{})

	agentHub := hub.New(queries, nil)
	agent(t, agentHub, agentID)

	disp := dispatcher.New(agentHub, contNoopAuditor{}, queries)
	hdl := containers.New(queries, disp, contNoopAuditor{}, nil)

	router := chi.NewRouter()
	router.Method(method, route, handlerFor(hdl))

	req := httptest.NewRequestWithContext(newContAdminCtx(), method, path, http.NoBody)

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	return rec
}

// TestContainerActions_AcceptedResponse pins the 202 every container action answers with, field by
// field and header included, through the same assertion the service actions use. It is what makes
// the shared writer safe to introduce: if either package's accepted body drifts, this fails.
func TestContainerActions_AcceptedResponse(t *testing.T) {
	t.Parallel()

	for _, action := range containerActions {
		t.Run(action.name, func(t *testing.T) {
			t.Parallel()

			rec := serveContainerAction(t, action.method, action.route, action.path, action.handler,
				func(t *testing.T, agentHub *hub.Hub, agentID string) {
					t.Helper()
					apitest.AnswerOnce(t, agentHub, agentID, nil)
				})

			apitest.RequireActionAccepted(t, rec, action.acceptedMessage)
		})
	}
}

// TestContainerActions_AgentFailureResponse pins the other half: an action the agent ran and
// refused is a 500 carrying the agent's own code and message, identically for every action.
func TestContainerActions_AgentFailureResponse(t *testing.T) {
	t.Parallel()

	for _, action := range containerActions {
		t.Run(action.name, func(t *testing.T) {
			t.Parallel()

			rec := serveContainerAction(t, action.method, action.route, action.path, action.handler,
				func(t *testing.T, agentHub *hub.Hub, agentID string) {
					t.Helper()
					apitest.FailOnce(t, agentHub, agentID,
						wire.ErrorCodeNotFound, "no such container")
				})

			apitest.RequireActionFailure(
				t,
				rec,
				string(wire.ErrorCodeNotFound),
				"no such container",
			)
		})
	}
}

// TestContainerActions_FailureWithoutDetailResponse pins the fallback for a failure an agent
// reported without saying why. It is the branch nothing else exercises, and the one where an
// empty code could reach a client unnoticed.
func TestContainerActions_FailureWithoutDetailResponse(t *testing.T) {
	t.Parallel()

	for _, action := range containerActions {
		t.Run(action.name, func(t *testing.T) {
			t.Parallel()

			rec := serveContainerAction(t, action.method, action.route, action.path, action.handler,
				func(t *testing.T, agentHub *hub.Hub, agentID string) {
					t.Helper()
					apitest.FailOnceWithoutDetail(t, agentHub, agentID)
				})

			apitest.RequireActionFailure(t, rec, "action_failed", "action failed")
		})
	}
}
