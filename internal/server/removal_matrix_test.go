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

package server_test

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/stretchr/testify/require"

	"github.com/leinardi/runhold/internal/config"
	"github.com/leinardi/runhold/internal/transport/wire"
)

// TestRemovalMatrix_PerTypeSafetyStates drives every removal endpoint through the three answers the
// consumer projection can give.
//
// The matrix is the point. Each endpoint decides on its own row, its own routing and its own
// projection lookup, so a mistake in one kind is invisible from the others — and the mistake that
// matters is always the same one: treating `unknown` as a weaker `safe`. Coverage is incomplete far
// more often than it is complete (a restarting agent is enough), so this is the ordinary case, not
// an edge case.
func TestRemovalMatrix_PerTypeSafetyStates(t *testing.T) {
	t.Parallel()

	testSrv := newLiveServer(t, removalBootstrapToken)
	agentID, rawToken := enrollTestAgent(t, testSrv.URL, removalBootstrapToken)

	// A longer budget than waitTimeout: this test walks three inventory states in one context,
	// and each of them has to settle before the next assertion can be true.
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	conn := dialTestAgent(t, ctx, testSrv.URL, agentID, rawToken)

	sendTestMessage(t, ctx, conn, wire.TypeHello, wire.HelloPayload{
		Hostname:        "removal-host",
		OS:              "linux",
		Arch:            "amd64",
		EngineVersion:   testEngineVersion,
		SwarmRole:       "manager",
		DockerAvailable: true,
		SelfNodeID:      auditTestNodeID,
	})

	seedAuditInventory(t, ctx, testSrv.URL, conn)
	startFakeAgentResponder(ctx, conn)

	// --- unused: every kind removable -----------------------------------------------------
	for _, target := range []struct {
		name string
		path string
	}{
		{"network", "/api/networks/" + auditTestNetworkID},
		{"volume", "/api/volumes/" + auditTestVolumeName + "?agentId=" + agentID},
		{"config", "/api/configs/" + auditTestConfigID},
		{"secret", "/api/secrets/" + auditTestSecretID},
	} {
		// Deliberately sequential: each removal takes its target's dispatch lease, and the four
		// kinds share one fake agent whose responder answers one action at a time.
		status, _ := removeResource(t, ctx, testSrv.URL, target.path)
		require.Equal(t, http.StatusAccepted, status, "removing an unused %s", target.name)
	}

	// --- in use: refused per kind, and the refusal names the state, not a generic conflict ----
	//
	// Every kind gets its own consumer evidence, because every handler resolves its own verdict
	// from its own map: one that read another kind's answers would pass a network-only test
	// unchanged while happily removing a volume something is mounting.
	inUseSnapshot(t, ctx, conn)

	inUsePaths := map[string]string{
		"network": "/api/networks/" + removalInUseNetwork,
		"volume":  "/api/volumes/" + removalInUseVolume + "?agentId=" + agentID,
		"config":  "/api/configs/" + removalInUseConfig,
		"secret":  "/api/secrets/" + removalInUseSecret,
	}

	for kind, path := range inUsePaths {
		require.Eventually(t, func() bool {
			status, body := removeResource(t, ctx, testSrv.URL, path)

			return status == http.StatusConflict && body.Code == "in_use"
		}, waitTimeout, waitPoll, "an in-use %s must be refused as in_use", kind)
	}

	// --- unknown: refused too, and never as safe, for every kind ---------------------------
	// Closing the agent's connection is what makes the answer unknown: the rows survive, but the
	// session that vouched for them is gone, so nothing can say whether they are still current.
	conn.CloseNow()

	for kind, path := range inUsePaths {
		require.Eventually(t, func() bool {
			status, body := removeResource(t, ctx, testSrv.URL, path)

			return status == http.StatusConflict && body.Code == "safety_unknown"
		}, waitTimeout, waitPoll, "a %s with no live evidence must be refused as safety_unknown", kind)
	}
}

// TestRemovalRBAC_ViewerIsRefused: every removal endpoint is admin-only, and a viewer must be
// refused by the router rather than by anything downstream — a 403 before the resource is even
// looked up.
func TestRemovalRBAC_ViewerIsRefused(t *testing.T) {
	t.Parallel()

	const viewerToken = "removal-viewer-token"

	tokenFile := filepath.Join(t.TempDir(), "viewer.token")
	require.NoError(t, os.WriteFile(tokenFile, []byte(viewerToken), 0o600))

	testSrv := newAuthTestServer(t, config.AuthConfig{
		Mode: config.AuthModeAPITokens,
		APITokens: []config.APITokenAuthConfig{
			{Name: "viewer", Role: "viewer", TokenFile: tokenFile},
		},
	})

	// waitTimeout bounds one assertion; this context spans the whole test (see
	// TestMutatingRoutesProduceAuditEvents).
	ctx := t.Context()

	for _, path := range []string{
		"/api/networks/net-1",
		"/api/volumes/vol-1?agentId=agent-1",
		"/api/configs/cfg-1",
		"/api/secrets/sec-1",
		"/api/containers/ctr-1",
		"/api/services/svc-1",
	} {
		req, err := http.NewRequestWithContext(
			ctx,
			http.MethodDelete,
			testSrv.URL+path,
			http.NoBody,
		)
		require.NoError(t, err)

		req.Header.Set("Authorization", "Bearer "+viewerToken)
		// Even asking to override the protect label changes nothing: the role is checked first.
		req.Header.Set("X-Runhold-Override", "true")

		resp, err := http.DefaultClient.Do(req)
		require.NoError(t, err)

		func() {
			defer resp.Body.Close()

			require.Equal(t, http.StatusForbidden, resp.StatusCode, "DELETE %s", path)
		}()
	}
}

