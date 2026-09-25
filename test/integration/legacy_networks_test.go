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
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	rawdocker "github.com/moby/moby/client"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/leinardi/runhold/internal/testenv"
)

// legacyCreateAPIVersion is the last Engine API that accepts networks at the top level of a
// service spec. The service is created through it directly because no SDK this repository uses
// still writes that field.
const legacyCreateAPIVersion = "v1.43"

// authorityWait bounds how long the network verdict takes once a cluster-wide snapshot has been
// prompted: the snapshot, its confirmation, and a projection read.
const authorityWait = 60 * time.Second

// networkTickHistory is how many of the last network reads a failed consumer poll reports. Enough
// to show a pattern across a few Swarm task retries, which come about five seconds apart.
const networkTickHistory = 20

// legacyServiceFacts is what must not move while Runhold refuses to update the service. The spec
// is compared whole, and PreviousSpec is what any update through the API leaves behind. The
// version index is deliberately not used: Swarm's own allocator bumps it after a create, with no
// update anyone sent.
type legacyServiceFacts struct {
	spec         json.RawMessage
	previousSpec json.RawMessage
}

// TestLegacyNetworks_ServiceUpdateRefused runs a service whose network is attached through the
// deprecated top-level Spec.Networks against a real daemon: a restart and a digest refresh are
// both dispatched to the agent and both refused there with service_update_unsupported, the service
// is left exactly as it was, and the network still counts it as a consumer.
func TestLegacyNetworks_ServiceUpdateRefused(t *testing.T) {
	requireCluster(t)
	requireEngineAPIBelow(t, swapAPIVersion)

	// DinD cannot reach this registry, so the task never runs: the service spec is all this case
	// needs, and a service update does not depend on a task pulling anything.
	regSrv := httptest.NewServer(quietRegistry())
	t.Cleanup(regSrv.Close)

	imageRef := strings.TrimPrefix(regSrv.URL, "http://") + "/test/legacy-net:v1"
	pushTestImage(t, imageRef, "legacy=1\n")

	rawCli := clusterClient(t)

	netName := testenv.ResourceName(cluster.Spec.EnvID, "legacy-net")
	netResp, err := rawCli.NetworkCreate(t.Context(), netName, rawdocker.NetworkCreateOptions{
		Driver:     "overlay",
		Attachable: true,
		Labels:     map[string]string{testenv.LabelEnvID: cluster.Spec.EnvID},
	})
	require.NoError(t, err, "create overlay network")
	removeNetworkAtCleanup(t, rawCli, netResp.ID)

	svcID := createLegacyNetworkService(t, imageRef, netResp.ID)
	removeServiceAtCleanup(t, rawCli, svcID)

	before := inspectLegacyService(t, svcID)

	var spec map[string]json.RawMessage

	require.NoError(t, json.Unmarshal(before.spec, &spec))
	require.Contains(t, string(spec["Networks"]), netResp.ID,
		"the daemon must report the network at the top level, or this case tests nothing")

	fix, _ := newController(t, &controllerOpts{debugEndpoints: true})
	// Every node gets an agent: a swarm network's consumer verdict needs each Swarm member's
	// inventory, and a node with no agent would leave it unknown.
	launchAgentPerNode(t, fix)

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
	}), "the legacy service must reach inventory within %s", inventoryWait)

	t.Run("restart_is_refused_by_the_agent", func(subT *testing.T) {
		requireUpdateRefused(subT, fix, "/api/services/"+svcID+"/restart")
		requireRefusalAudited(subT, fix, svcID, "service.restart")
	})

	t.Run("refresh_is_dispatched_and_refused_by_the_agent", func(subT *testing.T) {
		// A new digest under the same tag, so the refusal is reached through a refresh that was
		// genuinely due rather than one the controller turned away as current.
		pushTestImage(subT, imageRef, "legacy=2\n")

		eligible := poll(subT, inventoryWait, func() bool {
			var check struct {
				UpdateState string `json:"updateState"`
			}

			status, body := fix.request(subT, http.MethodPost, "/api/services/"+svcID+"/check", nil)
			if status != http.StatusOK || json.Unmarshal(body, &check) != nil {
				return false
			}

			return check.UpdateState == "update-available"
		})
		require.True(subT, eligible, "the bumped digest must make the service refreshable")

		requireUpdateRefused(subT, fix, "/api/services/"+svcID+"/refresh-digest")
		requireRefusalAudited(subT, fix, svcID, "service.image_digest_refresh")
	})

	t.Run("service_is_unchanged", func(subT *testing.T) {
		after := inspectLegacyService(subT, svcID)

		assert.JSONEq(subT, string(before.spec), string(after.spec),
			"the spec must be exactly as the daemon had it")
		assert.Empty(subT, after.previousSpec, "no update may have reached the daemon")
	})

	t.Run("network_still_counts_the_service_as_a_consumer", func(subT *testing.T) {
		// A swarm network's verdict needs confirmed cluster authority, which takes a second
		// cluster-wide snapshot from the manager's agent. A service event is what makes the agent
		// send one now rather than at its next resync, so a throwaway service is created.
		deploySwarmService(subT, cluster, imageRef, "legacy-net-nudge")

		ticks := newNetworkTickLog(networkTickHistory)

		inUse := poll(subT, authorityWait, func() bool {
			var nets networkListJSON

			fix.get(subT, "/api/networks", &nets)

			for _, item := range nets.Items {
				if item.Name != netName {
					continue
				}

				ticks.record(true, item.SafeToRemove, item.UnknownReason, item.UsedBy)

				if item.SafeToRemove != "in-use" {
					return false
				}

				for _, consumer := range item.UsedBy {
					if consumer.Type == "service" && consumer.ID == svcID {
						return true
					}
				}

				return false
			}

			ticks.record(false, "", nil, nil)

			return false
		})
		require.True(subT, inUse,
			"the network must name the legacy service as its consumer; the last %d reads:\n%s",
			networkTickHistory, ticks)
		// Logged on a pass too: how long the verdict took, and whether the row came and went on the
		// way, is the evidence a slow pass carries that a pass/fail line does not.
		subT.Logf("network reads until the verdict (last %d):\n%s", networkTickHistory, ticks)

		status, body := fix.request(subT, http.MethodDelete, "/api/networks/"+netResp.ID, nil)
		require.Equal(subT, http.StatusConflict, status, "removal preflight must block: %s", body)
		assert.Contains(subT, string(body), `"in_use"`)
	})
}

