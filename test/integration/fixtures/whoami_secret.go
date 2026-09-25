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
	"context"
	"os"
	"testing"

	"github.com/moby/moby/api/types/swarm"
	dockerclient "github.com/moby/moby/client"
	"github.com/stretchr/testify/require"

	"github.com/leinardi/runhold/internal/testenv"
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
	secretResp, err := cli.SecretCreate(ctx, dockerclient.SecretCreateOptions{
		Spec: swarm.SecretSpec{
			Annotations: swarm.Annotations{
				Name:   secretName,
				Labels: serviceLabel(cluster),
			},
			Data: []byte(token.Raw()),
		},
	})
	require.NoError(t, err, "create whoami secret")

	secretID := secretResp.ID

	t.Cleanup(func() {
		_, rmErr := cli.SecretRemove(
			context.Background(),
			secretID,
			dockerclient.SecretRemoveOptions{},
		)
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
				Replicas: new(singleReplica),
			},
		},
	}

	resp, err := cli.ServiceCreate(ctx, dockerclient.ServiceCreateOptions{Spec: spec})
	require.NoError(t, err, "create whoami service")

	serviceID := resp.ID

	t.Cleanup(func() { removeService(t, cli, serviceID) })

	waitForRunning(t, cli, serviceID, 1)

	return serviceID
}
