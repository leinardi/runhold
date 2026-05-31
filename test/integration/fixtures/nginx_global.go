//go:build integration

package fixtures

import (
	"testing"

	"github.com/docker/docker/api/types/swarm"
	"github.com/stretchr/testify/require"

	"github.com/leinardi/driftlock/internal/testenv"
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

	resp, err := cli.ServiceCreate(ctx, spec, swarm.ServiceCreateOptions{})
	require.NoError(t, err, "create nginx-global service")

	serviceID := resp.ID
	t.Cleanup(func() { removeService(t, cli, serviceID) })

	waitForRunning(t, cli, serviceID, wantRunning)
	return serviceID
}
