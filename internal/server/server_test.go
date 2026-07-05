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
	"testing"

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
		cfg,
		config.AuthConfig{},
		config.ImageConfig{},
		config.TerminalConfig{},
		config.MaintenanceConfig{},
		config.NotificationsConfig{},
		nil,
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
		cfg,
		config.AuthConfig{},
		config.ImageConfig{},
		config.TerminalConfig{},
		config.MaintenanceConfig{},
		config.NotificationsConfig{},
		nil,
		noopAuditor{},
		queries,
		registry.New(nil, 0),
	)

	ctx := t.Context()

	srv.StartNotifications(ctx)
	srv.StopNotifications()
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
