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
	"strings"
	"testing"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"github.com/docker/docker/api/types/swarm"
	dockerclient "github.com/docker/docker/client"
	"github.com/stretchr/testify/require"

	"github.com/leinardi/runhold/internal/config"
	"github.com/leinardi/runhold/internal/testenv"
)

// forceServiceUpdateFailure updates a running service's image to a tag that cannot be pulled,
// letting Swarm's own update supervisor (default FailureAction "pause" — no UpdateConfig is set
// on the service spec) drive UpdateStatus.State from "updating" into "paused". This simulates an
// operator/CI-triggered `docker service update` outside Runhold — exactly the runtime drift
// service.update_failed detects (notifications.md, roadmap §16.5).
func forceServiceUpdateFailure(t *testing.T, cl *testenv.Cluster, svcID string) {
	t.Helper()

	cli, err := dockerclient.NewClientWithOpts(
		dockerclient.WithHost(cl.Manager.DockerHost),
		dockerclient.WithAPIVersionNegotiation(),
	)
	require.NoError(t, err, "create Docker client for %s", cl.Manager.DockerHost)
	t.Cleanup(func() { _ = cli.Close() })

	svc, _, err := cli.ServiceInspectWithRaw(t.Context(), svcID, swarm.ServiceInspectOptions{})
	require.NoError(t, err, "inspect service %s", svcID)

	svc.Spec.TaskTemplate.ContainerSpec.Image = "alpine:runhold-notify-test-missing-tag"

	_, err = cli.ServiceUpdate(
		t.Context(),
		svcID,
		svc.Version,
		svc.Spec,
		swarm.ServiceUpdateOptions{},
	)
	require.NoError(t, err, "update service %s to unpullable image", svcID)
}

// TestE2E_V0_5_ServiceUpdateFailedNotification covers the v0.5 update/rollback forensics
// notification path end-to-end (roadmap §16.5): the hub diffs each inventory snapshot's
// swarm.UpdateStatus.State against the previously stored value (internal/transport/hub.
// upsertService) and, on a genuine transition into Swarm's own "paused" failure state, publishes
// service.update_failed to a configured webhook route.
func TestE2E_V0_5_ServiceUpdateFailedNotification(t *testing.T) {
	requireCluster(t)

	sink := newWebhookSink(t)

	notifCfg := config.NotificationsConfig{
		Channels: config.NotificationChannelsConfig{
			Webhook: config.WebhookChannelConfig{Enabled: true, URL: sink.srv.URL},
		},
		Routes: []config.NotificationRouteConfig{
			{
				Match:  config.NotificationRouteMatch{Event: "service.update_failed"},
				SendTo: []string{"webhook"},
			},
		},
	}

	fix, _ := newMaintenanceControllerWithNotifications(
		t, testBootstrapToken, config.MaintenanceConfig{}, notifCfg,
	)

	agentID, rawToken := fix.enroll(t, testBootstrapToken, cluster.Manager.Name)
	launchAgent(t, fix.baseURL, agentID, rawToken, cluster.Manager.DockerHost)

	nodesUp := poll(t, inventoryWait, func() bool {
		var result []map[string]any

		fix.get(t, "/api/nodes", &result)

		return len(result) > 0
	})
	require.True(t, nodesUp, "nodes must appear in /api/nodes within %s", inventoryWait)

	svcID := deployService(
		t, cluster, "wi2-update-failed", v3AlpineImage, []string{"sleep", "3600"}, "",
	)

	servicesUp := poll(t, containerRegisterWait, func() bool {
		var result struct {
			Items []struct {
				ServiceID string `json:"serviceId"`
			} `json:"items"`
		}

		fix.get(t, "/api/services", &result)

		return len(result.Items) > 0
	})
	require.True(
		t, servicesUp, "service must appear in /api/services within %s", containerRegisterWait,
	)

	forceServiceUpdateFailure(t, cluster, svcID)

	delivered := poll(t, containerRegisterWait, func() bool { return sink.count() >= 1 })
	require.True(
		t, delivered,
		"webhook route must receive service.update_failed within %s", containerRegisterWait,
	)

	note := sink.last()
	require.Equal(t, "service.update_failed", note.Event)
	require.Equal(t, "service", note.ResourceType)
	require.Equal(t, svcID, note.ResourceID)
}

