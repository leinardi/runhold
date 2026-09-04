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
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"

	"github.com/leinardi/runhold/internal/audit"
	"github.com/leinardi/runhold/internal/config"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/registry"
	"github.com/leinardi/runhold/internal/server"
)

// newTerminalTestServer starts an httptest.Server wired with the given auth and terminal
// config, backed by a real in-memory SQLite database.
//
//nolint:gocritic // config structs passed by value intentionally; test callers use inline literals
func newTerminalTestServer(
	t *testing.T,
	authCfg config.AuthConfig,
	terminalCfg config.TerminalConfig,
) *httptest.Server {
	t.Helper()

	sqlDB, err := db.Open(context.Background(), ":memory:")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}

	t.Cleanup(func() { _ = sqlDB.Close() })

	err = db.Migrate(context.Background(), sqlDB)
	if err != nil {
		t.Fatalf("migrate db: %v", err)
	}

	queries := db.New(sqlDB)
	srv := server.New(
		config.ServerConfig{Addr: ":0"},
		authCfg,
		config.ImageConfig{},
		terminalCfg,
		config.MaintenanceConfig{},
		config.InventoryConfig{CompletenessStaleAfter: time.Minute},
		config.ResourcesConfig{ReclaimCandidateAfter: time.Hour},
		config.NotificationsConfig{},
		config.MetricsConfig{},
		config.AgentsConfig{},
		config.TelemetryConfig{},
		nil,
		audit.New(queries),
		queries,
		registry.New(nil, 0),
	)
	testSrv := httptest.NewServer(srv.Handler())
	t.Cleanup(testSrv.Close)

	return testSrv
}

// TestTerminalStream_Disabled403 covers WP4: enabled=false must reject before the WebSocket
// upgrade with a plain HTTP 403, not a WS-level error frame.
func TestTerminalStream_Disabled403(t *testing.T) {
	t.Parallel()

	sq := newTerminalTestServer(t, config.AuthConfig{}, config.TerminalConfig{Enabled: false})

	req, err := http.NewRequestWithContext(
		context.Background(),
		http.MethodGet,
		sq.URL+"/api/stream/terminal?containerId=whatever",
		http.NoBody,
	)
	if err != nil {
		t.Fatalf("build request: %v", err)
	}

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("execute request: %v", err)
	}

	defer resp.Body.Close()

	if resp.StatusCode != http.StatusForbidden {
		t.Errorf("status = %d, want %d", resp.StatusCode, http.StatusForbidden)
	}
}

// TestTerminalStream_ViewerForbidden covers WP4: a viewer-role caller must be rejected by the
// admin RBAC gate before ever reaching the handler (no WebSocket upgrade attempted).
func TestTerminalStream_ViewerForbidden(t *testing.T) {
	t.Parallel()

	tokenFile := filepath.Join(t.TempDir(), "viewer.token")

	err := os.WriteFile(tokenFile, []byte("viewer-tok"), 0o600)
	if err != nil {
		t.Fatalf("write token file: %v", err)
	}

	authCfg := config.AuthConfig{
		Mode: config.AuthModeAPITokens,
		APITokens: []config.APITokenAuthConfig{
			{Name: "viewer", Role: "viewer", TokenFile: tokenFile},
		},
	}

	sq := newTerminalTestServer(t, authCfg, config.TerminalConfig{Enabled: true})

	req, err := http.NewRequestWithContext(
		context.Background(),
		http.MethodGet,
		sq.URL+"/api/stream/terminal?containerId=whatever",
		http.NoBody,
	)
	if err != nil {
		t.Fatalf("build request: %v", err)
	}

	req.Header.Set("Authorization", "Bearer viewer-tok")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("execute request: %v", err)
	}

	defer resp.Body.Close()

	if resp.StatusCode != http.StatusForbidden {
		t.Errorf("status = %d, want %d", resp.StatusCode, http.StatusForbidden)
	}
}

// TestTerminalStream_MissingContainer_ErrorFrame covers WP4: once the WebSocket has upgraded,
// a resolution failure (unknown container) cannot be reported as an HTTP status — it must
// arrive as an error frame over the socket.
func TestTerminalStream_MissingContainer_ErrorFrame(t *testing.T) {
	t.Parallel()

	sq := newTerminalTestServer(t, config.AuthConfig{}, config.TerminalConfig{
		Enabled:       true,
		DefaultShells: []string{"/bin/sh"},
	})

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	wsURL := "ws" + sq.URL[len("http"):] + "/api/stream/terminal?containerId=does-not-exist"

	//nolint:bodyclose // response body consumed internally by websocket upgrade handshake
	conn, _, err := websocket.Dial(ctx, wsURL, nil)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}

	defer conn.CloseNow()

	var frame struct {
		Type    string `json:"type"`
		Code    string `json:"code"`
		Message string `json:"message"`
	}

	err = wsjson.Read(ctx, conn, &frame)
	if err != nil {
		t.Fatalf("read error frame: %v", err)
	}

	if frame.Type != "error" {
		t.Errorf("type = %q, want error", frame.Type)
	}

	if frame.Code != "not_found" {
		t.Errorf("code = %q, want not_found", frame.Code)
	}
}
