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

package services_test

import (
	"database/sql"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/leinardi/runhold/internal/api/apitest"
	"github.com/leinardi/runhold/internal/api/services"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/dispatcher"
	"github.com/leinardi/runhold/internal/imagecheck"
	"github.com/leinardi/runhold/internal/imagecheck/checkmodel"
	"github.com/leinardi/runhold/internal/transport/hub"
	"github.com/leinardi/runhold/internal/transport/wire"
)

const (
	// respAgentID and respServiceID are the agent and service every case in this file acts on.
	// Each subtest builds its own database, so one pair of names is enough.
	respAgentID   = "agent-resp"
	respServiceID = "svc-resp"
	// respRemoteDigest is a digest the fake registry reports, so a refresh has something to move
	// the service to.
	respRemoteDigest = "sha256:respremote0000000000000000000000000000000000000000000000000000"
)

// serviceActionCase is one service action and everything driving it needs.
type serviceActionCase struct {
	name    string
	method  string
	route   string
	path    string
	handler func(*services.Handler) http.HandlerFunc
	// seed builds the inventory the action needs -- the digest refresh needs a running digest to
	// move away from, the others do not care.
	seed func(*testing.T) *db.Queries
	// checker is the image checker the handler is built with, nil for the actions that never ask
	// a registry anything.
	checker func() *fakeImageChecker
	// header is the one request header the action needs, empty when it needs none. The refresh
	// asks for an override so a semver-pinned service still dispatches: what is under test here
	// is the response the dispatch produces, not the policy that allowed it.
	headerKey, headerValue string
	// acceptedMessage is the message the 202 carries, the one thing about the response that is
	// allowed to differ between actions.
	acceptedMessage string
}

// serviceActions is every service action that answers through the shared accepted/failed writers.
// Inspect is not one of them: it returns the agent's raw Docker JSON, not an operation.
var serviceActions = []serviceActionCase{
	{
		name:   "restart",
		method: http.MethodPost,
		route:  "/services/{id}/restart",
		path:   "/services/" + respServiceID + "/restart",
		handler: func(hdl *services.Handler) http.HandlerFunc {
			return hdl.Restart
		},
		seed: func(t *testing.T) *db.Queries {
			t.Helper()

			return setupActionDB(t, respAgentID, respServiceID, "resp-svc", sql.NullString{})
		},
		acceptedMessage: "service restart accepted",
	},
	{
		name:   "remove",
		method: http.MethodDelete,
		route:  "/services/{id}",
		path:   "/services/" + respServiceID,
		handler: func(hdl *services.Handler) http.HandlerFunc {
			return hdl.Remove
		},
		seed: func(t *testing.T) *db.Queries {
			t.Helper()

			return setupActionDB(t, respAgentID, respServiceID, "resp-svc", sql.NullString{})
		},
		acceptedMessage: "service remove accepted",
	},
	{
		name:   "refresh digest",
		method: http.MethodPost,
		route:  "/services/{id}/refresh-digest",
		path:   "/services/" + respServiceID + "/refresh-digest",
		handler: func(hdl *services.Handler) http.HandlerFunc {
			return hdl.RefreshDigest
		},
		seed: func(t *testing.T) *db.Queries {
			t.Helper()

			return setupActionDBWithDigest(t, respAgentID, respServiceID, "sha256:old")
		},
		checker: func() *fakeImageChecker {
			return &fakeImageChecker{
				result: imagecheck.Result{
					UpdateState:  checkmodel.StateSemverPinned,
					RemoteDigest: respRemoteDigest,
				},
			}
		},
		headerKey:       "X-Runhold-Override",
		headerValue:     "true",
		acceptedMessage: "service image digest refresh accepted",
	},
}

