//go:build integration

package fixtures

import (
	"context"
	"testing"

	"github.com/docker/docker/api/types/network"
	"github.com/docker/docker/api/types/swarm"
	"github.com/stretchr/testify/require"

	"github.com/leinardi/driftlock/internal/testenv"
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

	netResp, err := cli.NetworkCreate(ctx, netName, network.CreateOptions{
		Driver:     "overlay",
		Attachable: true,
		Labels:     serviceLabel(cluster),
	})
	require.NoError(t, err, "create overlay test network")

	networkID := netResp.ID
	t.Cleanup(func() {
		rmErr := cli.NetworkRemove(context.Background(), networkID)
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
		ServiceCreate(ctx context.Context, service swarm.ServiceSpec, options swarm.ServiceCreateOptions) (swarm.ServiceCreateResponse, error)
		ServiceRemove(ctx context.Context, serviceID string) error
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
				Replicas: replicaCount(1),
			},
		},
	}

	resp, err := cli.ServiceCreate(ctx, spec, swarm.ServiceCreateOptions{})
	require.NoError(t, err, "create overlay service %s", base)

	serviceID := resp.ID
	t.Cleanup(func() {
		rmErr := cli.ServiceRemove(context.Background(), serviceID)
		if rmErr != nil {
			t.Logf("cleanup: remove overlay service %s: %v", serviceID, rmErr)
		}
	})
	return serviceID
}
