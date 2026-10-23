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
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/moby/moby/api/types/container"
	rawdocker "github.com/moby/moby/client"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/leinardi/runhold/internal/dockerclient"
	"github.com/leinardi/runhold/internal/testenv"
	"github.com/leinardi/runhold/test/integration/fixtures"
)

// TestInventory_NodesAndAudit verifies that an agent connects, sends inventory,
// and the audit endpoints reflect recorded events.
func TestInventory_NodesAndAudit(t *testing.T) {
	requireCluster(t)

	fix, _ := newController(t, &controllerOpts{debugEndpoints: true})

	agentID, rawToken := fix.enroll(t, cluster.Manager.Name)
	launchAgent(t, fix.baseURL, agentID, rawToken, cluster.Manager.DockerHost)

	// Wait for the agent to appear in /api/agents.
	agentUp := poll(t, inventoryWait, func() bool {
		var result []map[string]any

		fix.get(t, "/api/agents", &result)

		return len(result) > 0
	})

	require.True(t, agentUp, "agent must appear in /api/agents within %s", inventoryWait)

	t.Run("nodes_populated", func(subT *testing.T) {
		ok := poll(subT, inventoryWait, func() bool {
			var result []map[string]any

			fix.get(subT, "/api/nodes", &result)

			return len(result) > 0
		})

		assert.True(subT, ok, "nodes inventory must be populated")
	})

	t.Run("audit_list_after_debug_event", func(subT *testing.T) {
		status, _ := fix.request(subT, http.MethodPost, "/api/_debug/audit", nil)
		require.Equal(subT, http.StatusCreated, status, "debug audit write")

		var result struct {
			Events []struct {
				OperationID string `json:"operationId"`
			} `json:"events"`
			Meta struct {
				Total int `json:"total"`
			} `json:"meta"`
		}

		fix.get(subT, "/api/audit", &result)
		assert.Positive(subT, result.Meta.Total)
	})

	t.Run("audit_get_by_operation_id", func(subT *testing.T) {
		// Record one more debug event so we have something to fetch.
		status, _ := fix.request(subT, http.MethodPost, "/api/_debug/audit", nil)
		require.Equal(subT, http.StatusCreated, status)

		var listResult struct {
			Events []struct {
				OperationID string `json:"operationId"`
			} `json:"events"`
		}

		fix.get(subT, "/api/audit", &listResult)
		require.NotEmpty(subT, listResult.Events)

		opID := listResult.Events[0].OperationID
		status = fix.get(subT, "/api/audit/"+opID, nil)
		assert.Equal(subT, http.StatusOK, status, "GET /api/audit/%s", opID)
	})

	t.Run("audit_not_found_returns_404", func(subT *testing.T) {
		status := fix.get(subT, "/api/audit/nonexistent-op-id", nil)
		assert.Equal(subT, http.StatusNotFound, status)
	})

	t.Run("audit_filter_by_actor", func(subT *testing.T) {
		var result struct {
			Events []map[string]any `json:"events"`
			Meta   struct {
				Total int `json:"total"`
			} `json:"meta"`
		}

		fix.get(subT, "/api/audit?actor=debug", &result)
		// The debug endpoint writes actor="debug"; ensure filter works.
		for _, evt := range result.Events {
			assert.Equal(subT, "debug", evt["actor"])
		}
	})
}

// TestInventory_Read verifies that all inventory list endpoints return 200.
func TestInventory_Read(t *testing.T) {
	requireCluster(t)

	fix, _ := newController(t, &controllerOpts{debugEndpoints: true})

	endpoints := []string{
		"/api/nodes",
		"/api/services",
		"/api/tasks",
		"/api/containers",
		"/api/networks",
		"/api/volumes",
		"/api/configs",
		"/api/secrets",
	}

	for _, ep := range endpoints {
		t.Run(fmt.Sprintf("GET_%s_returns_200", ep), func(subT *testing.T) {
			status := fix.get(subT, ep, nil)
			assert.Equal(subT, http.StatusOK, status)
		})
	}
}

// TestInventory_ContainerState pins the two container facts a list response does not carry:
// the healthcheck verdict and the restart counter.
//
// Both are read from a per-container inspect, and there is no unit test that can prove it — the
// engine is the only source. They matter because the current-problems projection reports a running
// container that is unhealthy, and one that is restarting now rather than one that restarted once
// months ago; if either field silently stayed at its zero value, both of those problems would
// simply never be reported, and every test below the engine would still pass.
func TestInventory_ContainerState(t *testing.T) {
	requireCluster(t)

	rawCli := clusterClient(t)

	runholdCli, err := dockerclient.NewWithHost(cluster.Manager.DockerHost)
	require.NoError(t, err, "create Runhold Docker client for the cluster manager")
	t.Cleanup(func() { _ = runholdCli.Close() })

	pullTestImage(t, rawCli, fixtures.NginxReplicatedImage)

	healthyID := createHealthcheckedContainer(t, rawCli, "state-healthy")
	restartingID := createRestartingContainer(t, rawCli, "state-restarting")

	// One poll for both: the health verdict and the first restart are independent events, and
	// waiting for them in sequence would add one wait to the other for no reason.
	const stateWait = 60 * time.Second

	settled := poll(t, stateWait, func() bool {
		listed, listErr := runholdCli.ListContainers(t.Context())
		if listErr != nil {
			return false
		}

		health, healthOK := containerByID(listed, healthyID)
		restarts, restartsOK := containerByID(listed, restartingID)

		return healthOK && restartsOK &&
			health.HealthStatus == "healthy" && restarts.RestartCount > 0
	})

	listed, err := runholdCli.ListContainers(t.Context())
	require.NoError(t, err, "list containers")

	health, healthOK := containerByID(listed, healthyID)
	require.True(t, healthOK, "the healthchecked container must appear in the inventory")

	restarts, restartsOK := containerByID(listed, restartingID)
	require.True(t, restartsOK, "the restarting container must appear in the inventory")

	require.True(t, settled,
		"inventory must report health and restart count within %s; got health=%q restartCount=%d",
		stateWait, health.HealthStatus, restarts.RestartCount)
}

