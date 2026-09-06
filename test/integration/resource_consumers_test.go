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
	"context"
	"testing"

	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/api/types/mount"
	"github.com/docker/docker/api/types/network"
	"github.com/docker/docker/api/types/volume"
	rawdocker "github.com/docker/docker/client"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/leinardi/runhold/internal/testenv"
	"github.com/leinardi/runhold/test/integration/fixtures"
)

// resourceConsumerJSON mirrors the API's ResourceConsumer schema.
type resourceConsumerJSON struct {
	Type string `json:"type"`
	ID   string `json:"id"`
	Name string `json:"name"`
}

type networkListJSON struct {
	Items []struct {
		NetworkID     string                 `json:"networkId"`
		Name          string                 `json:"name"`
		UsedBy        []resourceConsumerJSON `json:"usedBy"`
		SafeToRemove  string                 `json:"safeToRemove"`
		UnknownReason *string                `json:"unknownReason"`
	} `json:"items"`
}

type volumeListJSON struct {
	Items []struct {
		VolumeName       string                 `json:"volumeName"`
		UsedBy           []resourceConsumerJSON `json:"usedBy"`
		SafeToRemove     string                 `json:"safeToRemove"`
		UnknownReason    *string                `json:"unknownReason"`
		ReclaimCandidate bool                   `json:"reclaimCandidate"`
	} `json:"items"`
}

