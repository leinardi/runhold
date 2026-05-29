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

// Package fixtures provides typed helpers that deploy Swarm services into a
// test cluster. Each helper registers t.Cleanup to remove what it created.
package fixtures

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/docker/docker/api/types/filters"
	"github.com/docker/docker/api/types/swarm"
	dockerclient "github.com/docker/docker/client"
	"github.com/stretchr/testify/require"

	"github.com/leinardi/driftlock/internal/testenv"
)

const (
	serviceReadyWait = 90 * time.Second
	serviceReadyPoll = 2 * time.Second
)

// newClient returns a Docker client connected to the cluster manager and
// registers t.Cleanup to close it.
func newClient(t *testing.T, cluster *testenv.Cluster) *dockerclient.Client {
	t.Helper()
	cli, err := dockerclient.NewClientWithOpts(
		dockerclient.WithHost(cluster.Manager.DockerHost),
		dockerclient.WithAPIVersionNegotiation(),
	)
	require.NoError(t, err, "create Docker client for cluster manager")
	t.Cleanup(func() {
		if closeErr := cli.Close(); closeErr != nil {
			t.Logf("close Docker client: %v", closeErr)
		}
	})
	return cli
}

// waitForRunning polls TaskList until wantRunning tasks for serviceID are in
// the Running state, or the function calls t.Fatal after serviceReadyWait.
func waitForRunning(t *testing.T, cli *dockerclient.Client, serviceID string, wantRunning int) {
	t.Helper()
	ctx := t.Context()
	filterArgs := filters.NewArgs(filters.Arg("service", serviceID))

	deadline := time.Now().Add(serviceReadyWait)
	for {
		tasks, err := cli.TaskList(ctx, swarm.TaskListOptions{Filters: filterArgs})
		require.NoError(t, err, "list tasks for service %s", serviceID)

		running := 0
		for _, task := range tasks {
			if task.Status.State == swarm.TaskStateRunning {
				running++
			}
		}
		if running >= wantRunning {
			return
		}

		if time.Now().After(deadline) {
			t.Fatalf(
				"service %s: only %d/%d tasks running after %s",
				serviceID,
				running,
				wantRunning,
				serviceReadyWait,
			)
		}
		time.Sleep(serviceReadyPoll)
	}
}

// removeService removes the service by ID and logs but does not fail on error,
// since cleanup always runs even on test failure paths.
func removeService(t *testing.T, cli *dockerclient.Client, serviceID string) {
	t.Helper()
	ctx := context.Background()
	err := cli.ServiceRemove(ctx, serviceID)
	if err != nil {
		t.Logf("cleanup: remove service %s: %v", serviceID, err)
	}
}

// serviceLabel returns a map with a standard label tagging the service as
// belonging to the integration test env.
func serviceLabel(cluster *testenv.Cluster) map[string]string {
	return map[string]string{testenv.LabelEnvID: cluster.Spec.EnvID}
}

// replicaCount is a convenience helper to get a *uint64 suitable for
// swarm.ReplicatedService.Replicas.
func replicaCount(count uint64) *uint64 {
	return &count
}

// serviceName returns a uniquely scoped service name for a test.
func serviceName(cluster *testenv.Cluster, base string) string {
	return fmt.Sprintf("%s-%s", cluster.Spec.EnvID, base)
}