// removalErrorBody is the error envelope every refusal shares.
type removalErrorBody struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// removeResource issues the DELETE and reports what came back.
//
// It never calls require: these run inside require.Eventually conditions, which testify evaluates
// on its own goroutine, and t.FailNow from there is forbidden — it would turn a specific failure
// into a generic poll timeout. A transport error is reported as status 0 instead.
func removeResource(
	t *testing.T,
	ctx context.Context,
	testSrvURL, path string,
) (int, removalErrorBody) {
	t.Helper()

	var body removalErrorBody

	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, testSrvURL+path, http.NoBody)
	if err != nil {
		return 0, body
	}

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return 0, body
	}

	defer resp.Body.Close()

	_ = json.NewDecoder(resp.Body).Decode(&body)

	return resp.StatusCode, body
}

// inUseSnapshot reports one consumer for each removable kind: a container attached to a network
// and mounting a volume, and a service referencing a config and a secret.
func inUseSnapshot(t *testing.T, ctx context.Context, conn *websocket.Conn) {
	t.Helper()

	collectedAt := time.Now().UTC().Format(time.RFC3339)

	sendTestMessage(t, ctx, conn, wire.TypeInventorySnapshot, wire.InventorySnapshotPayload{
		// Only the kinds this snapshot carries: declaring a kind authoritative obliges the agent to
		// send its array, and a snapshot that claims more than it reports is rejected outright —
		// correctly, since a missing array is indistinguishable from "everything of this kind is
		// gone".
		Kinds: []wire.InventoryKind{
			wire.KindContainer, wire.KindNetwork, wire.KindVolume,
			wire.KindService, wire.KindConfig, wire.KindSecret,
		},
		Completeness: map[wire.InventoryKind]bool{
			wire.KindContainer: true, wire.KindNetwork: true, wire.KindVolume: true,
			wire.KindService: true, wire.KindConfig: true, wire.KindSecret: true,
		},
		CollectedAt: collectedAt,
		IsLeader:    true,
		Networks: []wire.NetworkRecord{{
			NetworkID:   removalInUseNetwork,
			Name:        "in-use-net",
			Driver:      "bridge",
			Scope:       "local",
			CollectedAt: collectedAt,
		}},
		Volumes: []wire.VolumeRecord{{
			VolumeName:  removalInUseVolume,
			Driver:      "local",
			Scope:       "local",
			CollectedAt: collectedAt,
		}},
		Configs: []wire.ConfigRecord{{
			ConfigID:    removalInUseConfig,
			Name:        "in-use-cfg",
			CollectedAt: collectedAt,
		}},
		Secrets: []wire.SecretRecord{{
			SecretID:    removalInUseSecret,
			Name:        "in-use-sec",
			CollectedAt: collectedAt,
		}},
		Containers: []wire.ContainerRecord{{
			ContainerID: "ctr-attached",
			Name:        "attached",
			ImageRef:    "nginx:1",
			Status:      "running",
			Networks:    []wire.ObjectRef{{ID: removalInUseNetwork}},
			Mounts: []wire.MountRef{{
				Type:        "volume",
				Name:        removalInUseVolume,
				Destination: "/data",
				Driver:      "local",
			}},
			CollectedAt: collectedAt,
		}},
		Services: []wire.ServiceRecord{{
			ServiceID:   "svc-consumer",
			Name:        "consumer",
			Mode:        "replicated",
			ImageRef:    "nginx:1",
			ConfigRefs:  []wire.ObjectRef{{ID: removalInUseConfig}},
			SecretRefs:  []wire.ObjectRef{{ID: removalInUseSecret}},
			CollectedAt: collectedAt,
		}},
	})
}

const (
	removalBootstrapToken = "removal-bootstrap-token"
	removalInUseNetwork   = "net-in-use-fixture"
	removalInUseVolume    = "vol-in-use-fixture"
	removalInUseConfig    = "cfg-in-use-fixture"
	removalInUseSecret    = "sec-in-use-fixture"
)
