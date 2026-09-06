//go:build integration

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

package integration_test

import (
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/leinardi/runhold/internal/audit"
	"github.com/leinardi/runhold/internal/config"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/registry"
	"github.com/leinardi/runhold/internal/server"
)

// TestAuth_RolesAndTokens exercises viewer and admin RBAC with api_tokens mode.
func TestAuth_RolesAndTokens(t *testing.T) {
	requireCluster(t)

	viewerTokFile := t.TempDir() + "/viewer.token"
	adminTokFile := t.TempDir() + "/admin.token"

	require.NoError(t, os.WriteFile(viewerTokFile, []byte("viewer-tok"), 0o600))
	require.NoError(t, os.WriteFile(adminTokFile, []byte("admin-tok"), 0o600))

	sqlDB, err := db.Open(t.Context(), ":memory:")
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqlDB.Close() })

	err = db.Migrate(t.Context(), sqlDB)
	require.NoError(t, err)

	queries := db.New(sqlDB)
	auditor := audit.New(queries)

	authCfg := config.AuthConfig{
		BootstrapToken: testBootstrapToken,
		Mode:           config.AuthModeAPITokens,
		APITokens: []config.APITokenAuthConfig{
			{Name: "viewer", Role: "viewer", TokenFile: viewerTokFile},
			{Name: "admin", Role: "admin", TokenFile: adminTokFile},
		},
	}

	srv := server.New(
		config.ServerConfig{},
		authCfg,
		config.ImageConfig{},
		config.TerminalConfig{},
		config.MaintenanceConfig{},
		config.InventoryConfig{CompletenessStaleAfter: time.Minute},
		config.ResourcesConfig{ReclaimCandidateAfter: time.Hour},
		config.NotificationsConfig{},
		config.MetricsConfig{},
		config.AgentsConfig{},
		config.TelemetryConfig{},
		nil,
		auditor,
		queries,
		registry.New(nil, 0),
	)
	testSrv := httptest.NewServer(srv.Handler())
	t.Cleanup(testSrv.Close)

	cli := testSrv.Client()
	baseURL := testSrv.URL

	t.Run("viewer_can_list_agents", func(subT *testing.T) {
		status := requestWithToken(subT, cli, baseURL, http.MethodGet, "/api/agents", "viewer-tok")
		assert.Equal(subT, http.StatusOK, status)
	})

	t.Run("viewer_cannot_restart_service", func(subT *testing.T) {
		status := requestWithToken(
			subT,
			cli,
			baseURL,
			http.MethodPost,
			"/api/services/fake-svc/restart",
			"viewer-tok",
		)
		assert.Equal(subT, http.StatusForbidden, status)
	})

	t.Run("admin_restart_unknown_returns_404", func(subT *testing.T) {
		status := requestWithToken(
			subT,
			cli,
			baseURL,
			http.MethodPost,
			"/api/services/fake-svc/restart",
			"admin-tok",
		)
		assert.Equal(subT, http.StatusNotFound, status)
	})

	t.Run("no_token_returns_401", func(subT *testing.T) {
		req, reqErr := http.NewRequestWithContext(
			subT.Context(),
			http.MethodGet,
			baseURL+"/api/agents",
			http.NoBody,
		)
		require.NoError(subT, reqErr)

		resp, respErr := cli.Do(req)
		require.NoError(subT, respErr)
		defer func() { _ = resp.Body.Close() }()

		assert.Equal(subT, http.StatusUnauthorized, resp.StatusCode)
	})
}
