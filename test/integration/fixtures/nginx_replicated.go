//go:build integration

package fixtures

import (
	"context"
	"testing"

	"github.com/docker/docker/api/types/swarm"
	"github.com/stretchr/testify/require"

	"github.com/leinardi/driftlock/internal/testenv"
)

const (
	nginxImage      = "nginx:1.27-alpine"
	nginxReplicaNum = uint64(3)
	nginxPort       = uint32(80)
)

// DeployNginxReplicated creates a 3-replica nginx service with ingress port 80.
// It waits until all 3 tasks are Running, then registers t.Cleanup to remove
// the service. Returns the service ID.
func DeployNginxReplicated(t *testing.T, cluster *testenv.Cluster) string {
	t.Helper()
	cli := newClient(t, cluster)
	ctx := t.Context()
	name := serviceName(cluster, "nginx-replicated")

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
			Replicated: &swarm.ReplicatedService{
				Replicas: replicaCount(nginxReplicaNum),
			},
		},
		EndpointSpec: &swarm.EndpointSpec{
			Ports: []swarm.PortConfig{{
				Protocol:    swarm.PortConfigProtocolTCP,
				TargetPort:  nginxPort,
				PublishMode: swarm.PortConfigPublishModeIngress,
			}},
		},
	}

	resp, err := cli.ServiceCreate(ctx, spec, swarm.ServiceCreateOptions{})
	require.NoError(t, err, "create nginx-replicated service")

	serviceID := resp.ID
	t.Cleanup(func() { removeService(t, cli, serviceID) })

	waitForRunning(t, cli, serviceID, int(nginxReplicaNum))
	return serviceID
}

// NginxReplicatedImage is the image used by DeployNginxReplicated. Exported so
// tests can assert on image references without duplicating the constant.
const NginxReplicatedImage = nginxImage

// DeployNginxReplicatedBare creates the service and returns the ID without
// waiting for tasks to start. Useful in tests that assert on service metadata
// rather than task readiness.
func DeployNginxReplicatedBare(t *testing.T, cluster *testenv.Cluster) string {
	t.Helper()
	cli := newClient(t, cluster)
	ctx := context.Background()
	name := serviceName(cluster, "nginx-replicated-bare")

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
			Replicated: &swarm.ReplicatedService{
				Replicas: replicaCount(nginxReplicaNum),
			},
		},
	}

	resp, err := cli.ServiceCreate(ctx, spec, swarm.ServiceCreateOptions{})
	require.NoError(t, err, "create nginx-replicated-bare service")

	serviceID := resp.ID
	t.Cleanup(func() { removeService(t, cli, serviceID) })
	return serviceID
}
