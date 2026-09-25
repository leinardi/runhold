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
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/leinardi/runhold/internal/testenv"
)

// swapAPIVersion is the first Engine API that carries a service's swap settings. A daemon clears
// both fields on an update sent at an older version (daemon/server/router/swarm/helpers.go), which
// is why an agent on the v28 SDK -- capped at 1.51 -- cleared them on every restart and refresh.
const swapAPIVersion = "v1.52"

// Swap settings declared on the service. Only the spec is checked: whether the kernel can enforce
// swap for the tasks does not change what the daemon stores.
const (
	swapMemoryLimit = 64 << 20
	swapBytes       = 128 << 20
	swapSwappiness  = 10
)

// TestSwapBytes_SurviveRestartAndRefresh: a restart and a digest refresh send the whole spec back,
// and on Docker 29 that spec now includes SwapBytes and MemorySwappiness. Both must still be what
// the operator declared once each update has landed.
func TestSwapBytes_SurviveRestartAndRefresh(t *testing.T) {
	requireCluster(t)
	requireEngineAPI(t, swapAPIVersion)

	regSrv := httptest.NewServer(quietRegistry())
	t.Cleanup(regSrv.Close)

	imageRef := strings.TrimPrefix(regSrv.URL, "http://") + "/test/swap:v1"
	pushTestImage(t, imageRef, "swap=1\n")

	svcID := createSwapService(t, imageRef)

	rawCli := clusterClient(t)
	// Not t.Context(): it is already canceled when cleanups run.
	t.Cleanup(func() { _ = rawCli.ServiceRemove(context.Background(), svcID) })

	requireSwapKept(t, svcID, 0)

	fix, _ := newController(t, &controllerOpts{debugEndpoints: true})
	agentID, rawToken := fix.enroll(t, cluster.Manager.Name)
	launchAgent(t, fix.baseURL, agentID, rawToken, cluster.Manager.DockerHost)

	require.True(t, poll(t, inventoryWait, func() bool {
		var result struct {
			Items []struct {
				ServiceID string `json:"serviceId"`
			} `json:"items"`
		}
		fix.get(t, "/api/services", &result)

		for _, item := range result.Items {
			if item.ServiceID == svcID {
				return true
			}
		}

		return false
	}), "the service must reach inventory within %s", inventoryWait)

	t.Run("restart", func(subT *testing.T) {
		fix.mustPost(subT, "/api/services/"+svcID+"/restart", nil, http.StatusAccepted, nil)

		require.True(subT, poll(subT, inventoryWait, func() bool {
			return swapSpec(subT, svcID).ForceUpdate == 1
		}), "the restart must reach the daemon within %s", inventoryWait)

		requireSwapKept(subT, svcID, 1)
	})

	t.Run("refresh", func(subT *testing.T) {
		digest := pushTestImage(subT, imageRef, "swap=2\n")

		require.True(subT, poll(subT, inventoryWait, func() bool {
			var check struct {
				UpdateState string `json:"updateState"`
			}

			status, body := fix.request(subT, http.MethodPost, "/api/services/"+svcID+"/check", nil)

			return status == http.StatusOK && json.Unmarshal(body, &check) == nil &&
				check.UpdateState == "update-available"
		}), "the bumped digest must make the service refreshable")

		fix.mustPost(subT, "/api/services/"+svcID+"/refresh-digest", nil, http.StatusAccepted, nil)

		require.True(subT, poll(subT, inventoryWait, func() bool {
			return strings.HasSuffix(swapSpec(subT, svcID).Image, "@"+digest)
		}), "the refresh must reach the daemon within %s", inventoryWait)

		requireSwapKept(subT, svcID, 1)
	})
}

// requireEngineAPI skips a test the cluster's engine is too old for.
func requireEngineAPI(t *testing.T, version string) {
	t.Helper()

	if !engineAPIAtLeast(t, version) {
		t.Skipf("the engine's API is older than %s", version)
	}
}

