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
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/leinardi/runhold/internal/audit"
	"github.com/leinardi/runhold/internal/config"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/image"
	"github.com/leinardi/runhold/internal/logger"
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
		config.InventoryConfig{CompletenessStaleAfter: time.Minute},
		config.ResourcesConfig{ReclaimCandidateAfter: time.Hour},
		notificationsCfg,
		config.MetricsConfig{},
		config.AgentsConfig{},
		config.TelemetryConfig{},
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

// orderRecorder captures the relative order in which independent parts of the startup sweep fire,
// so a test can assert on ordering directly rather than merely on presence.
type orderRecorder struct {
	mu     sync.Mutex
	events []string
}

func (or *orderRecorder) record(name string) {
	or.mu.Lock()
	defer or.mu.Unlock()

	or.events = append(or.events, name)
}

func (or *orderRecorder) recorded() []string {
	or.mu.Lock()
	defer or.mu.Unlock()

	return append([]string(nil), or.events...)
}

// orderTrackingRegistryClient records "resolve" into a shared orderRecorder on every
// ResolveDigest call, then fails it — standing in for CheckAll's own registry work completing
// (however it turns out) before the unmatched-host warning should fire.
type orderTrackingRegistryClient struct {
	order *orderRecorder
}

func (c orderTrackingRegistryClient) ResolveDigest(
	_ context.Context,
	_ image.Ref,
	_ registry.Platform,
) (registry.RemoteDigest, error) {
	c.order.record("resolve")

	return registry.RemoteDigest{}, errFakeRegistryUnreachable
}

// orderTrackingHandler is a slog.Handler that records "warn" into a shared orderRecorder whenever
// the unmatched-host warning is logged.
type orderTrackingHandler struct {
	order *orderRecorder
}

func (*orderTrackingHandler) Enabled(context.Context, slog.Level) bool { return true }

//nolint:gocritic // slog.Handler requires slog.Record by value; cannot change the signature.
func (oh *orderTrackingHandler) Handle(_ context.Context, rec slog.Record) error {
	if strings.Contains(rec.Message, "matches no tracked image") {
		oh.order.record("warn")
	}

	return nil
}

func (oh *orderTrackingHandler) WithAttrs(_ []slog.Attr) slog.Handler { return oh }
func (oh *orderTrackingHandler) WithGroup(_ string) slog.Handler      { return oh }

// TestStartupSweep_WarnsUnmatchedRegistryHost_BeforeAndAfterCheckAll locks in the frozen 1.3
// contract for the startup sweep specifically: the warning fires once at startup — before
// CheckAll's registry work, since CheckAll has no bounded startup deadline and a stalled or
// unreachable registry must not be able to suppress this config-sanity warning indefinitely —
// and again after CheckAll returns, since the startup sweep is itself a scan run and the
// contract also calls for the warning after every scan run.
func TestStartupSweep_WarnsUnmatchedRegistryHost_BeforeAndAfterCheckAll(t *testing.T) {
	order := &orderRecorder{}

	originalLogger := logger.L()

	logger.Set(slog.New(&orderTrackingHandler{order: order}))
	t.Cleanup(func() { logger.Set(originalLogger) })

	sqlDB, err := db.Open(context.Background(), ":memory:")
	require.NoError(t, err)

	t.Cleanup(func() { sqlDB.Close() })

	err = db.Migrate(context.Background(), sqlDB)
	require.NoError(t, err)

	queries := db.New(sqlDB)

	err = queries.UpsertService(context.Background(), &db.UpsertServiceParams{
		ServiceID: "svc-1",
		Name:      "app",
		Mode:      "replicated",
		ImageRef:  "ghcr.io/acme/app:latest",
	})
	require.NoError(t, err)

	srv := server.New(
		config.ServerConfig{Addr: ":0"},
		config.AuthConfig{},
		config.ImageConfig{},
		config.TerminalConfig{},
		config.MaintenanceConfig{
			Timezone:      "UTC",
			DigestRefresh: config.DigestRefreshJobConfig{Schedule: "0 4 * * *"},
			ImageScan:     config.ImageScanJobConfig{Schedule: "30 8 * * *", StaleAfter: time.Hour},
		},
		config.InventoryConfig{CompletenessStaleAfter: time.Minute},
		config.ResourcesConfig{ReclaimCandidateAfter: time.Hour},
		config.NotificationsConfig{},
		config.MetricsConfig{},
		config.AgentsConfig{},
		config.TelemetryConfig{},
		[]string{"ghrc.io"}, // registryHosts: a typo'd host that matches no tracked image
		audit.New(queries),
		queries,
		orderTrackingRegistryClient{order: order},
	)

	srv.RunStartupSweepNow(context.Background())

	events := order.recorded()

	resolveIdx, firstWarnIdx, lastWarnIdx := -1, -1, -1

	for i, ev := range events {
		switch ev {
		case "resolve":
			if resolveIdx == -1 {
				resolveIdx = i
			}
		case "warn":
			if firstWarnIdx == -1 {
				firstWarnIdx = i
			}

			lastWarnIdx = i
		}
	}

	if resolveIdx == -1 || firstWarnIdx == -1 || lastWarnIdx == -1 {
		t.Fatalf("expected both a resolve event and warn events, got: %v", events)
	}

	if firstWarnIdx == lastWarnIdx {
		t.Fatalf(
			"expected the unmatched-host warning to fire twice (before and after CheckAll), got: %v",
			events,
		)
	}

	if firstWarnIdx > resolveIdx {
		t.Errorf(
			"expected the first unmatched-host warning to fire before CheckAll's registry work, got order: %v",
			events,
		)
	}

	if lastWarnIdx < resolveIdx {
		t.Errorf(
			"expected a second unmatched-host warning to fire after CheckAll's registry work, got order: %v",
			events,
		)
	}
}

