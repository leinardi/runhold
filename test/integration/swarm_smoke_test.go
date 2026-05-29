//go:build integration

/*
 * This file is part of DriftLock.
 *
 * Copyright (c) 2026 Roberto Leinardi
 *
 * DriftLock is free software: you can redistribute it and/or modify
 * it under the terms of the GNU General Public License as published by
 * the Free Software Foundation, either version 3 of the License, or
 * (at your option) any later version.
 *
 * DriftLock is distributed in the hope that it will be useful,
 * but WITHOUT ANY WARRANTY; without even the implied warranty of
 * MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
 * GNU General Public License for more details.
 *
 * You should have received a copy of the GNU General Public License
 * along with DriftLock.  If not, see <http://www.gnu.org/licenses/>.
 */

package integration_test

import (
	"testing"

	"github.com/docker/docker/api/types/swarm"
	dockerclient "github.com/docker/docker/client"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/leinardi/driftlock/internal/testenv"
	"github.com/leinardi/driftlock/test/integration/fixtures"
)

// TestSwarmSmoke is the acceptance test for the test harness itself.
// It asserts that the cluster came up with the expected number of ready nodes
// and that a replicated service can be deployed and run.
func TestSwarmSmoke(t *testing.T) {
	requireCluster(t)

	t.Run("all_nodes_ready", func(subT *testing.T) {
		checkNodesReady(subT, cluster)
	})

	t.Run("replicated_service", func(subT *testing.T) {
		_ = fixtures.DeployNginxReplicated(subT, cluster)
	})

	t.Run("global_service", func(subT *testing.T) {
		totalNodes := cluster.Spec.Managers + cluster.Spec.Workers
		_ = fixtures.DeployNginxGlobal(subT, cluster, totalNodes)
	})
}

// checkNodesReady asserts that the cluster has exactly the expected number of
// Ready nodes (managers + workers).
func checkNodesReady(t *testing.T, activeCluster *testenv.Cluster) {
	t.Helper()

	cli, err := dockerclient.NewClientWithOpts(
		dockerclient.WithHost(activeCluster.Manager.DockerHost),
		dockerclient.WithAPIVersionNegotiation(),
	)
	require.NoError(t, err, "create Docker client")
	defer func() {
		if closeErr := cli.Close(); closeErr != nil {
			t.Logf("close Docker client: %v", closeErr)
		}
	}()

	nodes, err := cli.NodeList(t.Context(), swarm.NodeListOptions{})
	require.NoError(t, err, "list swarm nodes")

	wantNodes := activeCluster.Spec.Managers + activeCluster.Spec.Workers
	assert.Len(t, nodes, wantNodes, "expected %d nodes", wantNodes)

	for _, node := range nodes {
		assert.Equal(t, swarm.NodeStateReady, node.Status.State,
			"node %s should be Ready", node.Description.Hostname)
	}
}

// requireCluster skips the test if the shared cluster was not initialised.
// This guards against running individual test functions without TestMain.
func requireCluster(t *testing.T) {
	t.Helper()
	if cluster == nil {
		t.Skip("cluster not initialised — run via go test -tags=integration")
	}
}
