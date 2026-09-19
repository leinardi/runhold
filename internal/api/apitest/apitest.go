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

// Package apitest is the shared harness for HTTP handler tests under internal/api: request and
// response helpers, the hub stand-ins handlers are built with, and inventory seed builders. It is
// scoped to handler tests: packages outside internal/api seed their own test data.
package apitest

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/leinardi/runhold/internal/consumers"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/dispatcher"
	"github.com/leinardi/runhold/internal/transport/wire"
)

// Projector freshness windows used by TestProjector.
const (
	projectorStaleAfter   = time.Minute
	projectorReclaimAfter = time.Hour
)

// WithChiParam returns req carrying the chi URL parameter key=value, as the router would have set
// it. Parameters already on req are kept, so calls chain for a route with several.
func WithChiParam(req *http.Request, key, value string) *http.Request {
	rctx := chi.NewRouteContext()

	previous := chi.RouteContext(req.Context())
	if previous != nil {
		for idx, prevKey := range previous.URLParams.Keys {
			rctx.URLParams.Add(prevKey, previous.URLParams.Values[idx])
		}
	}

	rctx.URLParams.Add(key, value)

	return req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
}

// RequireStatus fails the test when the response status is not want, reporting the body.
func RequireStatus(tb testing.TB, rec *httptest.ResponseRecorder, want int) {
	tb.Helper()

	if rec.Code != want {
		tb.Fatalf("status: got %d want %d; body: %s", rec.Code, want, rec.Body.String())
	}
}

// Decode decodes the response body as JSON into a T, failing the test when it does not decode.
//
//nolint:ireturn // T is the caller's concrete response type, not an interface
func Decode[T any](tb testing.TB, rec *httptest.ResponseRecorder) T {
	tb.Helper()

	var out T

	err := json.NewDecoder(rec.Body).Decode(&out)
	if err != nil {
		tb.Fatalf("decode response: %v", err)
	}

	return out
}

// NoSessions is a session source that reports nothing: no agent is connected and nobody holds
// cluster-wide authority. That is the fail-closed direction for every consumer-safety answer.
type NoSessions struct{}

// CurrentSessionID reports that the agent has no live session.
func (NoSessions) CurrentSessionID(string) (string, bool) { return "", false }

// ClusterAuthorityAgentID reports that nobody holds cluster-wide authority.
func (NoSessions) ClusterAuthorityAgentID() (string, bool) { return "", false }

// TestProjector builds the consumer projector resource handlers need, over NoSessions: every
// resource answers "unknown" unless a test sets up real coverage, so a handler test can never
// accidentally assert on a spuriously "safe" answer.
func TestProjector(queries *db.Queries) *consumers.Projector {
	return consumers.New(queries, NoSessions{}, projectorStaleAfter, projectorReclaimAfter)
}

// Presence reports every agent as connected, on session "session-<agentID>", with Authority holding
// confirmed cluster-wide authority when it is set.
type Presence struct {
	Authority string
}

// CurrentSessionID reports the agent as connected.
func (Presence) CurrentSessionID(agentID string) (string, bool) {
	return "session-" + agentID, true
}

// ClusterAuthorityAgentID returns Authority, and false when it is empty.
func (presence Presence) ClusterAuthorityAgentID() (string, bool) {
	return presence.Authority, presence.Authority != ""
}

// RecordingDispatcher is a dispatcher.RunCaller that answers every dispatch with success, counting
// the calls and keeping the options of the last one, so a test can prove what reached an agent -- or
// that nothing did. Not safe for concurrent use.
//
// Mutations (Run) and reads (Call) are counted apart: Calls means "mutations that reached an
// agent", and a read must not change that answer.
type RecordingDispatcher struct {
	Calls int
	Last  dispatcher.Options

	Reads    int
	LastRead dispatcher.CallOptions
}

// Run records the dispatch and reports success.
func (disp *RecordingDispatcher) Run(
	_ context.Context,
	opts *dispatcher.Options,
) (wire.ActionResultPayload, error) {
	disp.Calls++
	disp.Last = *opts

	return wire.ActionResultPayload{Status: wire.ActionStatusSuccess}, nil
}

// Call records the read and reports success with an empty JSON object, so an inspect handler has
// a document to return.
func (disp *RecordingDispatcher) Call(
	_ context.Context,
	opts *dispatcher.CallOptions,
) (wire.ActionResultPayload, error) {
	disp.Reads++
	disp.LastRead = *opts

	return wire.ActionResultPayload{
		Status:    wire.ActionStatusSuccess,
		OutputRef: &wire.OutputRef{Inline: []byte(`{}`)},
	}, nil
}

// RequireNoAuditRows fails the test when audit_events holds any row. A read must leave the log
// exactly as it found it: the table is append-only with no retention, so every row is permanent.
func RequireNoAuditRows(tb testing.TB, queries *db.Queries) {
	tb.Helper()

	rows, err := queries.ListAuditEvents(context.Background(), db.ListAuditEventsParams{Limit: 10})
	if err != nil {
		tb.Fatalf("list audit events: %v", err)
	}

	if len(rows) != 0 {
		tb.Errorf("audit rows = %d, want 0: a read must not be audited", len(rows))
	}
}
