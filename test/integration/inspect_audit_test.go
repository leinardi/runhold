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

	"github.com/moby/moby/api/types/swarm"
	rawdocker "github.com/moby/moby/client"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/leinardi/runhold/internal/testenv"
)

// TestInspect_RecordsNoAudit pins the read-audit decision end to end: GET /api/{kind}/{id}/inspect
// dispatches a real inspect to the owning agent and hands back the daemon's document, and writes
// nothing to the audit log. The log is append-only with no retention, and the endpoint cannot tell
// an operator reading a spec from a detail page's own background refetch, so every row it wrote
// would be permanent noise.
func TestInspect_RecordsNoAudit(t *testing.T) {
	requireCluster(t)

	fix, _ := newController(t, &controllerOpts{debugEndpoints: true})

	// Created before the agent starts, so its first inventory carries the config.
	configID, configName := createConfig(t)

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
				SwarmServiceID string `json:"serviceId"`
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

	assertConfigInspectRedacted(t, fix, configID, configName)

	auditBefore := auditEventCount(t, fix)

	for _, path := range []string{
		"/api/services/" + svcID + "/inspect",
		"/api/containers/" + containerID + "/inspect",
		"/api/nodes/" + nodeID + "/inspect",
		"/api/configs/" + configID + "/inspect",
	} {
		var doc map[string]json.RawMessage

		status := fix.get(t, path, &doc)
		require.Equal(t, 200, status, "GET %s must return 200", path)
		require.NotEmpty(t, doc, "GET %s must return the daemon's document", path)
	}

	require.Equal(t, auditBefore, auditEventCount(t, fix),
		"an inspect is a read and must not write audit events")
}

// configPayload is a config's content as an operator might write it: a credential file.
const configPayload = "password=hunter2"

// createConfig creates a config holding configPayload and returns its ID and name.
func createConfig(t *testing.T) (configID, name string) {
	t.Helper()

	rawCli := clusterClient(t)
	name = testenv.ResourceName(cluster.Spec.EnvID, "inspect-config")

	created, err := rawCli.ConfigCreate(t.Context(), rawdocker.ConfigCreateOptions{
		Spec: swarm.ConfigSpec{
			Annotations: swarm.Annotations{Name: name},
			Data:        []byte(configPayload),
		},
	})
	require.NoError(t, err, "create config")
	removeConfigAtCleanup(t, rawCli, created.ID)

	return created.ID, name
}

// assertConfigInspectRedacted waits for the config in the inventory and checks that its Inspect
// keeps the metadata and replaces the payload.
func assertConfigInspectRedacted(t *testing.T, fix *ctrlFixture, configID, name string) {
	t.Helper()

	listed := poll(t, inventoryWait, func() bool {
		var configs struct {
			Items []struct {
				ConfigID string `json:"configId"`
			} `json:"items"`
		}

		fix.get(t, "/api/configs", &configs)

		for _, item := range configs.Items {
			if item.ConfigID == configID {
				return true
			}
		}

		return false
	})
	require.True(t, listed, "the config must appear in the inventory within %s", inventoryWait)

	// Docker's own field names, decoded generically rather than re-declared in camelCase.
	var doc map[string]any

	status := fix.get(t, "/api/configs/"+configID+"/inspect", &doc)
	require.Equal(t, 200, status, "config inspect must return 200")

	spec, _ := doc["Spec"].(map[string]any)
	assert.Equal(t, name, spec["Name"], "the config's metadata must be kept")
	assert.Equal(t, "[redacted]", spec["Data"], "the config's payload must be redacted")
}
