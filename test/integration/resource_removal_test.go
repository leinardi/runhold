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
	"testing"

	"github.com/moby/moby/api/types/swarm"
	rawdocker "github.com/moby/moby/client"
	"github.com/stretchr/testify/require"

	"github.com/leinardi/runhold/internal/dockerclient"
	"github.com/leinardi/runhold/internal/testenv"
)

// TestResources_Removal covers v0.6 Phase 3's Docker-side removals against a real engine.
//
// The unit tests in internal/removal prove the allowlist decides correctly; what only a real daemon
// can prove is that internal/dockerclient asks it about the object's *live* facts and then honors
// the answer — that a supported resource really is removed, and that an unsupported one is refused
// before anything is attempted rather than sent to the daemon to fail.
func TestResources_Removal(t *testing.T) {
	requireCluster(t)

	rawCli := clusterClient(t)

	runholdCli, err := dockerclient.NewWithHost(cluster.Manager.DockerHost)
	require.NoError(t, err, "create Runhold Docker client for the cluster manager")
	t.Cleanup(func() { _ = runholdCli.Close() })

	t.Run("network", func(t *testing.T) {
		assertNetworkRemoval(t, rawCli, runholdCli)
	})

	t.Run("volume", func(t *testing.T) {
		assertVolumeRemoval(t, rawCli, runholdCli)
	})

	t.Run("swarm objects", func(t *testing.T) {
		assertSwarmObjectRemoval(t, rawCli, runholdCli)
	})
}

// assertNetworkRemoval covers the three network outcomes: an unused bridge network is removed, a
// predefined network is refused before anything is attempted, and a network with a live endpoint is
// left to the daemon's own refusal.
func assertNetworkRemoval(t *testing.T, rawCli *rawdocker.Client, runholdCli *dockerclient.Client) {
	t.Helper()

	ctx := t.Context()

	unusedName := testenv.ResourceName(cluster.Spec.EnvID, "removal-net")

	unused, err := rawCli.NetworkCreate(
		ctx,
		unusedName,
		rawdocker.NetworkCreateOptions{Driver: "bridge"},
	)
	require.NoError(t, err, "create removable network")

	removeNetworkAtCleanup(t, rawCli, unused.ID)

	require.NoError(t, runholdCli.RemoveNetwork(ctx, unused.ID), "remove an unused bridge network")

	_, err = rawCli.NetworkInspect(ctx, unused.ID, rawdocker.NetworkInspectOptions{})
	require.Error(t, err, "the network must be gone from the engine")

	// Docker's own predefined networks are refused by the allowlist, so nothing is even attempted.
	err = runholdCli.RemoveNetwork(ctx, "bridge")
	require.ErrorIs(t, err, dockerclient.ErrRemovalUnsupported,
		"a predefined network must be refused, not attempted")

	_, err = rawCli.NetworkInspect(ctx, "bridge", rawdocker.NetworkInspectOptions{})
	require.NoError(t, err, "the predefined network must still exist")

	// A network with a container attached: the daemon refuses, and that refusal stands — this is
	// not something Runhold forces past.
	inUseName := testenv.ResourceName(cluster.Spec.EnvID, "removal-net-inuse")
	volName := testenv.ResourceName(cluster.Spec.EnvID, "removal-net-vol")

	inUse, err := rawCli.NetworkCreate(
		ctx,
		inUseName,
		rawdocker.NetworkCreateOptions{Driver: "bridge"},
	)
	require.NoError(t, err, "create attached network")

	removeNetworkAtCleanup(t, rawCli, inUse.ID)

	_, err = rawCli.VolumeCreate(ctx, rawdocker.VolumeCreateOptions{Name: volName})
	require.NoError(t, err, "create volume for the attached container")

	removeVolumeAtCleanup(t, rawCli, volName)

	createAttachedContainer(
		t, rawCli,
		testenv.ResourceName(cluster.Spec.EnvID, "removal-net-ctr"),
		inUseName, volName,
	)

	err = runholdCli.RemoveNetwork(ctx, inUse.ID)
	require.Error(t, err, "a network with a live endpoint must not be removed")
	require.NotErrorIs(t, err, dockerclient.ErrRemovalUnsupported,
		"this one is supported — it is the daemon that refused, and the reason must say so")

	_, err = rawCli.NetworkInspect(ctx, inUse.ID, rawdocker.NetworkInspectOptions{})
	require.NoError(t, err, "the in-use network must survive the refused removal")
}

