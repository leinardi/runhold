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

package fixtures

import (
	"context"
	"os"
	"testing"

	"github.com/docker/docker/api/types/swarm"
	"github.com/stretchr/testify/require"

	"github.com/leinardi/driftlock/internal/testenv"
)

const (
	whoamiImage    = "traefik/whoami:latest"
	secretFileMode = os.FileMode(0o444)
)

// DeployWhoamiWithSecret creates a Swarm Secret containing a random agent
// token, then deploys a single-replica traefik/whoami service that mounts the
// secret. Returns the service ID. The secret and service are both cleaned up
// via t.Cleanup.
func DeployWhoamiWithSecret(t *testing.T, cluster *testenv.Cluster) string {
	t.Helper()
	cli := newClient(t, cluster)
	ctx := t.Context()

	token, err := testenv.GenerateAgentToken()
	require.NoError(t, err, "generate agent token for whoami secret")

	secretName := serviceName(cluster, "whoami-token")
	secretResp, err := cli.SecretCreate(ctx, swarm.SecretSpec{
		Annotations: swarm.Annotations{
			Name:   secretName,
			Labels: serviceLabel(cluster),
		},
		Data: []byte(token.Raw()),
	})
	require.NoError(t, err, "create whoami secret")

	secretID := secretResp.ID
	t.Cleanup(func() {
		rmErr := cli.SecretRemove(context.Background(), secretID)
		if rmErr != nil {
			t.Logf("cleanup: remove secret %s: %v", secretID, rmErr)
		}
	})

	svcName := serviceName(cluster, "whoami")
	spec := swarm.ServiceSpec{
		Annotations: swarm.Annotations{
			Name:   svcName,
			Labels: serviceLabel(cluster),
		},
		TaskTemplate: swarm.TaskSpec{
			ContainerSpec: &swarm.ContainerSpec{
				Image: whoamiImage,
				Secrets: []*swarm.SecretReference{{
					SecretID:   secretID,
					SecretName: secretName,
					File: &swarm.SecretReferenceFileTarget{
						Name: secretName,
						UID:  "0",
						GID:  "0",
						Mode: secretFileMode,
					},
				}},
			},
		},
		Mode: swarm.ServiceMode{
			Replicated: &swarm.ReplicatedService{
				Replicas: replicaCount(1),
			},
		},
	}

	resp, err := cli.ServiceCreate(ctx, spec, swarm.ServiceCreateOptions{})
	require.NoError(t, err, "create whoami service")

	serviceID := resp.ID
	t.Cleanup(func() { removeService(t, cli, serviceID) })

	waitForRunning(t, cli, serviceID, 1)
	return serviceID
}
