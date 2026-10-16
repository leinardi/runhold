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
	"database/sql"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/leinardi/runhold/internal/audit"
	"github.com/leinardi/runhold/internal/config"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/registry"
	"github.com/leinardi/runhold/internal/server"
)

type noopAuditor struct{}

func (noopAuditor) Record(_ context.Context, _ *audit.Event) error { return nil }

func newTestServer(t *testing.T) http.Handler {
	t.Helper()

	cfg := config.ServerConfig{Addr: ":0"}
	queries := db.New(&sql.DB{})
	srv := server.New(
		&config.Config{
			Auth:      config.AuthConfig{Mode: config.AuthModeNone},
			Server:    cfg,
			Inventory: config.InventoryConfig{CompletenessStaleAfter: time.Minute},
			Resources: config.ResourcesConfig{ReclaimCandidateAfter: time.Hour},
		},
		noopAuditor{},
		queries,
		registry.New(nil, 0),
	)

	return srv.Handler()
}

// TestStartStopNotifications proves the notification engine is actually wired into the server
// (constructed in server.New, subscribed via StartNotifications, cleanly unsubscribed via
// StopNotifications) rather than only exercised by internal/notify's own unit tests.
func TestStartStopNotifications(t *testing.T) {
	cfg := config.ServerConfig{Addr: ":0"}
	queries := db.New(&sql.DB{})
	srv := server.New(
		&config.Config{
			Auth:      config.AuthConfig{Mode: config.AuthModeNone},
			Server:    cfg,
			Inventory: config.InventoryConfig{CompletenessStaleAfter: time.Minute},
			Resources: config.ResourcesConfig{ReclaimCandidateAfter: time.Hour},
		},
		noopAuditor{},
		queries,
		registry.New(nil, 0),
	)

	ctx := t.Context()

	srv.StartNotifications(ctx)
	srv.StopNotifications(ctx)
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

	assertSecurityHeaders(t, "/healthz", rec.Header())
}

// assertSecurityHeaders checks the headers every response carries, whatever serves it (QA-41).
func assertSecurityHeaders(t *testing.T, path string, header http.Header) {
	t.Helper()

	for name, want := range map[string]string{
		"X-Content-Type-Options": "nosniff",
		"Referrer-Policy":        "same-origin",
		"X-Frame-Options":        "DENY",
	} {
		if got := header.Get(name); got != want {
			t.Errorf("%s: %s = %q, want %q", path, name, got, want)
		}
	}
}

// Every surface carries the security headers, and every API answer is no-store (QA-41, QA-42);
// the SPA's HTML is the one place the CSP is sent.
func TestSecurityHeaders_EverySurface(t *testing.T) {
	handler := newTestServer(t)

	for _, path := range []string{"/readyz", "/api/me", "/api/no-such-route", "/"} {
		req := httptest.NewRequestWithContext(
			context.Background(),
			http.MethodGet,
			path,
			http.NoBody,
		)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)

		assertSecurityHeaders(t, path, rec.Header())

		isAPI := strings.HasPrefix(path, "/api/")
		if got := rec.Header().Get("Cache-Control"); isAPI && got != "no-store" {
			t.Errorf("%s: Cache-Control = %q, want no-store", path, got)
		}

		if isAPI && rec.Header().Get("Content-Security-Policy") != "" {
			t.Errorf("%s: an API answer carries the HTML's CSP", path)
		}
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
	t.Setenv("RUNHOLD_DEBUG_ENDPOINTS", "true")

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

// TestDebugAudit_DisabledByDefault proves the route is absent in a normal deployment: an
// authenticated viewer must not be able to write arbitrary successful audit events.
func TestDebugAudit_DisabledByDefault(t *testing.T) {
	handler := newTestServer(t)
	req := httptest.NewRequestWithContext(
		context.Background(),
		http.MethodPost,
		"/api/_debug/audit",
		http.NoBody,
	)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Errorf("got %d, want %d", rec.Code, http.StatusNotFound)
	}
}

// newTestServerWithMetrics builds a server whose only non-zero config is the metrics section.
func newTestServerWithMetrics(t *testing.T, metricsCfg config.MetricsConfig) http.Handler {
	t.Helper()

	queries := db.New(&sql.DB{})
	srv := server.New(
		&config.Config{
			Auth:      config.AuthConfig{Mode: config.AuthModeNone},
			Server:    config.ServerConfig{Addr: ":0"},
			Inventory: config.InventoryConfig{CompletenessStaleAfter: time.Minute},
			Resources: config.ResourcesConfig{ReclaimCandidateAfter: time.Hour},
			Metrics:   metricsCfg,
		},
		noopAuditor{},
		queries,
		registry.New(nil, 0),
	)

	return srv.Handler()
}

func getBody(t *testing.T, handler http.Handler, path string) (status int, body string) {
	t.Helper()

	req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, path, http.NoBody)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	return rec.Code, rec.Body.String()
}

// TestMetricsDisabledByDefault proves the endpoint is not mounted unless explicitly enabled
// (metrics.md §7.8): /metrics falls through to the SPA handler, so whatever it returns, it is
// not the Prometheus exposition.
func TestMetricsDisabledByDefault(t *testing.T) {
	handler := newTestServerWithMetrics(t, config.MetricsConfig{})

	_, body := getBody(t, handler, "/metrics")

	if strings.Contains(body, "runhold_terminal_sessions_active") {
		t.Error("metrics exposition served while metrics.prometheus.enabled is false")
	}
}

func TestMetricsEnabled(t *testing.T) {
	handler := newTestServerWithMetrics(t, config.MetricsConfig{
		Prometheus: config.PrometheusConfig{Enabled: true, Path: "/metrics"},
	})

	code, body := getBody(t, handler, "/metrics")

	if code != http.StatusOK {
		t.Errorf("got %d, want %d", code, http.StatusOK)
	}

	if !strings.Contains(body, "runhold_terminal_sessions_active") {
		t.Error("metrics exposition missing runhold_terminal_sessions_active")
	}
}

// TestMetricsCustomPath covers an operator moving the endpoint off /metrics — the default path
// must then serve nothing.
func TestMetricsCustomPath(t *testing.T) {
	handler := newTestServerWithMetrics(t, config.MetricsConfig{
		Prometheus: config.PrometheusConfig{Enabled: true, Path: "/internal/metrics"},
	})

	code, body := getBody(t, handler, "/internal/metrics")

	if code != http.StatusOK {
		t.Errorf("got %d, want %d", code, http.StatusOK)
	}

	if !strings.Contains(body, "runhold_terminal_sessions_active") {
		t.Error("metrics exposition missing runhold_terminal_sessions_active")
	}

	_, defaultBody := getBody(t, handler, "/metrics")
	if strings.Contains(defaultBody, "runhold_terminal_sessions_active") {
		t.Error("metrics exposition served on /metrics after the path was moved")
	}
}

// TestMetricsEmptyPathFallsBackToDefault covers metrics.prometheus.enabled set without a path
// (possible via env override, which bypasses the YAML default).
func TestMetricsEmptyPathFallsBackToDefault(t *testing.T) {
	handler := newTestServerWithMetrics(t, config.MetricsConfig{
		Prometheus: config.PrometheusConfig{Enabled: true},
	})

	code, body := getBody(t, handler, "/metrics")

	if code != http.StatusOK {
		t.Errorf("got %d, want %d", code, http.StatusOK)
	}

	if !strings.Contains(body, "runhold_terminal_sessions_active") {
		t.Error("metrics exposition missing runhold_terminal_sessions_active")
	}
}
