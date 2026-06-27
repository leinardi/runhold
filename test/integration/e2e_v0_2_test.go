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
	"archive/tar"
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	dockerswarm "github.com/docker/docker/api/types/swarm"
	dockerclient "github.com/docker/docker/client"
	"github.com/google/go-containerregistry/pkg/authn"
	"github.com/google/go-containerregistry/pkg/name"
	gcrreg "github.com/google/go-containerregistry/pkg/registry"
	"github.com/google/go-containerregistry/pkg/v1/empty"
	"github.com/google/go-containerregistry/pkg/v1/mutate"
	"github.com/google/go-containerregistry/pkg/v1/remote"
	"github.com/google/go-containerregistry/pkg/v1/tarball"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/leinardi/runhold/internal/testenv"
)

// TestE2E_V0_2_RefreshDigest covers the v0.2 digest-refresh flows end-to-end:
//
//   - Happy path: mutable tag with a newer remote digest → 202 Accepted, audit event, history row.
//   - Semver-pinned without override → 409 policy_blocked.
//   - Semver-pinned with X-Runhold-Override: true → 202 Accepted.
//
// Registry: an in-process OCI registry (go-containerregistry/pkg/registry) bound to
// a random host port. Accessible at 127.0.0.1:PORT from the test process and the
// imagecheck engine (go-containerregistry treats loopback as HTTP/insecure by default).
// DinD nodes cannot reach this address, so Swarm tasks fail to pull — but ServiceUpdate
// is a spec-only change (QueryRegistry=false) and succeeds independently.
func TestE2E_V0_2_RefreshDigest(t *testing.T) {
	requireCluster(t)

	// In-process OCI registry.
	regSrv := httptest.NewServer(gcrreg.New())
	t.Cleanup(regSrv.Close)
	regAddr := strings.TrimPrefix(regSrv.URL, "http://")

	// Push two variants under the same mutable tag so the remote digest changes.
	floatingRef := regAddr + "/test/app:v1"
	digest1 := pushTestImage(t, floatingRef, "version=1\n")
	digest2 := pushTestImage(t, floatingRef, "version=2\n")
	require.NotEqual(t, digest1, digest2, "two pushes must yield different digests")

	// Push the semver image so the engine can resolve its digest during the override test.
	semverRef := regAddr + "/test/app:1.2.3"
	pushTestImage(t, semverRef, "version=1.2.3\n")

	// In-process controller. Uses registry.New(nil,0) which talks HTTP to loopback.
	fix := newController(t, testBootstrapToken)

	// Deploy Swarm services inside DinD. Tasks will fail to pull (DinD cannot reach
	// 127.0.0.1:PORT on the host) but the service specs are accepted immediately.
	floatingSvcID := deploySwarmService(t, cluster, floatingRef, "v02-app-float")
	semverSvcID := deploySwarmService(t, cluster, semverRef, "v02-app-semver")

	// Enroll and start the agent goroutine.
	agentID, rawToken := fix.enroll(t, testBootstrapToken, cluster.Manager.Name)
	launchAgent(t, fix.baseURL, agentID, rawToken, cluster.Manager.DockerHost)

	// Wait until both services appear in inventory.
	seen := make(map[string]bool)
	ready := poll(t, inventoryWait, func() bool {
		var result struct {
			Items []struct {
				ServiceID string `json:"serviceId"`
			} `json:"items"`
		}
		fix.get(t, "/api/services", &result)
		for _, item := range result.Items {
			seen[item.ServiceID] = true
		}
		return seen[floatingSvcID] && seen[semverSvcID]
	})
	require.True(t, ready, "both services must appear in /api/services within %s", inventoryWait)

	t.Run("floating_tag_refresh_returns_202_and_creates_audit_and_history", func(subT *testing.T) {
		var accepted struct {
			OperationID string `json:"operationId"`
			Status      string `json:"status"`
		}
		fix.mustPost(
			subT,
			"/api/services/"+floatingSvcID+"/refresh-digest",
			nil,
			http.StatusAccepted,
			&accepted,
		)
		assert.NotEmpty(subT, accepted.OperationID, "operationId must be set")
		assert.Equal(subT, "accepted", accepted.Status)

		var auditRow map[string]any
		auditStatus := fix.get(subT, "/api/audit/"+accepted.OperationID, &auditRow)
		require.Equal(
			subT,
			http.StatusOK,
			auditStatus,
			"audit row must exist for operation %s",
			accepted.OperationID,
		)
		assert.Equal(subT, "service.image_digest_refresh", auditRow["action"])

		var history struct {
			Items []struct {
				Outcome   string  `json:"outcome"`
				NewDigest *string `json:"newDigest,omitempty"`
				ImageRef  string  `json:"imageRef"`
			} `json:"items"`
			Total int `json:"total"`
		}
		histStatus := fix.get(subT, "/api/services/"+floatingSvcID+"/refresh-history", &history)
		require.Equal(subT, http.StatusOK, histStatus)
		require.Equal(subT, 1, history.Total, "exactly one history row expected")
		assert.Equal(subT, "applied", history.Items[0].Outcome)
		assert.Equal(subT, floatingRef, history.Items[0].ImageRef)
		if assert.NotNil(
			subT,
			history.Items[0].NewDigest,
			"new_digest must be set on applied run",
		) {
			assert.Equal(subT, digest2, *history.Items[0].NewDigest)
		}

		// Assert the Docker service spec was actually updated to reference the new digest.
		// ServiceUpdate is spec-only and does not require tasks to pull the image, so it
		// succeeds even though DinD nodes cannot reach the in-process registry.
		specCli, specCliErr := dockerclient.NewClientWithOpts(
			dockerclient.WithHost(cluster.Manager.DockerHost),
			dockerclient.WithAPIVersionNegotiation(),
		)
		require.NoError(subT, specCliErr, "create docker client for spec assertion")
		subT.Cleanup(func() { _ = specCli.Close() })

		specUpdated := poll(subT, inventoryWait, func() bool {
			svc, _, err := specCli.ServiceInspectWithRaw(
				subT.Context(),
				floatingSvcID,
				dockerswarm.ServiceInspectOptions{},
			)
			return err == nil &&
				strings.Contains(svc.Spec.TaskTemplate.ContainerSpec.Image, digest2)
		})
		require.True(subT, specUpdated,
			"Docker service spec must reference new digest %s within %s", digest2, inventoryWait)
	})

	t.Run("semver_pinned_without_override_returns_409_policy_blocked", func(subT *testing.T) {
		status, body := fix.request(
			subT,
			http.MethodPost,
			"/api/services/"+semverSvcID+"/refresh-digest",
			nil,
		)
		require.Equal(subT, http.StatusConflict, status)
		var errResp map[string]any
		err := json.Unmarshal(body, &errResp)
		require.NoError(subT, err)
		assert.Equal(subT, "policy_blocked", errResp["code"])
	})

	t.Run("semver_pinned_with_override_returns_202_and_creates_audit", func(subT *testing.T) {
		var accepted struct {
			OperationID string `json:"operationId"`
			Status      string `json:"status"`
		}
		postRefreshOverride(subT, fix, semverSvcID, http.StatusAccepted, &accepted)
		assert.NotEmpty(subT, accepted.OperationID, "operationId must be set")
		assert.Equal(subT, "accepted", accepted.Status)

		var auditRow map[string]any
		auditStatus := fix.get(subT, "/api/audit/"+accepted.OperationID, &auditRow)
		require.Equal(
			subT,
			http.StatusOK,
			auditStatus,
			"audit row must exist for override operation",
		)
		assert.Equal(subT, "service.image_digest_refresh", auditRow["action"])
	})
}

