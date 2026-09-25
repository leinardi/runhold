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

package fixtures

import (
	"testing"

	"github.com/moby/moby/api/types/swarm"
	dockerclient "github.com/moby/moby/client"
	"github.com/stretchr/testify/require"

	"github.com/leinardi/runhold/internal/testenv"
)

// DeployNginxGlobal creates a global-mode nginx service (one task per node).
// It waits until all wantRunning tasks are Running, then registers t.Cleanup
// to remove the service. Returns the service ID.
func DeployNginxGlobal(t *testing.T, cluster *testenv.Cluster, wantRunning int) string {
	t.Helper()
	cli := newClient(t, cluster)
	ctx := t.Context()
	name := serviceName(cluster, "nginx-global")

	spec := swarm.ServiceSpec{
		Annotations: swarm.Annotations{
			Name:   name,
			Labels: serviceLabel(cluster),
		},
		TaskTemplate: swarm.TaskSpec{
			ContainerSpec: &swarm.ContainerSpec{
				Image: nginxImage,
			},
		},
		Mode: swarm.ServiceMode{
			Global: &swarm.GlobalService{},
		},
	}

	resp, err := cli.ServiceCreate(ctx, dockerclient.ServiceCreateOptions{Spec: spec})
	require.NoError(t, err, "create nginx-global service")

	serviceID := resp.ID

	t.Cleanup(func() { removeService(t, cli, serviceID) })

	waitForRunning(t, cli, serviceID, wantRunning)

	return serviceID
}