// releaseTrackingRegistryClient is a Client that also lists tags, so a test can tell whether the
// startup sweep asked the release question at all.
type releaseTrackingRegistryClient struct {
	tags     []string
	listings atomic.Int32
}

func (*releaseTrackingRegistryClient) ResolveDigest(
	_ context.Context,
	_ image.Ref,
	_ registry.Platform,
) (registry.RemoteDigest, error) {
	return registry.RemoteDigest{Digest: "sha256:aaaa"}, nil
}

func (c *releaseTrackingRegistryClient) ListTags(
	_ context.Context,
	_ image.Ref,
) ([]string, error) {
	c.listings.Add(1)

	return c.tags, nil
}

// TestStartupSweep_RunsTheReleasePass: the startup sweep is a scan run, and a scan run answers the
// release question too.
//
// It matters most on the install that never enables the scheduled scan job — the default — where
// this is the only scan run that ever happens. Without it, release detection would be a feature
// that silently never ran for most deployments.
func TestStartupSweep_RunsTheReleasePass(t *testing.T) {
	sqlDB, err := db.Open(context.Background(), ":memory:")
	require.NoError(t, err)

	t.Cleanup(func() { sqlDB.Close() })

	err = db.Migrate(context.Background(), sqlDB)
	require.NoError(t, err)

	queries := db.New(sqlDB)

	err = queries.UpsertService(context.Background(), &db.UpsertServiceParams{
		ServiceID: "svc-1",
		Name:      "app",
		Mode:      "replicated",
		ImageRef:  "ghcr.io/acme/app:1.2.3",
	})
	require.NoError(t, err)

	regClient := &releaseTrackingRegistryClient{tags: []string{"1.2.3", "1.2.4", "2.0.0"}}

	srv := server.New(
		config.ServerConfig{Addr: ":0"},
		config.AuthConfig{},
		config.ImageConfig{ReleaseCheckInterval: 6 * time.Hour},
		config.TerminalConfig{},
		config.MaintenanceConfig{
			Timezone:      "UTC",
			DigestRefresh: config.DigestRefreshJobConfig{Schedule: "0 4 * * *"},
			ImageScan:     config.ImageScanJobConfig{Schedule: "30 8 * * *"},
		},
		config.InventoryConfig{CompletenessStaleAfter: time.Minute},
		config.ResourcesConfig{ReclaimCandidateAfter: time.Hour},
		config.NotificationsConfig{},
		config.MetricsConfig{},
		config.AgentsConfig{},
		config.TelemetryConfig{},
		nil,
		audit.New(queries),
		queries,
		regClient,
	)

	srv.RunStartupSweepNow(context.Background())

	require.Positive(t, regClient.listings.Load(), "the startup sweep never listed any tags")

	row, err := queries.GetImageReleaseCheck(context.Background(), "ghcr.io/acme/app:1.2.3")
	require.NoError(t, err, "the sweep persisted no release row")
	require.Equal(t, "major-available", row.Status)
	require.Equal(t, "2.0.0", row.LatestMajor.String)
	require.Equal(t, "1.2.4", row.LatestPatch.String)
}
