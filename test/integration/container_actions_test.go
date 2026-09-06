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
	"database/sql"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/test/integration/fixtures"
)

// TestActions_RestartRemove verifies that a service restart is dispatched to a live
// agent and that a corresponding audit row is created and retrievable via the API.
func TestActions_RestartRemove(t *testing.T) {
	requireCluster(t)

	fix, _ := newController(t, &controllerOpts{debugEndpoints: true})
	dockerServiceID := fixtures.DeployNginxReplicated(t, cluster)
	agentID, rawToken := fix.enroll(t, testBootstrapToken, cluster.Manager.Name)
	launchAgent(t, fix.baseURL, agentID, rawToken, cluster.Manager.DockerHost)

	// Wait for the agent to appear.
	agentUp := poll(t, inventoryWait, func() bool {
		var result []map[string]any

		fix.get(t, "/api/agents", &result)

		return len(result) > 0
	})
	require.True(t, agentUp, "agent must appear in /api/agents within %s", inventoryWait)

	// Wait for the deployed Swarm service to appear in inventory.
	svcFound := poll(t, inventoryWait, func() bool {
		var result struct {
			Items []struct {
				ServiceID string `json:"serviceId"`
			} `json:"items"`
		}

		fix.get(t, "/api/services", &result)

		for _, item := range result.Items {
			if item.ServiceID == dockerServiceID {
				return true
			}
		}

		return false
	})
	require.True(
		t,
		svcFound,
		"service %s must appear in /api/services within %s",
		dockerServiceID,
		inventoryWait,
	)

	t.Run("service_restart_returns_202_and_creates_audit", func(subT *testing.T) {
		var accepted struct {
			OperationID string `json:"operationId"`
			Status      string `json:"status"`
		}

		fix.mustPost(
			subT,
			"/api/services/"+dockerServiceID+"/restart",
			nil,
			http.StatusAccepted,
			&accepted,
		)
		assert.NotEmpty(subT, accepted.OperationID, "operationId must be set in 202 response")
		assert.Equal(subT, "accepted", accepted.Status)

		// Dispatcher writes the audit row synchronously before returning 202.
		var auditRow map[string]any
		auditStatus := fix.get(subT, "/api/audit/"+accepted.OperationID, &auditRow)
		require.Equal(
			subT,
			http.StatusOK,
			auditStatus,
			"audit row for operation %s must exist",
			accepted.OperationID,
		)
		assert.Equal(subT, "service.restart", auditRow["action"])
	})
}

// TestActions_ProtectLabel verifies that the protect-label and swarm-managed guards
// return 409 before any dispatch reaches the agent.
func TestActions_ProtectLabel(t *testing.T) {
	requireCluster(t)

	fix, _ := newController(t, &controllerOpts{debugEndpoints: true})

	t.Run("service_remove_blocked_by_protect_label", func(subT *testing.T) {
		realAgentID, _ := fix.enroll(subT, testBootstrapToken, "protect-svc-node")
		upsertErr := fix.queries.UpsertService(subT.Context(), &db.UpsertServiceParams{
			ServiceID:   "svc-protect-001",
			AgentID:     sql.NullString{String: realAgentID, Valid: true},
			Name:        "protected-svc",
			Mode:        "replicated",
			ImageRef:    "nginx:alpine",
			CollectedAt: time.Now().UTC().Format(time.RFC3339),
			Labels:      sql.NullString{String: `{"runhold.prune.protect":"true"}`, Valid: true},
		})
		require.NoError(subT, upsertErr, "upsert protected service")

		status, body := fix.request(subT, http.MethodDelete, "/api/services/svc-protect-001", nil)
		assert.Equal(
			subT,
			http.StatusConflict,
			status,
			"DELETE protected service: %s",
			string(body),
		)
	})

	t.Run("swarm_managed_container_stop_returns_409", func(subT *testing.T) {
		realAgentID, _ := fix.enroll(subT, testBootstrapToken, "protect-ctr-node")
		upsertErr := fix.queries.UpsertContainer(subT.Context(), &db.UpsertContainerParams{
			ContainerID:  "ctr-swarm-001",
			AgentID:      sql.NullString{String: realAgentID, Valid: true},
			Name:         "swarm-ctr",
			ImageRef:     "nginx:alpine",
			Status:       "running",
			RestartCount: 0,
			CollectedAt:  time.Now().UTC().Format(time.RFC3339),
			Labels: sql.NullString{
				String: `{"com.docker.swarm.service.id":"svc-abc"}`,
				Valid:  true,
			},
			SwarmServiceID: sql.NullString{String: "svc-abc", Valid: true},
		})
		require.NoError(subT, upsertErr, "upsert swarm-managed container")

		status, body := fix.request(
			subT,
			http.MethodPost,
			"/api/containers/ctr-swarm-001/stop",
			nil,
		)
		assert.Equal(
			subT,
			http.StatusConflict,
			status,
			"POST swarm container stop: %s",
			string(body),
		)
	})
}
