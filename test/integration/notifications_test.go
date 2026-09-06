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
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/docker/docker/api/types/swarm"
	rawdocker "github.com/docker/docker/client"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/leinardi/runhold/internal/config"
	"github.com/leinardi/runhold/internal/testenv"
)

// TestNotifications_WebhookBatchAndDedup covers the v0.4c notification engine end-to-end: a maintenance job
// run matching a configured webhook route delivers exactly one batched notification per run
// (notifications.md "Notification Philosophy": batch, don't spam), carrying the canonical event
// name and a run-report deep link — and a second run within the default dedup window produces no
// additional delivery (notifications.md "Throttling and Deduplication").
func TestNotifications_WebhookBatchAndDedup(t *testing.T) {
	requireCluster(t)

	sink := newWebhookSink(t)

	maintCfg := config.MaintenanceConfig{
		Timezone: "UTC",
		Prune: config.PruneJobConfig{
			Enabled:            true,
			Schedule:           "0 3 * * *",
			Targets:            config.PruneTargetsConfig{Nodes: []string{"all"}},
			Policy:             config.PrunePolicyConfig{Containers: true},
			ConcurrencyPerNode: 1,
			Notify:             config.PruneNotifyConfig{OnSuccess: true},
		},
	}

	notifCfg := config.NotificationsConfig{
		Channels: config.NotificationChannelsConfig{
			Webhook: config.WebhookChannelConfig{Enabled: true, URL: sink.srv.URL},
		},
		Routes: []config.NotificationRouteConfig{
			{
				Match:  config.NotificationRouteMatch{Event: "prune.completed"},
				SendTo: []string{"webhook"},
			},
		},
	}

	fix, _ := newController(t, &controllerOpts{
		maintenance:        maintCfg,
		notifications:      notifCfg,
		startMaintenance:   true,
		startNotifications: true,
	})

	// One agent per node: a node with no agent bound to it makes its prune target fail, and a run
	// with a failed target classifies as prune.failed rather than the prune.completed this route
	// matches (internal/notify/classify.go).
	launchAgentPerNode(t, fix)

	runPruneToCompletion := func(subT *testing.T) {
		subT.Helper()

		var accepted struct {
			RunID string `json:"runId"`
		}
		fix.mustPost(
			subT, "/api/jobs/prune/run", map[string]bool{"dryRun": false},
			http.StatusAccepted, &accepted,
		)
		require.NotEmpty(subT, accepted.RunID)

		var report maintenanceRunPayload
		completed := poll(subT, inventoryWait, func() bool {
			st := fix.get(subT, "/api/maintenance/runs/"+accepted.RunID, &report)
			return st == http.StatusOK && report.Status != "running"
		})
		require.True(
			subT,
			completed,
			"prune run must reach a terminal status within %s",
			inventoryWait,
		)
		require.Equal(subT, "completed", report.Status)
	}

	t.Run("run_delivers_one_batched_webhook", func(subT *testing.T) {
		runPruneToCompletion(subT)

		delivered := poll(subT, inventoryWait, func() bool { return sink.count() >= 1 })
		require.True(
			subT,
			delivered,
			"webhook route must receive a notification within %s",
			inventoryWait,
		)

		assert.Equal(subT, 1, sink.count(), "one run must produce exactly one batched notification")

		payload := sink.last()
		assert.Equal(subT, "prune.completed", payload.Event)
		assert.Equal(subT, "job", payload.ResourceType)
		assert.Equal(subT, "prune", payload.ResourceID)
		assert.True(
			subT,
			strings.HasPrefix(payload.Link, "/maintenance/prune?runId="),
			"notification link must deep-link to the run report, got %q",
			payload.Link,
		)
	})

	t.Run("repeat_run_within_dedup_window_is_suppressed", func(subT *testing.T) {
		before := sink.count()

		runPruneToCompletion(subT)

		// Dedup is a negative assertion: poll for a short, bounded window to give a wrongly-delivered
		// notification a chance to arrive, then assert the count never moved.
		time.Sleep(2 * time.Second)
		assert.Equal(
			subT,
			before,
			sink.count(),
			"a second prune.completed within the default 15m dedup window must not redeliver",
		)
	})
}

// forceServiceUpdateFailure updates a running service's image to a tag that cannot be pulled,
// letting Swarm's own update supervisor (default FailureAction "pause" — no UpdateConfig is set
// on the service spec) drive UpdateStatus.State from "updating" into "paused". This simulates an
// operator/CI-triggered `docker service update` outside Runhold — exactly the runtime drift
// service.update_failed detects (notifications.md, roadmap §16.5).
func forceServiceUpdateFailure(t *testing.T, cl *testenv.Cluster, svcID string) {
	t.Helper()

	cli, err := rawdocker.NewClientWithOpts(
		rawdocker.WithHost(cl.Manager.DockerHost),
		rawdocker.WithAPIVersionNegotiation(),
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

// TestNotifications_ServiceUpdateFailed covers the v0.5 update/rollback forensics
// notification path end-to-end (roadmap §16.5): the hub diffs each inventory snapshot's
// swarm.UpdateStatus.State against the previously stored value (internal/transport/hub.
// upsertService) and, on a genuine transition into Swarm's own "paused" failure state, publishes
// service.update_failed to a configured webhook route.
func TestNotifications_ServiceUpdateFailed(t *testing.T) {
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

	fix, _ := newController(t, &controllerOpts{
		notifications:      notifCfg,
		startMaintenance:   true,
		startNotifications: true,
	})

	agentID, rawToken := fix.enroll(t, testBootstrapToken, cluster.Manager.Name)
	launchAgent(t, fix.baseURL, agentID, rawToken, cluster.Manager.DockerHost)

	nodesUp := poll(t, inventoryWait, func() bool {
		var result []map[string]any

		fix.get(t, "/api/nodes", &result)

		return len(result) > 0
	})
	require.True(t, nodesUp, "nodes must appear in /api/nodes within %s", inventoryWait)

	svcID := deployService(
		t, cluster, "wi2-update-failed", alpineImage, []string{"sleep", "3600"}, "",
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
