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
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/leinardi/runhold/internal/audit"
	"github.com/leinardi/runhold/internal/config"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/image"
	"github.com/leinardi/runhold/internal/registry"
	"github.com/leinardi/runhold/internal/server"
)

// errFakeRegistryUnreachable is returned unconditionally by alwaysFailRegistryClient, standing in
// for "the registry could not be reached" without ever making a real network call.
var errFakeRegistryUnreachable = errors.New("fake registry: unreachable")

// alwaysFailRegistryClient is a registry.Client that fails every resolution immediately and
// in-process — no DNS lookup, no network I/O, no dependency on the test environment's
// connectivity — so a test exercising a real registry-check failure path stays fast and
// deterministic regardless of where it runs.
type alwaysFailRegistryClient struct{}

func (alwaysFailRegistryClient) ResolveDigest(
	_ context.Context,
	_ image.Ref,
	_ registry.Platform,
) (registry.RemoteDigest, error) {
	return registry.RemoteDigest{}, errFakeRegistryUnreachable
}

// capturedWebhookCall is one delivered notification, decoded from the webhook channel's JSON body
// (internal/notify's webhook payload shape: event/severity/resourceType/resourceId/summary/...).
type capturedWebhookCall struct {
	Event      string `json:"event"`
	ResourceID string `json:"resourceId"`
}

// webhookCapture is a minimal httptest-backed webhook receiver, safe for concurrent delivery.
type webhookCapture struct {
	mu    sync.Mutex
	calls []capturedWebhookCall
}

func (wc *webhookCapture) handler(resp http.ResponseWriter, req *http.Request) {
	var call capturedWebhookCall

	err := json.NewDecoder(req.Body).Decode(&call)
	if err == nil {
		wc.mu.Lock()
		wc.calls = append(wc.calls, call)
		wc.mu.Unlock()
	}

	resp.WriteHeader(http.StatusOK)
}

func (wc *webhookCapture) received() []capturedWebhookCall {
	wc.mu.Lock()
	defer wc.mu.Unlock()

	return append([]capturedWebhookCall(nil), wc.calls...)
}

// TestStartupSweep_PublishesImageCheckStale_AfterNotificationsStarted locks in two things
// together, matching cmd/controller/main.go's real startup sequence: (1) the startup image-check
// sweep — the only scan run that ever happens for an operator who leaves the scheduled
// maintenance.image_scan job disabled (its default) — evaluates and publishes image_check.stale,
// not only the unmatched registry-host warning; and (2) that notification actually reaches a
// configured channel when the notifier is started *before* the sweep runs, the ordering
// cmd/controller/main.go must preserve (StartNotifications before StartupSweep) since the event
// bus has no history/replay — a sweep publishing before the notifier subscribes would lose the
// notification permanently, with no signal that it happened.
//
// The server is wired to alwaysFailRegistryClient (not a real registry.Client), so the
// registry check fails immediately, in-process, with no DNS lookup or network I/O — the test's
// determinism and speed do not depend on the test environment's connectivity. That failure
// leaves the image_checks row's last_success_at NULL — immediately stale per images.md §9.10.4.
func TestStartupSweep_PublishesImageCheckStale_AfterNotificationsStarted(t *testing.T) {
	t.Parallel()

	sqlDB, err := db.Open(context.Background(), ":memory:")
	require.NoError(t, err)

	t.Cleanup(func() { sqlDB.Close() })

	err = db.Migrate(context.Background(), sqlDB)
	require.NoError(t, err)

	queries := db.New(sqlDB)

	const trackedImageRef = "ghcr.io/acme/app:latest"

	err = queries.UpsertService(context.Background(), &db.UpsertServiceParams{
		ServiceID: "svc-1",
		Name:      "app",
		Mode:      "replicated",
		ImageRef:  trackedImageRef,
	})
	require.NoError(t, err)

	webhook := &webhookCapture{}
	webhookSrv := httptest.NewServer(http.HandlerFunc(webhook.handler))
	t.Cleanup(webhookSrv.Close)

	maintenanceCfg := config.MaintenanceConfig{
		Timezone: "UTC",
		DigestRefresh: config.DigestRefreshJobConfig{
			Enabled:  false,
			Schedule: "0 4 * * *",
			Targets: config.TargetsConfig{
				SwarmServices: config.TargetSelectorConfig{Enabled: true},
			},
			Concurrency: 4,
		},
		ImageScan: config.ImageScanJobConfig{
			Enabled:    false,
			Schedule:   "30 8 * * *",
			StaleAfter: time.Hour,
		},
	}

	notificationsCfg := config.NotificationsConfig{
		Channels: config.NotificationChannelsConfig{
			Webhook: config.WebhookChannelConfig{Enabled: true, URL: webhookSrv.URL},
		},
		Routes: []config.NotificationRouteConfig{{SendTo: []string{"webhook"}}},
	}

	srv := server.New(
		config.ServerConfig{Addr: ":0"},
		config.AuthConfig{},
		config.ImageConfig{},
		config.TerminalConfig{},
		maintenanceCfg,
		notificationsCfg,
		config.MetricsConfig{},
		nil,
		audit.New(queries),
		queries,
		alwaysFailRegistryClient{},
	)

	ctx := context.Background()

	// Production order (cmd/controller/main.go): notifications must be subscribed before the
	// sweep can publish anything, since the bus has no replay for a late subscriber.
	srv.StartNotifications(ctx)
	t.Cleanup(func() {
		stopCtx, stopCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer stopCancel()

		srv.StopNotifications(stopCtx)
	})

	// Triggered directly rather than waiting on StartupSweep's real delay timer; the ordering
	// under test (notifications started first) is preserved regardless.
	srv.RunStartupSweepNow(ctx)

	deadline := time.Now().Add(10 * time.Second)

	found := false
	for time.Now().Before(deadline) && !found {
		for _, call := range webhook.received() {
			if call.Event == "image_check.stale" &&
				strings.Contains(call.ResourceID, trackedImageRef) {
				found = true

				break
			}
		}

		if !found {
			time.Sleep(20 * time.Millisecond)
		}
	}

	if !found {
		t.Fatalf(
			"expected an image_check.stale webhook notification for %q, got calls: %+v",
			trackedImageRef, webhook.received(),
		)
	}
}
