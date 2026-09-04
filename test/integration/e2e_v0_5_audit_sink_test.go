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
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/leinardi/runhold/internal/audit"
	"github.com/leinardi/runhold/internal/config"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/registry"
	"github.com/leinardi/runhold/internal/server"
)

// TestE2E_V0_5_AuditWebhookSink drives the real controller audit path (busAuditor → SinkAuditor →
// dbAuditor): an audited operation is persisted, exported to an external webhook with a populated
// operationId, and the sink's delivery health is surfaced on /readyz (security.md §5.7).
func TestE2E_V0_5_AuditWebhookSink(t *testing.T) {
	// _debug/audit is gated behind this env var (server.go) and never set in a real deployment;
	// this test needs it to generate an audit row without driving a real mutating action.
	t.Setenv("RUNHOLD_DEBUG_ENDPOINTS", "true")

	received := make(chan map[string]any, 4)
	hook := httptest.NewServer(http.HandlerFunc(func(resp http.ResponseWriter, req *http.Request) {
		var payload map[string]any

		_ = json.NewDecoder(req.Body).Decode(&payload)
		received <- payload

		resp.WriteHeader(http.StatusOK)
	}))
	defer hook.Close()

	sqlDB, err := db.Open(t.Context(), ":memory:")
	require.NoError(t, err, "open in-memory DB")
	t.Cleanup(func() { _ = sqlDB.Close() })

	err = db.Migrate(t.Context(), sqlDB)
	require.NoError(t, err, "migrate DB")

	queries := db.New(sqlDB)

	sinks, err := audit.SinksFromConfig(config.AuditConfig{
		Sinks: []config.AuditSinkConfig{{Type: "webhook", URL: hook.URL}},
	})
	require.NoError(t, err, "build audit sinks")

	sinkAud := audit.NewSinkAuditor(audit.New(queries), sinks)
	t.Cleanup(sinkAud.Close)

	srv := server.New(
		config.ServerConfig{},
		config.AuthConfig{BootstrapToken: testBootstrapToken},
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
		sinkAud,
		queries,
		registry.New(nil, 0),
	)

	testSrv := httptest.NewServer(srv.Handler())
	t.Cleanup(testSrv.Close)

	fix := &ctrlFixture{baseURL: testSrv.URL, queries: queries, client: testSrv.Client()}

	// _debug/audit records an event with an empty OperationID, exactly like terminal/maintenance
	// callers — the dbAuditor must generate one and the sink must export it.
	fix.mustPost(t, "/api/_debug/audit", map[string]any{}, http.StatusCreated, nil)

	select {
	case payload := <-received:
		opID, _ := payload["operationId"].(string)
		require.NotEmpty(t, opID, "exported audit event must carry a non-empty operationId")
		require.Equal(t, "debug_write", payload["action"], "exported action")
	case <-time.After(5 * time.Second):
		t.Fatal("webhook did not receive the audit event")
	}

	var ready struct {
		Status     string `json:"status"`
		AuditSinks []struct {
			Type    string `json:"type"`
			Target  string `json:"target"`
			Healthy bool   `json:"healthy"`
		} `json:"auditSinks"`
	}

	status := fix.get(t, "/readyz", &ready)
	require.Equal(t, http.StatusOK, status, "readyz status")
	require.Len(t, ready.AuditSinks, 1, "readyz must surface the configured sink")
	require.Equal(t, "webhook", ready.AuditSinks[0].Type)
	require.True(
		t,
		ready.AuditSinks[0].Healthy,
		"webhook sink should be healthy after a 200 delivery",
	)
}
