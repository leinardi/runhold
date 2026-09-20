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
	"context"
	"database/sql"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/leinardi/runhold/internal/api/apitest"
	"github.com/leinardi/runhold/internal/api/containers"
	"github.com/leinardi/runhold/internal/audit"
	"github.com/leinardi/runhold/internal/dispatcher"
	"github.com/leinardi/runhold/internal/protectoverride"
	"github.com/leinardi/runhold/internal/transport/hub"
	"github.com/leinardi/runhold/internal/transport/wire"
)

// protectedLabels is the label blob that makes a removal an override.
var protectedLabels = sql.NullString{
	String: `{"runhold.prune.protect":"true"}`,
	Valid:  true,
}

// disconnectingAuditor is the instrument these tests are built on: it disconnects the client while
// recording the override, and then reads the error state of the context it was handed.
//
// That is the disconnect, placed at a point the sequence defines rather than at one a timer
// happens to hit: by the time Record runs, the handler has read its row and detached.
//
// The order inside Record is the assertion. Cancel first, ask second: a context still live
// immediately after the client has gone can only be the operation's, and the request's would
// already carry context.Canceled. Asking any earlier proves nothing, because the request context
// is live until the cancel lands; asking any later proves nothing either, because the handler's
// own deferred Cancel ends the operation context as soon as it returns, leaving both canceled.
type disconnectingAuditor struct {
	disconnect func()
	recorded   []audit.Event
	// ctxErr is the error state of the context the first Record was handed, read just after the
	// disconnect. It stays nil when there was no disconnect to make.
	ctxErr    error
	ctxErrSet bool
}

func (aud *disconnectingAuditor) Record(ctx context.Context, evt *audit.Event) error {
	aud.recorded = append(aud.recorded, *evt)

	if aud.disconnect != nil {
		aud.disconnect()
	}

	if !aud.ctxErrSet {
		aud.ctxErr = ctx.Err()
		aud.ctxErrSet = true
	}

	return nil
}

func (*disconnectingAuditor) PublishAudit(_ *audit.Event) {}

// errAuditStoreDown is what an audit store that cannot be written to reports.
var errAuditStoreDown = errors.New("audit store unavailable")

// failingAuditor refuses every write, standing in for an audit store that is down.
type failingAuditor struct{ err error }

func (aud failingAuditor) Record(_ context.Context, _ *audit.Event) error { return aud.err }

func (failingAuditor) PublishAudit(_ *audit.Event) {}

// TestContainerRemove_ClientDisconnectStillRemoves: the browser going away is not a cancellation
// of the removal. Everything after the handler detaches -- the override record, the dispatch, the
// inventory cleanup -- belongs to the operation, so a request canceled mid-flight must leave a
// removed container removed and its override recorded, not a half-done state nobody audited.
func TestContainerRemove_ClientDisconnectStillRemoves(t *testing.T) {
	t.Parallel()

	queries := setupContainerDB(t, "agent-disc", "c-disc", "disc-c", protectedLabels)

	agentHub := hub.New(queries, nil)
	actions := apitest.AnswerOnce(t, agentHub, "agent-disc", nil)
	disp := dispatcher.New(agentHub, contNoopAuditor{}, queries)

	ctx, cancel := context.WithCancel(newContAdminCtx())
	defer cancel()

	auditor := &disconnectingAuditor{disconnect: cancel}
	hdl := containers.New(queries, disp, auditor, nil)

	router := chi.NewRouter()
	router.Delete("/containers/{id}", hdl.Remove)

	req := httptest.NewRequestWithContext(ctx, http.MethodDelete, "/containers/c-disc", http.NoBody)
	req.Header.Set("X-Runhold-Override", "true")

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	apitest.RequireStatus(t, rec, http.StatusAccepted)

	if len(auditor.recorded) != 1 || auditor.recorded[0].Action != protectoverride.Action {
		t.Fatalf("recorded %+v, want exactly one prune.protect_override", auditor.recorded)
	}

	if auditor.ctxErr != nil {
		t.Errorf("the override was recorded on a context the client's disconnect canceled (%v): "+
			"it must run on the operation's, which a disconnecting client cannot reach",
			auditor.ctxErr)
	}

	requireDispatched(t, actions, wire.ActionContainerRemove)

	_, err := queries.GetContainerByID(context.Background(), "c-disc")
	if !errors.Is(err, sql.ErrNoRows) {
		t.Errorf("the container row is still listed after the removal (err = %v): forgetting it "+
			"runs on the operation context too", err)
	}
}