// createLegacyNetworkService creates a service through the old API with its network in the
// top-level Networks field, and returns its ID.
func createLegacyNetworkService(t *testing.T, imageRef, networkID string) string {
	t.Helper()

	spec := map[string]any{
		"Name":   testenv.ResourceName(cluster.Spec.EnvID, "legacy-net-svc"),
		"Labels": map[string]string{testenv.LabelEnvID: cluster.Spec.EnvID},
		"TaskTemplate": map[string]any{
			"ContainerSpec": map[string]any{"Image": imageRef},
		},
		"Mode":     map[string]any{"Replicated": map[string]any{"Replicas": 1}},
		"Networks": []map[string]any{{"Target": networkID}},
	}

	body, err := json.Marshal(spec)
	require.NoError(t, err)

	var created map[string]any

	status := engineRequest(
		t,
		http.MethodPost,
		"/"+legacyCreateAPIVersion+"/services/create",
		body,
		&created,
	)
	require.Equal(t, http.StatusCreated, status, "create the legacy service")

	serviceID, _ := created["ID"].(string)
	require.NotEmpty(t, serviceID)

	return serviceID
}

// inspectLegacyService reads the facts that must not change straight from the daemon's bytes.
func inspectLegacyService(t *testing.T, svcID string) legacyServiceFacts {
	t.Helper()

	var service map[string]json.RawMessage

	status := engineRequest(
		t,
		http.MethodGet,
		"/"+legacyCreateAPIVersion+"/services/"+svcID,
		nil,
		&service,
	)
	require.Equal(t, http.StatusOK, status, "inspect the legacy service")

	return legacyServiceFacts{spec: service["Spec"], previousSpec: service["PreviousSpec"]}
}

