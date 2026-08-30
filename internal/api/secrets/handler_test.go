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

package secrets_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/leinardi/runhold/internal/api/secrets"
	"github.com/leinardi/runhold/internal/consumers"
	"github.com/leinardi/runhold/internal/db"
)

// TestSecretsResponse_NoValueField verifies the secrets list endpoint never
// returns a value, data, or spec field in any item — the critical security invariant.
func TestSecretsResponse_NoValueField(t *testing.T) {
	queries := openTestDB(t)

	err := queries.UpsertSecret(context.Background(), &db.UpsertSecretParams{
		SecretID: "sec-1",
		Name:     "db-pass",
	})
	if err != nil {
		t.Fatalf("upsert: %v", err)
	}

	hdl := secrets.New(queries, testProjector(queries), nil, nil, nil)
	req := httptest.NewRequestWithContext(
		context.Background(),
		http.MethodGet,
		"/api/secrets",
		http.NoBody,
	)
	rec := httptest.NewRecorder()
	hdl.List(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status: got %d want %d", rec.Code, http.StatusOK)
	}

	var resp struct {
		Items []map[string]any `json:"items"`
		Total int              `json:"total"`
	}

	err = json.NewDecoder(rec.Body).Decode(&resp)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}

	if resp.Total != 1 {
		t.Fatalf("total: got %d want 1", resp.Total)
	}

	item := resp.Items[0]

	for _, forbidden := range []string{"value", "data", "spec", "Value", "Data", "Spec"} {
		if _, ok := item[forbidden]; ok {
			t.Errorf("secret response must not contain field %q", forbidden)
		}
	}

	if item["secretId"] != "sec-1" {
		t.Errorf("secretId: got %v", item["secretId"])
	}
}

func TestSecretsGet_NotFound(t *testing.T) {
	queries := openTestDB(t)
	hdl := secrets.New(queries, testProjector(queries), nil, nil, nil)

	req := httptest.NewRequestWithContext(
		context.Background(),
		http.MethodGet,
		"/api/secrets/nonexistent",
		http.NoBody,
	)
	req = withChi(req, "id", "nonexistent")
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

func withChi(req *http.Request, key, value string) *http.Request {
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add(key, value)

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