// assertVolumeRemoval covers the pair that edge-cases.md §15.10 turns on: an unused local volume is
// removed, and a volume in use survives.
//
// Note what the second half does and does not prove: Docker refuses to remove a mounted volume with
// or without the force flag, so this case pins the reported behavior, not the flag. The flag's
// actual effect — reporting success for a volume that was already gone — is not observable here.
func assertVolumeRemoval(t *testing.T, rawCli *rawdocker.Client, runholdCli *dockerclient.Client) {
	t.Helper()

	ctx := t.Context()

	unusedName := testenv.ResourceName(cluster.Spec.EnvID, "removal-vol")

	_, err := rawCli.VolumeCreate(ctx, rawdocker.VolumeCreateOptions{Name: unusedName})
	require.NoError(t, err, "create removable volume")

	removeVolumeAtCleanup(t, rawCli, unusedName)

	require.NoError(t, runholdCli.RemoveVolume(ctx, unusedName), "remove an unused local volume")

	_, err = rawCli.VolumeInspect(ctx, unusedName, rawdocker.VolumeInspectOptions{})
	require.Error(t, err, "the volume must be gone from the engine")

	// Mounted by a running container: the daemon refuses, and Runhold reports that refusal rather
	// than reporting a removal that did not happen.
	inUseVol := testenv.ResourceName(cluster.Spec.EnvID, "removal-vol-inuse")
	netName := testenv.ResourceName(cluster.Spec.EnvID, "removal-vol-net")

	netResp, err := rawCli.NetworkCreate(
		ctx,
		netName,
		rawdocker.NetworkCreateOptions{Driver: "bridge"},
	)
	require.NoError(t, err, "create network for the mounting container")

	removeNetworkAtCleanup(t, rawCli, netResp.ID)

	_, err = rawCli.VolumeCreate(ctx, rawdocker.VolumeCreateOptions{Name: inUseVol})
	require.NoError(t, err, "create mounted volume")

	removeVolumeAtCleanup(t, rawCli, inUseVol)

	createAttachedContainer(
		t, rawCli,
		testenv.ResourceName(cluster.Spec.EnvID, "removal-vol-ctr"),
		netName, inUseVol,
	)

	err = runholdCli.RemoveVolume(ctx, inUseVol)
	require.Error(t, err, "a mounted volume must not be removed")

	_, err = rawCli.VolumeInspect(ctx, inUseVol, rawdocker.VolumeInspectOptions{})
	require.NoError(t, err, "the mounted volume must survive the refused removal")
}

// assertSwarmObjectRemoval covers configs and secrets, which are Swarm-only and always removable
// through a manager. Their values are supplied here only to create the objects; nothing in Runhold
// reads them back.
func assertSwarmObjectRemoval(
	t *testing.T,
	rawCli *rawdocker.Client,
	runholdCli *dockerclient.Client,
) {
	t.Helper()

	ctx := t.Context()

	configResp, err := rawCli.ConfigCreate(ctx, rawdocker.ConfigCreateOptions{
		Spec: swarm.ConfigSpec{
			Annotations: swarm.Annotations{
				Name: testenv.ResourceName(cluster.Spec.EnvID, "removal-config"),
			},
			Data: []byte("removal-fixture"),
		},
	})
	require.NoError(t, err, "create config")

	removeConfigAtCleanup(t, rawCli, configResp.ID)

	require.NoError(t, runholdCli.RemoveConfig(ctx, configResp.ID), "remove config")

	_, err = rawCli.ConfigInspect(ctx, configResp.ID, rawdocker.ConfigInspectOptions{})
	require.Error(t, err, "the config must be gone from the engine")

	secretResp, err := rawCli.SecretCreate(ctx, rawdocker.SecretCreateOptions{
		Spec: swarm.SecretSpec{
			Annotations: swarm.Annotations{
				Name: testenv.ResourceName(cluster.Spec.EnvID, "removal-secret"),
			},
			Data: []byte("removal-fixture"),
		},
	})
	require.NoError(t, err, "create secret")

	removeSecretAtCleanup(t, rawCli, secretResp.ID)

	require.NoError(t, runholdCli.RemoveSecret(ctx, secretResp.ID), "remove secret")

	_, err = rawCli.SecretInspect(ctx, secretResp.ID, rawdocker.SecretInspectOptions{})
	require.Error(t, err, "the secret must be gone from the engine")
}
