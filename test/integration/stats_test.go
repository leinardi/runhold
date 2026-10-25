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
	"errors"
	"os"
	"testing"

	"github.com/moby/moby/api/types/container"
	rawdocker "github.com/moby/moby/client"
	"github.com/stretchr/testify/require"

	"github.com/leinardi/runhold/internal/testenv"
)

// envRequireNoCgroup makes the cgroup-driver-none fixture mandatory: set by
// make go-test-integration-nocgroup, where a host that cannot run it is a failure, not a skip.
const envRequireNoCgroup = "RUNHOLD_TEST_REQUIRE_NOCGROUP"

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

	auditBefore := auditEventCount(t, fix)

	var containerStats containerStatsBody

	status := fix.get(t, "/api/containers/"+containerID+"/stats", &containerStats)
	require.Equal(t, 200, status, "container stats must return 200")
	require.Empty(t, containerStats.Error, "container sample must not report an error")
	// The figures below are only this container's own when the engine confirmed it: a node daemon
	// without per-container cgroups would report the whole engine and still pass every check that
	// follows.
	require.Empty(t, containerStats.AccountingWarning,
		"node %s must confirm per-container cgroup accounting for this test to measure anything",
		cluster.Manager.Name)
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
		Unconfirmed int      `json:"unconfirmed"`
	}

	status = fix.get(t, "/api/services/"+svcID+"/stats", &serviceStats)
	require.Equal(t, 200, status, "service stats must return 200")
	require.Equal(t, svcID, serviceStats.ServiceID)
	require.Equal(t, 1, serviceStats.Containers, "the single replica must be counted")
	require.Equal(t, 1, serviceStats.Sampled, "the single replica must be sampled")
	require.Zero(t, serviceStats.Unconfirmed, "the replica's accounting must be confirmed")
	require.NotNil(t, serviceStats.MemoryBytes, "aggregate must carry the sampled memory")
	require.Positive(t, *serviceStats.MemoryBytes)

	require.Equal(t, auditBefore, auditEventCount(t, fix),
		"stats sampling is a read and must not write audit events")
}

// containerStatsBody is the ContainerStats response as these tests read it.
type containerStatsBody struct {
	ContainerID       string   `json:"containerId"`
	CPUPercent        *float64 `json:"cpuPercent"`
	MemoryBytes       *uint64  `json:"memoryBytes"`
	SampledAt         string   `json:"sampledAt"`
	Error             string   `json:"error"`
	AccountingWarning string   `json:"accountingWarning"`
}

// TestStats_NoCgroupAccounting covers an engine that reports `CgroupDriver: none` through a real
// agent: the reading keeps its figures and carries the cause, so the console can say they may
// cover the whole engine (edge-cases.md §15.17). The engine is a dedicated fixture rather than a
// cluster node, because the agents sample the dind nodes' inner daemons, which have cgroups
// whatever the outer daemon is.
//
// The aggregate side (an unconfirmed replica counted in `unconfirmed`) is covered by the handler
// tests: services/{id}/stats is Swarm-only, and this engine is a standalone one.
func TestStats_NoCgroupAccounting(t *testing.T) {
	engine, err := testenv.StartNoCgroupEngine(t.Context(), testenv.NewLogger())
	if errors.Is(err, testenv.ErrFixtureUnavailable) {
		if os.Getenv(envRequireNoCgroup) == "1" {
			t.Fatalf("%s=1 and the fixture cannot run here: %v", envRequireNoCgroup, err)
		}

		t.Skipf("cgroup-driver-none engine unavailable: %v", err)
	}

	require.NoError(t, err, "start the cgroup-driver-none engine")
	t.Cleanup(engine.Stop)

	cli := dockerClient(t, engine.DockerHost)
	pullTestImage(t, cli, alpineImage)

	created, err := cli.ContainerCreate(t.Context(), rawdocker.ContainerCreateOptions{
		Config: &container.Config{Image: alpineImage, Cmd: []string{"sleep", "3600"}},
		Name:   "runhold-nocgroup-stats",
	})
	require.NoError(t, err, "create the sampled container")
	t.Cleanup(func() { forceRemoveContainer(cli, created.ID) })

	_, err = cli.ContainerStart(t.Context(), created.ID, rawdocker.ContainerStartOptions{})
	require.NoError(t, err, "start the sampled container")

	fix, _ := newController(t, &controllerOpts{debugEndpoints: true})

	agentID, rawToken := fix.enroll(t, "nocgroup-engine")
	launchAgent(t, fix.baseURL, agentID, rawToken, engine.DockerHost)

	up := poll(t, containerRegisterWait, func() bool {
		var result struct {
			Items []struct {
				ContainerID string `json:"containerId"`
				Status      string `json:"status"`
			} `json:"items"`
		}

		fix.get(t, "/api/containers", &result)

		for _, item := range result.Items {
			if item.ContainerID == created.ID && item.Status == "running" {
				return true
			}
		}

		return false
	})
	require.True(t, up, "the container must appear running within %s", containerRegisterWait)

	var stats containerStatsBody

	status := fix.get(t, "/api/containers/"+created.ID+"/stats", &stats)
	require.Equal(t, 200, status, "container stats must return 200")
	require.Empty(t, stats.Error, "the sample itself must succeed")
	require.NotNil(t, stats.CPUPercent, "an unconfirmed reading keeps its CPU figure")
	require.NotNil(t, stats.MemoryBytes, "an unconfirmed reading keeps its memory figure")
	require.Equal(t, "cgroup_driver_none", stats.AccountingWarning,
		"the reading must say why its figures may cover the whole engine")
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