// TestInventory_MovedTagKeepsDeclaredReference: once the tag a container was created from is moved
// to another image, Docker's container summary reports the image ID in its place. The inventory
// keeps the reference the container was declared with.
func TestInventory_MovedTagKeepsDeclaredReference(t *testing.T) {
	requireCluster(t)

	rawCli := clusterClient(t)

	runholdCli, err := dockerclient.NewWithHost(cluster.Manager.DockerHost)
	require.NoError(t, err, "create Runhold Docker client for the cluster manager")
	t.Cleanup(func() { _ = runholdCli.Close() })

	pullTestImage(t, rawCli, fixtures.NginxReplicatedImage)
	pullTestImage(t, rawCli, composeAppImage)

	moving := testenv.ResourceName(cluster.Spec.EnvID, "moved-tag") + ":latest"
	tag := func(source string) {
		_, tagErr := rawCli.ImageTag(
			t.Context(),
			rawdocker.ImageTagOptions{Source: source, Target: moving},
		)
		require.NoError(t, tagErr, "tag %s as %s", source, moving)
	}

	tag(fixtures.NginxReplicatedImage)
	t.Cleanup(func() {
		_, _ = rawCli.ImageRemove(t.Context(), moving, rawdocker.ImageRemoveOptions{})
	})

	resp, err := rawCli.ContainerCreate(t.Context(), rawdocker.ContainerCreateOptions{
		Config: &container.Config{Image: moving, Cmd: []string{"sleep", "600"}},
		Name:   testenv.ResourceName(cluster.Spec.EnvID, "moved-tag"),
	})
	require.NoError(t, err, "create the container from the moving tag")
	t.Cleanup(func() { forceRemoveContainer(rawCli, resp.ID) })

	// The tag now names another image, so the container's own image is reachable only by its ID.
	tag(composeAppImage)

	listed, err := runholdCli.ListContainers(t.Context())
	require.NoError(t, err, "list containers")

	moved, ok := containerByID(listed, resp.ID)
	require.True(t, ok, "the container must appear in the inventory")
	assert.Equal(
		t,
		moving,
		moved.ImageRef,
		"the declared reference, not the image ID the summary reports",
	)
	assert.NotEqual(t, moved.ImageID, moved.ImageRef)
}

// createHealthcheckedContainer starts a container whose healthcheck always passes, so its verdict
// settles on "healthy" rather than flapping between the three possible values.
func createHealthcheckedContainer(t *testing.T, cli *rawdocker.Client, name string) string {
	t.Helper()

	resp, err := cli.ContainerCreate(t.Context(), rawdocker.ContainerCreateOptions{
		Config: &container.Config{
			Image: fixtures.NginxReplicatedImage,
			Cmd:   []string{"sleep", "600"},
			Healthcheck: &container.HealthConfig{
				Test:     []string{"CMD-SHELL", "exit 0"},
				Interval: time.Second,
				Timeout:  time.Second,
				Retries:  1,
			},
		},
		Name: name,
	})
	require.NoError(t, err, "create container %q", name)
	t.Cleanup(func() { forceRemoveContainer(cli, resp.ID) })

	_, err = cli.ContainerStart(t.Context(), resp.ID, rawdocker.ContainerStartOptions{})
	require.NoError(t, err, "start container %q", name)

	return resp.ID
}

// createRestartingContainer starts a container that exits immediately under an always-restart
// policy, so the daemon's restart counter starts climbing on its own.
func createRestartingContainer(t *testing.T, cli *rawdocker.Client, name string) string {
	t.Helper()

	resp, err := cli.ContainerCreate(t.Context(), rawdocker.ContainerCreateOptions{
		Config: &container.Config{
			Image: fixtures.NginxReplicatedImage,
			Cmd:   []string{"sh", "-c", "exit 1"},
		},
		HostConfig: &container.HostConfig{
			RestartPolicy: container.RestartPolicy{Name: container.RestartPolicyAlways},
		},
		Name: name,
	})
	require.NoError(t, err, "create container %q", name)
	t.Cleanup(func() { forceRemoveContainer(cli, resp.ID) })

	_, err = cli.ContainerStart(t.Context(), resp.ID, rawdocker.ContainerStartOptions{})
	require.NoError(t, err, "start container %q", name)

	return resp.ID
}