// engineRequest sends one plain HTTP request to the cluster manager's Engine API and decodes a
// JSON answer into out.
func engineRequest(t *testing.T, method, path string, body []byte, out any) int {
	t.Helper()

	base := "http://" + strings.TrimPrefix(cluster.Manager.DockerHost, "tcp://")

	req, err := http.NewRequestWithContext(t.Context(), method, base+path, bytes.NewReader(body))
	require.NoError(t, err)
	req.Header.Set("Content-Type", "application/json")

	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err, "%s %s", method, path)

	defer func() { _ = resp.Body.Close() }()

	if out != nil && resp.StatusCode < http.StatusMultipleChoices {
		require.NoError(t, json.NewDecoder(resp.Body).Decode(out), "decode %s %s", method, path)
	}

	return resp.StatusCode
}

// requireUpdateRefused posts a service update action and asserts the agent's refusal came back as
// a 409 carrying its own code.
func requireUpdateRefused(t *testing.T, fix *ctrlFixture, path string) {
	t.Helper()

	status, body := fix.request(t, http.MethodPost, path, nil)
	require.Equal(t, http.StatusConflict, status, "POST %s: %s", path, body)

	var errResp struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	}

	require.NoError(t, json.Unmarshal(body, &errResp))
	assert.Equal(t, "service_update_unsupported", errResp.Code)
	assert.Contains(t, errResp.Message, "redeploy")
}

// requireRefusalAudited asserts the dispatched action left an audit event whose outcome carries
// the refusal code. An event exists only for an action that was dispatched to the agent.
func requireRefusalAudited(t *testing.T, fix *ctrlFixture, svcID, action string) {
	t.Helper()

	var audit struct {
		Events []struct {
			Result  string `json:"result"`
			Outcome *struct {
				Kind  string `json:"kind"`
				Error *struct {
					Code string `json:"code"`
				} `json:"error"`
			} `json:"outcome"`
		} `json:"events"`
	}

	status := fix.get(
		t,
		"/api/audit?target_type=service&target_id="+svcID+"&action="+action,
		&audit,
	)
	require.Equal(t, http.StatusOK, status)
	require.Len(t, audit.Events, 1, "exactly one %s event must exist", action)

	evt := audit.Events[0]
	assert.Equal(t, "failure", evt.Result)

	if assert.NotNil(t, evt.Outcome, "the event must carry an outcome") &&
		assert.NotNil(t, evt.Outcome.Error, "the outcome must be the error arm") {
		assert.Equal(t, "service_update_unsupported", evt.Outcome.Error.Code)
	}
}

// networkTickLog keeps the most recent reads of one network row, so a poll that runs out of time
// can say what it saw rather than only that it never saw the answer it wanted. The difference
// matters here: a row that is absent between reads, a verdict that stays unknown, and a verdict
// that names the wrong consumers are three different faults behind the same timeout.
type networkTickLog struct {
	start time.Time
	limit int
	lines []string
}

func newNetworkTickLog(limit int) *networkTickLog {
	return &networkTickLog{start: time.Now(), limit: limit}
}

func (log *networkTickLog) String() string {
	return strings.Join(log.lines, "\n")
}

// record keeps one read: whether the row was listed at all, and if it was, its verdict and the
// consumers it names.
func (log *networkTickLog) record(
	present bool,
	safeToRemove string,
	unknownReason *string,
	usedBy []resourceConsumerJSON,
) {
	elapsed := time.Since(log.start).Round(10 * time.Millisecond)

	line := fmt.Sprintf("+%s absent", elapsed)

	if present {
		reason := "-"
		if unknownReason != nil {
			reason = *unknownReason
		}

		consumers := make([]string, 0, len(usedBy))
		for _, consumer := range usedBy {
			consumers = append(consumers, consumer.Type+":"+consumer.ID)
		}

		line = fmt.Sprintf("+%s present safeToRemove=%s unknownReason=%q usedBy=[%s]",
			elapsed, safeToRemove, reason, strings.Join(consumers, " "))
	}

	log.lines = append(log.lines, line)
	if len(log.lines) > log.limit {
		log.lines = log.lines[len(log.lines)-log.limit:]
	}
}