// serveServiceAction drives one action against a fake agent whose single answer is chosen by
// agent, and returns the recorded response.
func serveServiceAction(
	t *testing.T,
	action *serviceActionCase,
	agent func(*testing.T, *hub.Hub, string),
) *httptest.ResponseRecorder {
	t.Helper()

	queries := action.seed(t)

	agentHub := hub.New(queries, nil)
	agent(t, agentHub, respAgentID)

	var checker *fakeImageChecker
	if action.checker != nil {
		checker = action.checker()
	}

	disp := dispatcher.New(agentHub, svcNoopAuditor{}, queries)
	hdl := services.New(queries, disp, nil, checker, nil, svcNoopAuditor{})

	router := chi.NewRouter()
	router.Method(action.method, action.route, action.handler(hdl))

	req := httptest.NewRequestWithContext(newAdminCtx(), action.method, action.path, http.NoBody)
	if action.headerKey != "" {
		req.Header.Set(action.headerKey, action.headerValue)
	}

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	return rec
}

// TestServiceActions_AcceptedResponse pins the 202 every service action answers with, field by
// field and header included, through the same assertion the container actions use. It is what
// makes the shared writer safe to introduce: if either package's accepted body drifts, this fails.
func TestServiceActions_AcceptedResponse(t *testing.T) {
	t.Parallel()

	for _, action := range serviceActions {
		t.Run(action.name, func(t *testing.T) {
			t.Parallel()

			rec := serveServiceAction(t, &action,
				func(t *testing.T, agentHub *hub.Hub, agentID string) {
					t.Helper()
					apitest.AnswerOnce(t, agentHub, agentID, nil)
				})

			apitest.RequireActionAccepted(t, rec, action.acceptedMessage)
		})
	}
}

// TestServiceActions_AgentFailureResponse pins the other half: an action the agent ran and refused
// is a 500 carrying the agent's own code and message, identically for every action.
func TestServiceActions_AgentFailureResponse(t *testing.T) {
	t.Parallel()

	for _, action := range serviceActions {
		t.Run(action.name, func(t *testing.T) {
			t.Parallel()

			rec := serveServiceAction(t, &action,
				func(t *testing.T, agentHub *hub.Hub, agentID string) {
					t.Helper()
					apitest.FailOnce(t, agentHub, agentID,
						wire.ErrorCodeNotFound, "no such service")
				})

			apitest.RequireActionFailure(t, rec, string(wire.ErrorCodeNotFound), "no such service")
		})
	}
}

// TestServiceActions_FailureWithoutDetailResponse pins the fallback for a failure an agent
// reported without saying why. It is the branch nothing else exercises, and the one where an empty
// code could reach a client unnoticed.
func TestServiceActions_FailureWithoutDetailResponse(t *testing.T) {
	t.Parallel()

	for _, action := range serviceActions {
		t.Run(action.name, func(t *testing.T) {
			t.Parallel()

			rec := serveServiceAction(t, &action,
				func(t *testing.T, agentHub *hub.Hub, agentID string) {
					t.Helper()
					apitest.FailOnceWithoutDetail(t, agentHub, agentID)
				})

			apitest.RequireActionFailure(t, rec, "action_failed", "action failed")
		})
	}
}

// TestServiceActions_UpdateRefusalIsAConflict pins the one agent refusal that is not a 500: a
// restart or refresh the agent declined because the update would drop what the service declares.
// Nothing failed and nothing was sent to the engine, and the request will keep conflicting with the
// service until it is redeployed, which is what 409 says. The agent's code and message still travel.
func TestServiceActions_UpdateRefusalIsAConflict(t *testing.T) {
	t.Parallel()

	const message = "service update is not supported for this service: redeploy it"

	for _, action := range serviceActions {
		if action.name == "remove" {
			continue
		}

		t.Run(action.name, func(t *testing.T) {
			t.Parallel()

			rec := serveServiceAction(t, &action,
				func(t *testing.T, agentHub *hub.Hub, agentID string) {
					t.Helper()
					apitest.FailOnce(t, agentHub, agentID,
						wire.ErrorCodeServiceUpdateUnsupported, message)
				})

			apitest.RequireStatus(t, rec, http.StatusConflict)

			body := apitest.Decode[apitest.ActionErrorBody](t, rec)
			if body.Code != string(wire.ErrorCodeServiceUpdateUnsupported) ||
				body.Message != message {
				t.Errorf("body = %+v, want the agent's code and message", body)
			}
		})
	}
}
