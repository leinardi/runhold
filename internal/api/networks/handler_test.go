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

package networks_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/leinardi/runhold/internal/api/networks"
	"github.com/leinardi/runhold/internal/consumers"
	"github.com/leinardi/runhold/internal/db"
)

func TestNetworksList_Empty(t *testing.T) {
	queries := openTestDB(t)
	hdl := networks.New(queries, testProjector(queries), nil, nil, nil)
	req := httptest.NewRequestWithContext(
		context.Background(),
		http.MethodGet,
		"/api/networks",
		http.NoBody,
	)
	rec := httptest.NewRecorder()
	hdl.List(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status: got %d want %d", rec.Code, http.StatusOK)
	}
}

func TestNetworksGet_NotFound(t *testing.T) {
	queries := openTestDB(t)
	hdl := networks.New(queries, testProjector(queries), nil, nil, nil)
	req := httptest.NewRequestWithContext(
		context.Background(),
		http.MethodGet,
		"/api/networks/nope",
		http.NoBody,
	)
	req = withChi(req, "nope")
	rec := httptest.NewRecorder()
	hdl.Get(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("status: got %d want %d", rec.Code, http.StatusNotFound)
	}
}

func openTestDB(t *testing.T) *db.Queries {
	t.Helper()

	sqlDB, err := db.Open(context.Background(), ":memory:")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}

	t.Cleanup(func() { _ = sqlDB.Close() })

	err = db.Migrate(context.Background(), sqlDB)
	if err != nil {
		t.Fatalf("migrate: %v", err)
	}

	return db.New(sqlDB)
}

// withChi attaches the URL parameter this package's routes are keyed on ("id").
func withChi(req *http.Request, value string) *http.Request {
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("id", value)

	return req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
}

// testProjector builds the consumer projector these handlers now need. The sessions source reports
// nothing, which is the fail-closed direction: every resource answers "unknown" unless a test sets
// up real coverage, so a handler test can never accidentally assert on a spuriously "safe" answer.
func testProjector(queries *db.Queries) *consumers.Projector {
	return consumers.New(queries, noSessions{}, time.Minute, time.Hour)
}

type noSessions struct{}

func (noSessions) CurrentSessionID(string) (string, bool)  { return "", false }
func (noSessions) ClusterAuthorityAgentID() (string, bool) { return "", false }