// TestContainerRemove_UnrecordableOverrideDispatchesNothing: dropping a protect label with no
// record of who dropped it is the one outcome this path must never produce, so an audit store that
// is down refuses the removal rather than performing it silently.
func TestContainerRemove_UnrecordableOverrideDispatchesNothing(t *testing.T) {
	t.Parallel()

	queries := setupContainerDB(t, "agent-noaudit", "c-noaudit", "noaudit-c", protectedLabels)

	agentHub := hub.New(queries, nil)
	actions := apitest.AnswerOnce(t, agentHub, "agent-noaudit", nil)
	disp := dispatcher.New(agentHub, contNoopAuditor{}, queries)

	hdl := containers.New(
		queries,
		disp,
		failingAuditor{err: errAuditStoreDown},
		nil,
	)

	router := chi.NewRouter()
	router.Delete("/containers/{id}", hdl.Remove)

	req := httptest.NewRequestWithContext(
		newContAdminCtx(),
		http.MethodDelete,
		"/containers/c-noaudit",
		http.NoBody,
	)
	req.Header.Set("X-Runhold-Override", "true")

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	apitest.RequireStatus(t, rec, http.StatusInternalServerError)

	requireNothingDispatched(t, actions)

	_, err := queries.GetContainerByID(context.Background(), "c-noaudit")
	if err != nil {
		t.Errorf("the container row is gone (%v): nothing was removed, so nothing may be "+
			"forgotten", err)
	}
}

// TestContainerRemove_AgentFailureKeepsTheRow: a removal the agent refused is not a removal. The
// response carries the agent's own code, and the inventory row stays, because the container does.
func TestContainerRemove_AgentFailureKeepsTheRow(t *testing.T) {
	t.Parallel()

	queries := setupContainerDB(t, "agent-fail", "c-fail", "fail-c", sql.NullString{})

	agentHub := hub.New(queries, nil)
	apitest.FailOnce(t, agentHub, "agent-fail", wire.ErrorCodeNotFound, "no such container")
	disp := dispatcher.New(agentHub, contNoopAuditor{}, queries)

	hdl := containers.New(queries, disp, &disconnectingAuditor{}, nil)

	router := chi.NewRouter()
	router.Delete("/containers/{id}", hdl.Remove)

	req := httptest.NewRequestWithContext(
		newContAdminCtx(),
		http.MethodDelete,
		"/containers/c-fail",
		http.NoBody,
	)

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	apitest.RequireStatus(t, rec, http.StatusInternalServerError)

	body := apitest.Decode[struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	}](t, rec)

	if body.Code != string(wire.ErrorCodeNotFound) || body.Message != "no such container" {
		t.Errorf("body = %+v, want the agent's own code and message", body)
	}

	_, err := queries.GetContainerByID(context.Background(), "c-fail")
	if err != nil {
		t.Errorf("the container row is gone (%v): the agent removed nothing", err)
	}
}

// requireDispatched fails the test unless the fake agent was asked for want.
func requireDispatched(t *testing.T, actions <-chan wire.ActionType, want wire.ActionType) {
	t.Helper()

	select {
	case got := <-actions:
		if got != want {
			t.Errorf("the agent was asked for %q, want %q", got, want)
		}
	default:
		t.Error("nothing reached the agent, but the removal was accepted")
	}
}

// requireNothingDispatched fails the test when the fake agent was asked for anything at all.
func requireNothingDispatched(t *testing.T, actions <-chan wire.ActionType) {
	t.Helper()

	select {
	case got := <-actions:
		t.Errorf("the agent was asked for %q, but the removal was refused before dispatch", got)
	default:
	}
}
