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
	"testing"

	"github.com/stretchr/testify/require"
)

// TestStats_OnDemand covers the v0.5 on-demand CPU/Mem path end-to-end (roadmap §16.5):
// GET /api/{containers,services}/{id}/stats dispatch a stats.containers action to the owning
// agent, which samples the local engine and returns a live reading.
//
// It also pins the auditing decision: sampling is a read, and reads are not audited
// (data-model.md), so a polling detail page must not append to the audit log.
func TestStats_OnDemand(t *testing.T) {
	requireCluster(t)

	fix, _ := newController(t, &controllerOpts{debugEndpoints: true})

	agentID, rawToken := fix.enroll(t, cluster.Manager.Name)
	launchAgent(t, fix.baseURL, agentID, rawToken, cluster.Manager.DockerHost)

	svcID := deployService(
		t,
		cluster,
		"wi6-stats",
		alpineImage,
		deployOpts{cmd: []string{"sleep", "3600"}},
	)

	// The container has to be Running before it can report CPU: a task that is still being
	// scheduled has no cgroup to read.
	var containerID string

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

	auditBefore := auditEventCount(t, fix)

	var containerStats struct {
		ContainerID string   `json:"containerId"`
		CPUPercent  *float64 `json:"cpuPercent"`
		MemoryBytes *uint64  `json:"memoryBytes"`
		SampledAt   string   `json:"sampledAt"`
		Error       string   `json:"error"`
	}

	status := fix.get(t, "/api/containers/"+containerID+"/stats", &containerStats)
	require.Equal(t, 200, status, "container stats must return 200")
	require.Empty(t, containerStats.Error, "container sample must not report an error")
	require.Equal(t, containerID, containerStats.ContainerID)
	require.NotNil(t, containerStats.CPUPercent, "a running container must report a CPU reading")
	require.NotNil(t, containerStats.MemoryBytes, "a running container must report memory")
	require.Positive(t, *containerStats.MemoryBytes, "a running container uses some memory")
	require.NotEmpty(t, containerStats.SampledAt, "sample must be timestamped")

	var serviceStats struct {
		ServiceID   string   `json:"serviceId"`
		CPUPercent  *float64 `json:"cpuPercent"`
		MemoryBytes *uint64  `json:"memoryBytes"`
		Containers  int      `json:"containers"`
		Sampled     int      `json:"sampled"`
	}

	status = fix.get(t, "/api/services/"+svcID+"/stats", &serviceStats)
	require.Equal(t, 200, status, "service stats must return 200")
	require.Equal(t, svcID, serviceStats.ServiceID)
	require.Equal(t, 1, serviceStats.Containers, "the single replica must be counted")
	require.Equal(t, 1, serviceStats.Sampled, "the single replica must be sampled")
	require.NotNil(t, serviceStats.MemoryBytes, "aggregate must carry the sampled memory")
	require.Positive(t, *serviceStats.MemoryBytes)

	require.Equal(t, auditBefore, auditEventCount(t, fix),
		"stats sampling is a read and must not write audit events")
}

// auditEventCount returns how many audit events the controller currently holds.
func auditEventCount(t *testing.T, fix *ctrlFixture) int {
	t.Helper()

	var result struct {
		Total int `json:"total"`
	}

	status := fix.get(t, "/api/audit", &result)
	require.Equal(t, 200, status, "audit list must return 200")

	return result.Total
}
