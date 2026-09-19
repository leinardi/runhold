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
	"testing"

	"github.com/stretchr/testify/require"
)

// TestInspect_RecordsNoAudit pins the read-audit decision end to end: GET /api/{kind}/{id}/inspect
// dispatches a real inspect to the owning agent and hands back the daemon's document, and writes
// nothing to the audit log. The log is append-only with no retention, and the endpoint cannot tell
// an operator reading a spec from a detail page's own background refetch, so every row it wrote
// would be permanent noise.
func TestInspect_RecordsNoAudit(t *testing.T) {
	requireCluster(t)

	fix, _ := newController(t, &controllerOpts{debugEndpoints: true})

	agentID, rawToken := fix.enroll(t, cluster.Manager.Name)
	launchAgent(t, fix.baseURL, agentID, rawToken, cluster.Manager.DockerHost)

	svcID := deployService(
		t,
		cluster,
		"inspect-unaudited",
		alpineImage,
		deployOpts{cmd: []string{"sleep", "3600"}},
	)

	var (
		containerID string
		nodeID      string
	)

	up := poll(t, containerRegisterWait, func() bool {
		var result struct {
			Items []struct {
				ContainerID    string `json:"containerId"`
				Status         string `json:"status"`
				SwarmServiceID string `json:"swarmServiceId"`
			} `json:"items"`
		}

		fix.get(t, "/api/containers", &result)

		for _, item := range result.Items {
			if item.SwarmServiceID == svcID && item.Status == "running" {
				containerID = item.ContainerID

				return true
			}
		}

		return false
	})
	require.True(t, up, "a running container for %s must appear within %s",
		svcID, containerRegisterWait)

	bound := poll(t, inventoryWait, func() bool {
		var nodes []struct {
			NodeID  string  `json:"nodeId"`
			AgentID *string `json:"agentId"`
		}

		fix.get(t, "/api/nodes", &nodes)

		for _, node := range nodes {
			if node.AgentID != nil && *node.AgentID == agentID {
				nodeID = node.NodeID

				return true
			}
		}

		return false
	})
	require.True(t, bound, "the manager node must be bound to its agent within %s", inventoryWait)

	auditBefore := auditEventCount(t, fix)

	for _, path := range []string{
		"/api/services/" + svcID + "/inspect",
		"/api/containers/" + containerID + "/inspect",
		"/api/nodes/" + nodeID + "/inspect",
	} {
		var doc map[string]json.RawMessage

		status := fix.get(t, path, &doc)
		require.Equal(t, 200, status, "GET %s must return 200", path)
		require.NotEmpty(t, doc, "GET %s must return the daemon's document", path)
	}

	require.Equal(t, auditBefore, auditEventCount(t, fix),
		"an inspect is a read and must not write audit events")
}
