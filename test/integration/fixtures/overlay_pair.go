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
	"testing"

	"github.com/moby/moby/api/types/swarm"
	dockerclient "github.com/moby/moby/client"
	"github.com/stretchr/testify/require"

	"github.com/leinardi/runhold/internal/testenv"
)

// OverlayPair holds the resources created by DeployOverlayPair.
type OverlayPair struct {
	NetworkID  string
	ServiceAID string
	ServiceBID string
}

// DeployOverlayPair creates an attachable overlay network, then deploys two
// single-replica services on that network. It waits for both services to have
// at least one Running task, then registers t.Cleanup to remove them all.
// Returns the OverlayPair with IDs of the created resources.
func DeployOverlayPair(t *testing.T, cluster *testenv.Cluster) OverlayPair {
	t.Helper()
	cli := newClient(t, cluster)
	ctx := t.Context()
	netName := serviceName(cluster, "overlay-test")

	netResp, err := cli.NetworkCreate(ctx, netName, dockerclient.NetworkCreateOptions{
		Driver:     "overlay",
		Attachable: true,
		Labels:     serviceLabel(cluster),
	})
	require.NoError(t, err, "create overlay test network")

	networkID := netResp.ID

	t.Cleanup(func() {
		_, rmErr := cli.NetworkRemove(
			context.Background(),
			networkID,
			dockerclient.NetworkRemoveOptions{},
		)
		if rmErr != nil {
			t.Logf("cleanup: remove overlay network %s: %v", networkID, rmErr)
		}
	})

	overlayNet := []swarm.NetworkAttachmentConfig{{Target: netName}}

	svcAID := deployOverlayService(t, cli, cluster, "overlay-svc-a", overlayNet)
	svcBID := deployOverlayService(t, cli, cluster, "overlay-svc-b", overlayNet)

	waitForRunning(t, cli, svcAID, 1)
	waitForRunning(t, cli, svcBID, 1)

	return OverlayPair{
		NetworkID:  networkID,
		ServiceAID: svcAID,
		ServiceBID: svcBID,
	}
}

func deployOverlayService(
	t *testing.T,
	cli interface {
		ServiceCreate(
			ctx context.Context,
			options dockerclient.ServiceCreateOptions,
		) (dockerclient.ServiceCreateResult, error)
		ServiceRemove(
			ctx context.Context,
			serviceID string,
			options dockerclient.ServiceRemoveOptions,
		) (dockerclient.ServiceRemoveResult, error)
	},
	cluster *testenv.Cluster,
	base string,
	networks []swarm.NetworkAttachmentConfig,
) string {
	t.Helper()

	ctx := t.Context()
	spec := swarm.ServiceSpec{
		Annotations: swarm.Annotations{
			Name:   serviceName(cluster, base),
			Labels: serviceLabel(cluster),
		},
		TaskTemplate: swarm.TaskSpec{
			ContainerSpec: &swarm.ContainerSpec{
				Image: nginxImage,
			},
			Networks: networks,
		},
		Mode: swarm.ServiceMode{
			Replicated: &swarm.ReplicatedService{
				Replicas: new(singleReplica),
			},
		},
	}

	resp, err := cli.ServiceCreate(ctx, dockerclient.ServiceCreateOptions{Spec: spec})
	require.NoError(t, err, "create overlay service %s", base)

	serviceID := resp.ID

	t.Cleanup(func() {
		_, rmErr := cli.ServiceRemove(
			context.Background(),
			serviceID,
			dockerclient.ServiceRemoveOptions{},
		)
		if rmErr != nil {
			t.Logf("cleanup: remove overlay service %s: %v", serviceID, rmErr)
		}
	})

	return serviceID
}
