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
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	rawdocker "github.com/moby/moby/client"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestDigestRefresh_SwarmService covers the v0.2 digest-refresh flows end-to-end:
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
func TestDigestRefresh_SwarmService(t *testing.T) {
	requireCluster(t)

	// In-process OCI registry.
	regSrv := httptest.NewServer(quietRegistry())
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
	fix, _ := newController(t, &controllerOpts{debugEndpoints: true})

	// Deploy Swarm services inside DinD. Tasks will fail to pull (DinD cannot reach
	// 127.0.0.1:PORT on the host) but the service specs are accepted immediately.
	floatingSvcID := deploySwarmService(t, cluster, floatingRef, "v02-app-float")
	semverSvcID := deploySwarmService(t, cluster, semverRef, "v02-app-semver")

	// Enroll and start the agent goroutine.
	agentID, rawToken := fix.enroll(t, cluster.Manager.Name)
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
		specCli := clusterClient(subT)

		specUpdated := poll(subT, inventoryWait, func() bool {
			inspected, err := specCli.ServiceInspect(
				subT.Context(),
				floatingSvcID,
				rawdocker.ServiceInspectOptions{},
			)

			return err == nil &&
				strings.Contains(inspected.Service.Spec.TaskTemplate.ContainerSpec.Image, digest2)
		})
		require.True(subT, specUpdated,
			"Docker service spec must reference new digest %s within %s", digest2, inventoryWait)

		assertServiceTasksFilter(subT, fix, floatingSvcID, semverSvcID)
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

// assertServiceTasksFilter reads a service's tasks back through /api/tasks in both of the filter's
// spellings (QA-99): the contract's serviceId and the older service_id must answer the same set,
// and that set must be this service's alone — a filter the handler ignored would return the other
// service's tasks too. None of these tasks ever ran (DinD cannot pull from the test registry), so
// none may carry a start time (QA-72).
func assertServiceTasksFilter(t *testing.T, fix *ctrlFixture, serviceID, otherServiceID string) {
	t.Helper()

	type taskList struct {
		Items []struct {
			TaskID       string  `json:"taskId"`
			ServiceID    string  `json:"serviceId"`
			CurrentState string  `json:"currentState"`
			StartedAt    *string `json:"startedAt"`
		} `json:"items"`
	}

	var camel taskList

	listed := poll(t, inventoryWait, func() bool {
		fix.get(t, "/api/tasks?serviceId="+serviceID, &camel)

		return len(camel.Items) > 0
	})
	require.True(
		t,
		listed,
		"the service's tasks must appear in /api/tasks within %s",
		inventoryWait,
	)

	for _, task := range camel.Items {
		assert.Equal(t, serviceID, task.ServiceID, "serviceId must narrow the list to the service")
		assert.NotEqual(t, otherServiceID, task.ServiceID)

		if task.CurrentState != "running" {
			assert.Nil(t, task.StartedAt, "task %s never ran, so it has no start", task.TaskID)
		}
	}

	var snake taskList

	fix.get(t, "/api/tasks?service_id="+serviceID, &snake)

	for _, task := range snake.Items {
		assert.Equal(t, serviceID, task.ServiceID, "service_id must narrow the list too")
	}
}
