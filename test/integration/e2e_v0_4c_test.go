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
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/leinardi/runhold/internal/config"
)

// webhookPayload mirrors the JSON body internal/notify/webhook.go POSTs to a webhook channel.
type webhookPayload struct {
	Event        string    `json:"event"`
	Severity     string    `json:"severity"`
	ResourceType string    `json:"resourceType"`
	ResourceID   string    `json:"resourceId"`
	Summary      string    `json:"summary"`
	Link         string    `json:"link"`
	OccurredAt   time.Time `json:"occurredAt"`
}

// webhookSink is an httptest server that records every webhook POST it receives, safe for
// concurrent use by the notifier's background consume goroutine.
type webhookSink struct {
	srv *httptest.Server

	mu    sync.Mutex
	calls []webhookPayload
}

func newWebhookSink(t *testing.T) *webhookSink {
	t.Helper()

	sink := &webhookSink{}
	sink.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var payload webhookPayload

		err := json.NewDecoder(r.Body).Decode(&payload)
		if err == nil {
			sink.mu.Lock()
			sink.calls = append(sink.calls, payload)
			sink.mu.Unlock()
		}

		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(sink.srv.Close)

	return sink
}

func (sink *webhookSink) count() int {
	sink.mu.Lock()
	defer sink.mu.Unlock()

	return len(sink.calls)
}

func (sink *webhookSink) last() webhookPayload {
	sink.mu.Lock()
	defer sink.mu.Unlock()

	return sink.calls[len(sink.calls)-1]
}

// TestE2E_V0_4c_Notifications covers the v0.4c notification engine end-to-end: a maintenance job
// run matching a configured webhook route delivers exactly one batched notification per run
// (notifications.md "Notification Philosophy": batch, don't spam), carrying the canonical event
// name and a run-report deep link — and a second run within the default dedup window produces no
// additional delivery (notifications.md "Throttling and Deduplication").
func TestE2E_V0_4c_Notifications(t *testing.T) {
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

	fix, _ := newMaintenanceControllerWithNotifications(t, testBootstrapToken, maintCfg, notifCfg)

	agentID, rawToken := fix.enroll(t, testBootstrapToken, cluster.Manager.Name)
	launchAgent(t, fix.baseURL, agentID, rawToken, cluster.Manager.DockerHost)

	nodesUp := poll(t, inventoryWait, func() bool {
		var result []map[string]any

		fix.get(t, "/api/nodes", &result)

		return len(result) > 0
	})
	require.True(t, nodesUp, "nodes must appear in /api/nodes within %s", inventoryWait)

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
