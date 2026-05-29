/*
 * Copyright 2026 Roberto Leinardi.
 *
 * Licensed under the Apache License, Version 2.0 (the "License");
 * you may not use this file except in compliance with the License.
 * You may obtain a copy of the License at
 *
 *     https://www.apache.org/licenses/LICENSE-2.0
 *
 * Unless required by applicable law or agreed to in writing, software
 * distributed under the License is distributed on an "AS IS" BASIS,
 * WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
 * See the License for the specific language governing permissions and
 * limitations under the License.
 */

package server_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/leinardi/driftlock/internal/audit"
	"github.com/leinardi/driftlock/internal/config"
	"github.com/leinardi/driftlock/internal/server"
)

type noopAuditor struct{}

func (noopAuditor) Record(_ context.Context, _ *audit.Event) error { return nil }

func newTestServer(t *testing.T) http.Handler {
	t.Helper()

	cfg := config.ServerConfig{Addr: ":0"}
	srv := server.New(cfg, noopAuditor{})

	return srv.Handler()
}

func TestHealthz(t *testing.T) {
	handler := newTestServer(t)
	req := httptest.NewRequestWithContext(
		context.Background(),
		http.MethodGet,
		"/healthz",
		http.NoBody,
	)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Errorf("got %d, want %d", rec.Code, http.StatusOK)
	}
}

func TestReadyz(t *testing.T) {
	handler := newTestServer(t)
	req := httptest.NewRequestWithContext(
		context.Background(),
		http.MethodGet,
		"/readyz",
		http.NoBody,
	)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Errorf("got %d, want %d", rec.Code, http.StatusOK)
	}
}

func TestDebugAudit(t *testing.T) {
	handler := newTestServer(t)
	req := httptest.NewRequestWithContext(
		context.Background(),
		http.MethodPost,
		"/api/_debug/audit",
		http.NoBody,
	)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusCreated {
		t.Errorf("got %d, want %d", rec.Code, http.StatusCreated)
	}
}

func TestMetrics(t *testing.T) {
	handler := newTestServer(t)
	req := httptest.NewRequestWithContext(
		context.Background(),
		http.MethodGet,
		"/metrics",
		http.NoBody,
	)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Errorf("got %d, want %d", rec.Code, http.StatusOK)
	}
}