// TestE2E_V0_5_DockerEventStream covers the live Docker event stream end-to-end (roadmap
// §16.5): the agent forwards each raw daemon event as a docker.event wire message, the hub
// persists it to docker_events and republishes it to browsers on /api/stream/events. The
// assertion deliberately reads the browser stream rather than the DB, since that is the
// contract the UI consumes.
func TestE2E_V0_5_DockerEventStream(t *testing.T) {
	requireCluster(t)

	fix := newController(t, testBootstrapToken)

	agentID, rawToken := fix.enroll(t, testBootstrapToken, cluster.Manager.Name)
	launchAgent(t, fix.baseURL, agentID, rawToken, cluster.Manager.DockerHost)

	nodesUp := poll(t, inventoryWait, func() bool {
		var result []map[string]any

		fix.get(t, "/api/nodes", &result)

		return len(result) > 0
	})
	require.True(t, nodesUp, "nodes must appear in /api/nodes within %s", inventoryWait)

	wsURL := "ws" + strings.TrimPrefix(fix.baseURL, "http") + "/api/stream/events"

	wsCtx, wsCancel := context.WithTimeout(t.Context(), containerRegisterWait)
	defer wsCancel()

	//nolint:bodyclose // body is hijacked by the WebSocket library after upgrade
	conn, _, dialErr := websocket.Dial(wsCtx, wsURL, nil)
	require.NoError(t, dialErr, "dial WS event stream")

	defer conn.CloseNow()

	// Deploying after the stream is open guarantees the resulting daemon events are observed
	// live rather than raced against the subscription.
	_ = deployService(
		t, cluster, "wi4-docker-events", v3AlpineImage, []string{"sleep", "3600"}, "",
	)

	var observed struct {
		Type    string `json:"type"`
		Payload struct {
			AgentID string `json:"agentId"`
			Type    string `json:"type"`
			Action  string `json:"action"`
			ActorID string `json:"actorId"`
		} `json:"payload"`
	}

	found := false

	for !found {
		readErr := wsjson.Read(wsCtx, conn, &observed)
		if readErr != nil {
			break
		}

		found = observed.Type == "docker.event"
	}

	require.True(t, found, "expected a docker.event on the WS stream within %s",
		containerRegisterWait)
	require.Equal(t, agentID, observed.Payload.AgentID, "event must name the observing agent")
	require.NotEmpty(t, observed.Payload.Action, "event must carry a daemon action")
	require.NotEmpty(t, observed.Payload.ActorID, "event must carry an actor id")
}

// TestE2E_V0_5_OnDemandStats covers the v0.5 on-demand CPU/Mem path end-to-end (roadmap §16.5):
// GET /api/{containers,services}/{id}/stats dispatch a stats.containers action to the owning
// agent, which samples the local engine and returns a live reading.
//
// It also pins the auditing decision: sampling is a read, and reads are not audited
// (data-model.md), so a polling detail page must not append to the audit log.
func TestE2E_V0_5_OnDemandStats(t *testing.T) {
	requireCluster(t)

	fix := newController(t, testBootstrapToken)

	agentID, rawToken := fix.enroll(t, testBootstrapToken, cluster.Manager.Name)
	launchAgent(t, fix.baseURL, agentID, rawToken, cluster.Manager.DockerHost)

	svcID := deployService(
		t, cluster, "wi6-stats", v3AlpineImage, []string{"sleep", "3600"}, "",
	)

	// The container has to be Running before it can report CPU: a task that is still being
	// scheduled has no cgroup to read.
	var containerID string

	up := poll(t, containerRegisterWait, func() bool {
		var result struct {
			Items []struct {
				ContainerID    string `json:"containerId"`
				Status         string `json:"status"`
				SwarmServiceID string `json:"swarmServiceId"`
			} `json:"items"`
		}

		fix.get(t, "/api/containers", &result)

		for _, item := range result.Items {
			if item.SwarmServiceID == svcID && item.Status == "running" {
				containerID = item.ContainerID

				return true
			}
		}

		return false
	})
	require.True(t, up, "a running container for %s must appear within %s",
		svcID, containerRegisterWait)

	auditBefore := auditEventCount(t, fix)

	var containerStats struct {
		ContainerID string   `json:"containerId"`
		CPUPercent  *float64 `json:"cpuPercent"`
		MemoryBytes *uint64  `json:"memoryBytes"`
		SampledAt   string   `json:"sampledAt"`
		Error       string   `json:"error"`
	}

	status := fix.get(t, "/api/containers/"+containerID+"/stats", &containerStats)
	require.Equal(t, 200, status, "container stats must return 200")
	require.Empty(t, containerStats.Error, "container sample must not report an error")
	require.Equal(t, containerID, containerStats.ContainerID)
	require.NotNil(t, containerStats.CPUPercent, "a running container must report a CPU reading")
	require.NotNil(t, containerStats.MemoryBytes, "a running container must report memory")
	require.Positive(t, *containerStats.MemoryBytes, "a running container uses some memory")
	require.NotEmpty(t, containerStats.SampledAt, "sample must be timestamped")

	var serviceStats struct {
		ServiceID   string   `json:"serviceId"`
		CPUPercent  *float64 `json:"cpuPercent"`
		MemoryBytes *uint64  `json:"memoryBytes"`
		Containers  int      `json:"containers"`
		Sampled     int      `json:"sampled"`
	}

	status = fix.get(t, "/api/services/"+svcID+"/stats", &serviceStats)
	require.Equal(t, 200, status, "service stats must return 200")
	require.Equal(t, svcID, serviceStats.ServiceID)
	require.Equal(t, 1, serviceStats.Containers, "the single replica must be counted")
	require.Equal(t, 1, serviceStats.Sampled, "the single replica must be sampled")
	require.NotNil(t, serviceStats.MemoryBytes, "aggregate must carry the sampled memory")
	require.Positive(t, *serviceStats.MemoryBytes)

	require.Equal(t, auditBefore, auditEventCount(t, fix),
		"stats sampling is a read and must not write audit events")
}

// auditEventCount returns how many audit events the controller currently holds.
func auditEventCount(t *testing.T, fix *ctrlFixture) int {
	t.Helper()

	var result struct {
		Total int `json:"total"`
	}

	status := fix.get(t, "/api/audit", &result)
	require.Equal(t, 200, status, "audit list must return 200")

	return result.Total
}
