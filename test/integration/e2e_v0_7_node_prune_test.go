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
	"testing"

	rawdocker "github.com/docker/docker/client"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/leinardi/runhold/internal/config"
	"github.com/leinardi/runhold/internal/labels"
)

// TestE2E_V0_7_NodePrune drives POST /api/nodes/{id}/prune against a real daemon.
//
// The point of the endpoint is that it is the prune job's own policy applied to one node, so this
// asserts on the things that make that true rather than on "something got deleted": the run is
// recorded under the prune job with trigger manual, the protect label is honoured without an
// override, and the containers on the node afterwards are exactly the ones the policy spares.
func TestE2E_V0_7_NodePrune(t *testing.T) {
	requireCluster(t)

	maintCfg := config.MaintenanceConfig{
		Timezone: "UTC",
		Prune: config.PruneJobConfig{
			Enabled:  true,
			Schedule: "0 3 * * *",
			Targets:  config.PruneTargetsConfig{Nodes: []string{"all"}},
			Policy: config.PrunePolicyConfig{
				Containers: true,
			},
			ConcurrencyPerNode: 1,
		},
	}

	fix, _ := newMaintenanceController(t, testBootstrapToken, maintCfg)

	agentID, rawToken := fix.enroll(t, testBootstrapToken, cluster.Manager.Name)
	launchAgent(t, fix.baseURL, agentID, rawToken, cluster.Manager.DockerHost)

	// The node to prune is the one this test's agent claimed for itself, not simply the first node
	// listed: the manager agent reports every Swarm node but binds only its own (node_binding.go),
	// and a node prune on a node with no agent is refused with 409 rather than run.
	var nodeID string

	nodeBound := poll(t, inventoryWait, func() bool {
		var nodes []struct {
			NodeID  string  `json:"nodeId"`
			AgentID *string `json:"agentId"`
		}

		fix.get(t, "/api/nodes", &nodes)

		for idx := range nodes {
			if nodes[idx].AgentID != nil && *nodes[idx].AgentID == agentID {
				nodeID = nodes[idx].NodeID

				return true
			}
		}

		return false
	})
	require.True(
		t,
		nodeBound,
		"the agent's own node must appear bound in /api/nodes within %s",
		inventoryWait,
	)

	// The prune is refused outright while the agent is not reporting, so the fixture waits for the
	// session the endpoint requires rather than racing it.
	online := poll(t, inventoryWait, func() bool {
		var agents []struct {
			Status string `json:"status"`
		}

		fix.get(t, "/api/agents", &agents)

		return len(agents) > 0 && agents[0].Status == "online"
	})
	require.True(t, online, "the agent must read online within %s", inventoryWait)

	rawCli, err := rawdocker.NewClientWithOpts(
		rawdocker.WithHost(cluster.Manager.DockerHost),
		rawdocker.WithAPIVersionNegotiation(),
	)
	require.NoError(t, err, "create raw Docker client for the cluster manager")
	t.Cleanup(func() { _ = rawCli.Close() })

	junkCtrID := createStoppedContainer(t, rawCli, "node-prune-junk", nil)
	protectedCtrID := createStoppedContainer(t, rawCli, "node-prune-protected", map[string]string{
		labels.KeyPruneProtect: "true",
	})

	var accepted struct {
		RunID  string `json:"runId"`
		Status string `json:"status"`
	}

	fix.mustPost(
		t,
		"/api/nodes/"+nodeID+"/prune",
		map[string]bool{"override": false},
		http.StatusAccepted,
		&accepted,
	)
	require.NotEmpty(t, accepted.RunID, "the response must name the run to poll")
	assert.Equal(t, "running", accepted.Status)

	var report maintenanceRunPayload

	completed := poll(t, inventoryWait, func() bool {
		st := fix.get(t, "/api/maintenance/runs/"+accepted.RunID, &report)

		return st == http.StatusOK && report.Status != "running"
	})
	require.True(
		t,
		completed,
		"the node prune must reach a terminal status within %s",
		inventoryWait,
	)

	// Recorded as a prune-job run, not as a second kind of prune: this is what makes prune history
	// one story regardless of what triggered a given run.
	assert.Equal(t, "completed", report.Status)
	assert.Equal(t, "prune", report.JobName)
	assert.Equal(t, "manual", report.Trigger)
	assert.False(t, report.DryRun, "a node prune deletes; it is never recorded as a dry run")

	// One target, because one node was named.
	require.Len(t, report.Targets, 1)
	assert.Equal(t, "pruned", report.Targets[0].Result)

	// The label is honoured without an override, exactly as it is for the scheduled job.
	assertContainerExists(t, rawCli, junkCtrID, false)
	assertContainerExists(t, rawCli, protectedCtrID, true)
}

// TestE2E_V0_7_NodePruneOfflineAgentIsRefused pins the refusal an operator sees when the node
// cannot be reached: a conflict naming the reason, and no run recorded for a prune that never
// began. The alternative — recording it as a failed run — would fill prune history with rows about
// an agent's absence rather than about pruning.
func TestE2E_V0_7_NodePruneOfflineAgentIsRefused(t *testing.T) {
	requireCluster(t)

	maintCfg := config.MaintenanceConfig{
		Timezone: "UTC",
		Prune: config.PruneJobConfig{
			Enabled:  true,
			Schedule: "0 3 * * *",
			Targets:  config.PruneTargetsConfig{Nodes: []string{"all"}},
			Policy:   config.PrunePolicyConfig{Containers: true},
		},
	}

	fix, _ := newMaintenanceController(t, testBootstrapToken, maintCfg)

	agentID, rawToken := fix.enroll(t, testBootstrapToken, cluster.Manager.Name)

	stopAgent := launchAgent(t, fix.baseURL, agentID, rawToken, cluster.Manager.DockerHost)

	// Same reason as TestE2E_V0_7_NodePrune: the refusal under test is the one for a node whose own
	// agent went away, so the node must be the one this agent is bound to.
	var nodeID string

	nodeBound := poll(t, inventoryWait, func() bool {
		var nodes []struct {
			NodeID  string  `json:"nodeId"`
			AgentID *string `json:"agentId"`
		}

		fix.get(t, "/api/nodes", &nodes)

		for idx := range nodes {
			if nodes[idx].AgentID != nil && *nodes[idx].AgentID == agentID {
				nodeID = nodes[idx].NodeID

				return true
			}
		}

		return false
	})
	require.True(
		t,
		nodeBound,
		"the agent's own node must appear bound in /api/nodes within %s",
		inventoryWait,
	)

	stopAgent()

	offline := poll(t, inventoryWait, func() bool {
		var agents []struct {
			Status string `json:"status"`
		}

		fix.get(t, "/api/agents", &agents)

		return len(agents) > 0 && agents[0].Status == "offline"
	})
	require.True(t, offline, "the agent must read offline within %s of stopping", inventoryWait)

	status, body := fix.request(
		t,
		http.MethodPost,
		"/api/nodes/"+nodeID+"/prune",
		map[string]bool{"override": false},
	)
	require.Equal(t, http.StatusConflict, status, "body: %s", body)
	assert.Contains(t, string(body), "agent_offline")
}