// pushTestImage creates a minimal OCI image with the given content as a single tar
// layer, pushes it to imageRef, and returns the manifest digest ("sha256:...").
// Calling it twice with different content under the same tag produces two distinct digests.
func pushTestImage(t *testing.T, imageRef, content string) string {
	t.Helper()

	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	data := []byte(content)
	err := tw.WriteHeader(&tar.Header{Name: "content.txt", Size: int64(len(data)), Mode: 0o644})
	require.NoError(t, err)
	_, err = tw.Write(data)
	require.NoError(t, err)
	err = tw.Close()
	require.NoError(t, err)

	layer, err := tarball.LayerFromReader(&buf)
	require.NoError(t, err)

	img, err := mutate.AppendLayers(empty.Image, layer)
	require.NoError(t, err)

	ref, err := name.ParseReference(imageRef, name.Insecure)
	require.NoError(t, err)

	err = remote.Write(ref, img, remote.WithAuth(authn.Anonymous))
	require.NoError(t, err)

	digest, err := img.Digest()
	require.NoError(t, err)

	return digest.String()
}

// deploySwarmService creates a single-replica Swarm service inside the test cluster
// with the given image reference. Does not wait for tasks to start — services pointing
// at the in-process registry will fail to pull from within DinD, which is expected.
// Returns the Docker service ID.
func deploySwarmService(t *testing.T, cl *testenv.Cluster, imageRef, baseName string) string {
	t.Helper()

	cli, err := dockerclient.NewClientWithOpts(
		dockerclient.WithHost(cl.Manager.DockerHost),
		dockerclient.WithAPIVersionNegotiation(),
	)
	require.NoError(t, err, "create Docker client for %s", cl.Manager.DockerHost)
	t.Cleanup(func() { _ = cli.Close() })

	replicas := uint64(1)
	spec := dockerswarm.ServiceSpec{
		Annotations: dockerswarm.Annotations{
			Name:   testenv.ResourceName(cl.Spec.EnvID, baseName),
			Labels: map[string]string{testenv.LabelEnvID: cl.Spec.EnvID},
		},
		TaskTemplate: dockerswarm.TaskSpec{
			ContainerSpec: &dockerswarm.ContainerSpec{Image: imageRef},
		},
		Mode: dockerswarm.ServiceMode{
			Replicated: &dockerswarm.ReplicatedService{Replicas: &replicas},
		},
	}

	resp, err := cli.ServiceCreate(t.Context(), spec, dockerswarm.ServiceCreateOptions{})
	require.NoError(t, err, "create service %q", spec.Name)

	svcID := resp.ID
	t.Cleanup(func() {
		rmErr := cli.ServiceRemove(context.Background(), svcID)
		if rmErr != nil {
			t.Logf("cleanup: remove service %s: %v", svcID, rmErr)
		}
	})

	return svcID
}

// postRefreshOverride sends POST /api/services/{id}/refresh-digest with
// X-Runhold-Override: true and decodes the response into out when status matches.
func postRefreshOverride(
	t *testing.T,
	fix *ctrlFixture,
	serviceID string,
	wantStatus int,
	out any,
) {
	t.Helper()

	req, err := http.NewRequestWithContext(
		t.Context(),
		http.MethodPost,
		fix.baseURL+"/api/services/"+serviceID+"/refresh-digest",
		http.NoBody,
	)
	require.NoError(t, err)
	req.Header.Set("X-Runhold-Override", "true")

	resp, err := fix.client.Do(req)
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()

	assert.Equal(t, wantStatus, resp.StatusCode)
	if out != nil && resp.StatusCode == wantStatus {
		err = json.NewDecoder(resp.Body).Decode(out)
		require.NoError(t, err)
	}
}