// engineAPIAtLeast reports whether the cluster's engine speaks version or newer.
func engineAPIAtLeast(t *testing.T, version string) bool {
	t.Helper()

	var engine map[string]json.RawMessage

	status := engineRequest(t, http.MethodGet, "/version", nil, &engine)
	require.Equal(t, http.StatusOK, status, "engine version")

	var apiVersion string

	require.NoError(t, json.Unmarshal(engine["ApiVersion"], &apiVersion), "engine API version")

	return apiVersionAtLeast(apiVersion, strings.TrimPrefix(version, "v"))
}

// requireEngineAPIBelow skips a test that only an engine older than version can set up.
//
// Docker 29 (API 1.52 and newer) moves a service's top-level networks under its task template when
// it stores the service, so no service it holds has legacy networks for an update to drop.
func requireEngineAPIBelow(t *testing.T, version string) {
	t.Helper()

	if engineAPIAtLeast(t, version) {
		t.Skipf("the engine's API is %s or newer", version)
	}
}

// apiVersionAtLeast compares two "major.minor" Engine API versions.
func apiVersionAtLeast(have, want string) bool {
	haveMajor, haveMinor := splitAPIVersion(have)
	wantMajor, wantMinor := splitAPIVersion(want)

	return haveMajor > wantMajor || (haveMajor == wantMajor && haveMinor >= wantMinor)
}

func splitAPIVersion(version string) (major, minor int) {
	majorText, minorText, _ := strings.Cut(version, ".")
	major, _ = strconv.Atoi(majorText)
	minor, _ = strconv.Atoi(minorText)

	return major, minor
}

// createSwapService creates the service through the Engine API at swapAPIVersion, the first one
// that stores its swap settings.
func createSwapService(t *testing.T, imageRef string) string {
	t.Helper()

	spec := map[string]any{
		"Name":   testenv.ResourceName(cluster.Spec.EnvID, "swap-svc"),
		"Labels": map[string]string{testenv.LabelEnvID: cluster.Spec.EnvID},
		"TaskTemplate": map[string]any{
			"ContainerSpec": map[string]any{"Image": imageRef},
			"Resources": map[string]any{
				"Limits":           map[string]any{"MemoryBytes": swapMemoryLimit},
				"SwapBytes":        swapBytes,
				"MemorySwappiness": swapSwappiness,
			},
		},
		"Mode": map[string]any{"Replicated": map[string]any{"Replicas": 1}},
	}

	body, err := json.Marshal(spec)
	require.NoError(t, err)

	var created map[string]any

	status := engineRequest(
		t,
		http.MethodPost,
		"/"+swapAPIVersion+"/services/create",
		body,
		&created,
	)
	require.Equal(t, http.StatusCreated, status, "create the service")

	serviceID, _ := created["ID"].(string)
	require.NotEmpty(t, serviceID)

	return serviceID
}

// swapFacts is what the daemon holds for the service now.
type swapFacts struct {
	ForceUpdate      int
	Image            string
	SwapBytes        *int64
	MemorySwappiness *int64
}

func swapSpec(t *testing.T, svcID string) swapFacts {
	t.Helper()

	var service struct {
		Spec struct {
			TaskTemplate struct {
				ContainerSpec struct {
					Image string
				}
				Resources struct {
					SwapBytes        *int64
					MemorySwappiness *int64
				}
				ForceUpdate int
			}
		}
	}

	status := engineRequest(t, http.MethodGet, "/"+swapAPIVersion+"/services/"+svcID, nil, &service)
	require.Equal(t, http.StatusOK, status, "inspect the service")

	template := &service.Spec.TaskTemplate

	return swapFacts{
		ForceUpdate:      template.ForceUpdate,
		Image:            template.ContainerSpec.Image,
		SwapBytes:        template.Resources.SwapBytes,
		MemorySwappiness: template.Resources.MemorySwappiness,
	}
}

func requireSwapKept(t *testing.T, svcID string, forceUpdate int) {
	t.Helper()

	facts := swapSpec(t, svcID)

	require.Equal(t, forceUpdate, facts.ForceUpdate, "the updates that reached the daemon")

	if assert.NotNil(t, facts.SwapBytes, "SwapBytes was cleared") {
		assert.EqualValues(t, swapBytes, *facts.SwapBytes)
	}

	if assert.NotNil(t, facts.MemorySwappiness, "MemorySwappiness was cleared") {
		assert.EqualValues(t, swapSwappiness, *facts.MemorySwappiness)
	}
}