// TestResources_ConsumerInventory is the acceptance case for v0.6 Phase 2 (plan item 2.5), run
// against the cluster manager's real Docker daemon:
//
//   - A running container attached to a network and mounting a named volume makes both `in-use`,
//     with the container itself named in each `usedBy` list.
//   - Stopping that container's agent flips both to `unknown` — not to `safe`, and not left
//     reading `in-use` on evidence nobody is refreshing any more.
//
// That second half is the whole point of the completeness model. The rows survive the agent going
// away, so a projection that trusted them would keep answering `in-use` from a snapshot that may
// be arbitrarily stale; one that merely counted rows would answer `safe` the moment they were
// pruned. Only `unknown` is honest, and it is what docs/features/data-model.md's coverage
// algorithm requires.
func TestResources_ConsumerInventory(t *testing.T) {
	requireCluster(t)

	fix, _ := newController(t, &controllerOpts{debugEndpoints: true})

	rawCli, err := rawdocker.NewClientWithOpts(
		rawdocker.WithHost(cluster.Manager.DockerHost),
		rawdocker.WithAPIVersionNegotiation(),
	)
	require.NoError(t, err, "create raw Docker client for the cluster manager")
	t.Cleanup(func() { _ = rawCli.Close() })

	netName := testenv.ResourceName(cluster.Spec.EnvID, "consumer-net")
	volName := testenv.ResourceName(cluster.Spec.EnvID, "consumer-vol")

	netResp, err := rawCli.NetworkCreate(t.Context(), netName, network.CreateOptions{
		Driver: "bridge",
	})
	require.NoError(t, err, "create network")
	t.Cleanup(func() { _ = rawCli.NetworkRemove(context.Background(), netResp.ID) })

	_, err = rawCli.VolumeCreate(t.Context(), volume.CreateOptions{Name: volName})
	require.NoError(t, err, "create volume")
	t.Cleanup(func() { _ = rawCli.VolumeRemove(context.Background(), volName, true) })

	ctrName := testenv.ResourceName(cluster.Spec.EnvID, "consumer-ctr")
	ctrID := createAttachedContainer(t, rawCli, ctrName, netName, volName)

	agentID, rawToken := fix.enroll(t, testBootstrapToken, cluster.Manager.Name)
	stopAgent := launchAgent(t, fix.baseURL, agentID, rawToken, cluster.Manager.DockerHost)

	// --- both resources become in-use, naming the container ---------------------------------
	var inUseConsumers []resourceConsumerJSON

	sawInUse := poll(t, inventoryWait, func() bool {
		var nets networkListJSON

		fix.get(t, "/api/networks", &nets)

		for _, item := range nets.Items {
			if item.Name != netName || item.SafeToRemove != "in-use" {
				continue
			}

			inUseConsumers = item.UsedBy

			return true
		}

		return false
	})
	require.True(t, sawInUse,
		"the attached network must report in-use within %s", inventoryWait)

	require.NotEmpty(t, inUseConsumers, "in-use must name the container using the network")
	assert.Equal(t, "container", inUseConsumers[0].Type)
	assert.Equal(t, ctrID, inUseConsumers[0].ID,
		"usedBy must identify the real container, not a placeholder")

	volInUse := poll(t, inventoryWait, func() bool {
		var vols volumeListJSON

		fix.get(t, "/api/volumes", &vols)

		for _, item := range vols.Items {
			if item.VolumeName == volName && item.SafeToRemove == "in-use" {
				// A mounted volume can never be a reclaim candidate, whatever its age.
				assert.False(t, item.ReclaimCandidate,
					"an in-use volume must never be offered for reclaim")

				return true
			}
		}

		return false
	})
	require.True(t, volInUse,
		"the mounted volume must report in-use within %s", inventoryWait)

	// --- the agent stops: both flip to unknown, never to safe --------------------------------
	stopAgent()

	netUnknown := poll(t, inventoryWait, func() bool {
		var nets networkListJSON

		fix.get(t, "/api/networks", &nets)

		for _, item := range nets.Items {
			if item.Name != netName {
				continue
			}

			// Assert the negative explicitly: a projection that simply stopped finding consumers
			// would answer "safe" here, which is the one answer the model must never give.
			require.NotEqual(t, "safe", item.SafeToRemove,
				"a network must never read as safe once its agent's inventory is unusable")

			if item.SafeToRemove == "unknown" {
				assert.NotNil(t, item.UnknownReason, "unknown must carry a reason")

				return true
			}
		}

		return false
	})
	require.True(t, netUnknown,
		"the network must flip to unknown within %s of the agent stopping", inventoryWait)

	volUnknown := poll(t, inventoryWait, func() bool {
		var vols volumeListJSON

		fix.get(t, "/api/volumes", &vols)

		for _, item := range vols.Items {
			if item.VolumeName != volName {
				continue
			}

			require.NotEqual(t, "safe", item.SafeToRemove,
				"a volume must never read as safe once its agent's inventory is unusable")

			if item.SafeToRemove == "unknown" {
				assert.False(t, item.ReclaimCandidate,
					"unknown is never a reclaim candidate")

				return true
			}
		}

		return false
	})
	require.True(t, volUnknown,
		"the volume must flip to unknown within %s of the agent stopping", inventoryWait)
}

// createAttachedContainer starts a container joined to netName and mounting volName, so the agent's
// container snapshot carries both a network attachment and a volume mount for it.
func createAttachedContainer(
	t *testing.T,
	cli *rawdocker.Client,
	name, netName, volName string,
) string {
	t.Helper()

	pullTestImage(t, cli, fixtures.NginxReplicatedImage)

	ctx := t.Context()

	resp, err := cli.ContainerCreate(
		ctx,
		&container.Config{Image: fixtures.NginxReplicatedImage},
		&container.HostConfig{
			Mounts: []mount.Mount{{
				Type:   mount.TypeVolume,
				Source: volName,
				Target: "/data",
			}},
		},
		&network.NetworkingConfig{
			EndpointsConfig: map[string]*network.EndpointSettings{netName: {}},
		},
		nil,
		name,
	)
	require.NoError(t, err, "create container %q", name)
	t.Cleanup(func() {
		_ = cli.ContainerRemove(context.Background(), resp.ID, container.RemoveOptions{Force: true})
	})

	require.NoError(t, cli.ContainerStart(ctx, resp.ID, container.StartOptions{}),
		"start container %q", name)

	return resp.ID
}
