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

package images_test

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/leinardi/runhold/internal/api/apitest"
	"github.com/leinardi/runhold/internal/api/images"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/db/dbtest"
	"github.com/leinardi/runhold/internal/eventbus"
	"github.com/leinardi/runhold/internal/imagecheck"
	"github.com/leinardi/runhold/internal/labels"
	"github.com/leinardi/runhold/internal/logger"
	"github.com/leinardi/runhold/internal/logtest"
)

// noopChecker satisfies the images.Checker interface with no-op behavior.
type noopChecker struct{}

func (noopChecker) Check(_ context.Context, _ *db.Service) (imagecheck.Result, error) {
	return imagecheck.Result{}, nil
}

func (noopChecker) CheckAll(_ context.Context) (imagecheck.Summary, error) {
	return imagecheck.Summary{}, nil
}

func (noopChecker) CheckByRef(_ context.Context, _ string) ([]imagecheck.Result, error) {
	return nil, nil
}

func (noopChecker) Sweep(
	_ context.Context,
) (imagecheck.Summary, imagecheck.ReleaseSummary, error) {
	return imagecheck.Summary{}, imagecheck.ReleaseSummary{}, nil
}

func (noopChecker) CheckReleasesForRefs(
	_ context.Context,
	_ []string,
	_ bool,
) ([]imagecheck.ReleaseResult, error) {
	return nil, nil
}

func (noopChecker) Defaults() labels.Defaults { return labels.Defaults{} }

// TestCheckAll_FullSweep_PublishesImageCheckStale verifies that the manual POST /api/images/check
// full-sweep branch (no ref in the request body) triggers image_check.stale publication just like
// the scheduled scan job and the startup sweep — a manually triggered scan is also "a scan run"
// per images.md §9.10.4, not a silent exception.
func TestCheckAll_FullSweep_PublishesImageCheckStale(t *testing.T) {
	t.Parallel()

	queries := dbtest.Queries(t)
	ctx := context.Background()

	const trackedRef = "ghcr.io/acme/app:latest"

	apitest.SeedService(t, queries, &db.UpsertServiceParams{
		ServiceID: "svc-1",
		Name:      "app",
		ImageRef:  trackedRef,
	})

	// Pre-populate a stale row (never succeeded) — noopChecker's CheckAll is a no-op, so this row
	// is what PublishStaleImageChecks must find and report; the test only needs CheckAll to
	// *return* as if a scan happened, not to actually perform registry I/O.
	err := queries.UpsertImageCheck(ctx, &db.UpsertImageCheckParams{
		ImageRef:    trackedRef,
		Platform:    "linux/amd64",
		LastCheckAt: 100,
	})
	if err != nil {
		t.Fatalf("upsert image check: %v", err)
	}

	bus := eventbus.New()
	sub := bus.Subscribe()

	t.Cleanup(sub.Unsubscribe)

	hdl := images.New(queries, noopChecker{})
	hdl.SetScanRunDiagnostics(bus, time.Hour, nil)

	req := httptest.NewRequestWithContext(ctx, http.MethodPost, "/api/images/check", http.NoBody)
	rec := httptest.NewRecorder()
	hdl.CheckAll(rec, req)

	apitest.RequireStatus(t, rec, http.StatusOK)

	deadline := time.Now().Add(2 * time.Second)

	for time.Now().Before(deadline) {
		select {
		case evt := <-sub.C():
			if evt.Type == eventbus.EventImageCheckStale {
				return
			}
		case <-time.After(50 * time.Millisecond):
		}
	}

	t.Fatal("expected an image_check.stale event from the full-sweep CheckAll branch, none arrived")
}

// errFailingCheckAll is returned unconditionally by failingChecker.CheckAll.
var errFailingCheckAll = errors.New("registry infrastructure failure")

// failingChecker's CheckAll always fails, letting a test exercise CheckAll's error branch without
// depending on any specific reason a real sweep could fail.
type failingChecker struct{ noopChecker }

func (failingChecker) CheckAll(_ context.Context) (imagecheck.Summary, error) {
	return imagecheck.Summary{}, errFailingCheckAll
}

// Sweep fails the same way: the endpoint calls it rather than CheckAll, and the digest half of a
// sweep is what its error is about.
func (failingChecker) Sweep(
	_ context.Context,
) (imagecheck.Summary, imagecheck.ReleaseSummary, error) {
	return imagecheck.Summary{}, imagecheck.ReleaseSummary{}, errFailingCheckAll
}

// TestCheckAll_FullSweep_WarnsUnmatchedRegistryHost locks in that the manual full-sweep branch of
// POST /api/images/check also runs the unmatched-registry-host check (images.md §9.10.1), not only
// image_check.stale — a manually triggered scan is "a scan run" for both end-of-scan-run
// diagnostics, not a silent exception for either one.
func TestCheckAll_FullSweep_WarnsUnmatchedRegistryHost(t *testing.T) {
	// Not t.Parallel(): logtest.Install mutates the process-wide logger.
	capture := logtest.Install(t)

	queries := dbtest.Queries(t)
	ctx := context.Background()

	apitest.SeedService(t, queries, &db.UpsertServiceParams{
		ServiceID: "svc-1",
		Name:      "app",
		ImageRef:  "nginx:latest",
	})

	hdl := images.New(queries, noopChecker{})
	hdl.SetScanRunDiagnostics(eventbus.New(), time.Hour, []string{"ghrc.io"})

	req := httptest.NewRequestWithContext(ctx, http.MethodPost, "/api/images/check", http.NoBody)
	rec := httptest.NewRecorder()
	hdl.CheckAll(rec, req)

	apitest.RequireStatus(t, rec, http.StatusOK)

	found := false

	for _, msg := range capture.Messages() {
		if strings.Contains(msg, "matches no tracked image") {
			found = true
		}
	}

	if !found {
		t.Errorf(
			"expected an unmatched-registry-host warning from the full-sweep CheckAll branch, got: %v",
			capture.Messages(),
		)
	}
}

// TestCheckAll_FullSweep_WarnsUnmatchedRegistryHost_EvenWhenCheckAllFails locks in that a failed
// full sweep (a registry/infrastructure error from Engine.CheckAll) still runs the unmatched-
// registry-host check — it does not depend on anything CheckAll itself produced, so a registry
// failure must not also suppress this unrelated, local diagnostic.
func TestCheckAll_FullSweep_WarnsUnmatchedRegistryHost_EvenWhenCheckAllFails(t *testing.T) {
	// Not t.Parallel(): logtest.Install mutates the process-wide logger.
	capture := logtest.Install(t)

	queries := dbtest.Queries(t)
	ctx := context.Background()

	apitest.SeedService(t, queries, &db.UpsertServiceParams{
		ServiceID: "svc-1",
		Name:      "app",
		ImageRef:  "nginx:latest",
	})

	hdl := images.New(queries, failingChecker{})
	hdl.SetScanRunDiagnostics(eventbus.New(), time.Hour, []string{"ghrc.io"})

	req := httptest.NewRequestWithContext(ctx, http.MethodPost, "/api/images/check", http.NoBody)
	rec := httptest.NewRecorder()
	hdl.CheckAll(rec, req)

	apitest.RequireStatus(t, rec, http.StatusInternalServerError)

	found := false

	for _, msg := range capture.Messages() {
		if strings.Contains(msg, "matches no tracked image") {
			found = true
		}
	}

	if !found {
		t.Errorf(
			"expected the unmatched-registry-host warning even though CheckAll failed, got: %v",
			capture.Messages(),
		)
	}
}

// orderRecorder captures the relative order in which independent parts of a request fire, so a
// test can assert on ordering directly rather than merely on presence.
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

// orderTrackingChecker records "checkall" into a shared orderRecorder on every CheckAll call.
type orderTrackingChecker struct {
	noopChecker

	order *orderRecorder
}

func (c orderTrackingChecker) Sweep(
	ctx context.Context,
) (imagecheck.Summary, imagecheck.ReleaseSummary, error) {
	sum, err := c.CheckAll(ctx)

	return sum, imagecheck.ReleaseSummary{}, err
}

func (c orderTrackingChecker) CheckAll(ctx context.Context) (imagecheck.Summary, error) {
	c.order.record("checkall")

	return c.noopChecker.CheckAll(ctx)
}

// orderTrackingHandler is a slog.Handler that records "warn" into a shared orderRecorder whenever
// the unmatched-host warning is logged, alongside whatever else logtest.Capture already does.
type orderTrackingHandler struct {
	*logtest.Capture

	order *orderRecorder
}

//nolint:gocritic,wrapcheck // slog.Handler signature; the capture's error passes through
func (oh *orderTrackingHandler) Handle(ctx context.Context, rec slog.Record) error {
	if strings.Contains(rec.Message, "matches no tracked image") {
		oh.order.record("warn")
	}

	return oh.Capture.Handle(ctx, rec)
}

// TestCheckAll_FullSweep_WarnsUnmatchedRegistryHost_AfterCheckAll locks in that the unmatched-
// registry-host warning fires strictly after CheckAll returns, not before it — "a scan run" per
// images.md §9.10.1 means this attempt's actual outcome, not a snapshot taken before it started.
func TestCheckAll_FullSweep_WarnsUnmatchedRegistryHost_AfterCheckAll(t *testing.T) {
	order := &orderRecorder{}
	capture := logtest.Install(t)
	logger.Set(slog.New(&orderTrackingHandler{Capture: capture, order: order}))

	queries := dbtest.Queries(t)
	ctx := context.Background()

	apitest.SeedService(t, queries, &db.UpsertServiceParams{
		ServiceID: "svc-1",
		Name:      "app",
		ImageRef:  "nginx:latest",
	})

	hdl := images.New(queries, orderTrackingChecker{order: order})
	hdl.SetScanRunDiagnostics(eventbus.New(), time.Hour, []string{"ghrc.io"})

	req := httptest.NewRequestWithContext(ctx, http.MethodPost, "/api/images/check", http.NoBody)
	rec := httptest.NewRecorder()
	hdl.CheckAll(rec, req)

	events := order.recorded()

	checkAllIdx, warnIdx := -1, -1

	for i, ev := range events {
		switch ev {
		case "checkall":
			if checkAllIdx == -1 {
				checkAllIdx = i
			}
		case "warn":
			if warnIdx == -1 {
				warnIdx = i
			}
		}
	}

	if checkAllIdx == -1 || warnIdx == -1 {
		t.Fatalf("expected both a checkall event and a warn event, got: %v", events)
	}

	if warnIdx < checkAllIdx {
		t.Errorf(
			"expected the unmatched-host warning to fire after CheckAll returns, got order: %v",
			events,
		)
	}
}

// TestRefreshHistoryFailed_ComposeTargetOmitsServiceID is the phase's central promise, on the one
// path that can serve a Compose run today.
//
// A Compose workload has no service ID. Emitting `targetId` under `serviceId` would hand a client
// a value it would then resolve as a Swarm service and find nothing, so the field is absent and the
// generic identity carries the target instead.
func TestRefreshHistoryFailed_ComposeTargetOmitsServiceID(t *testing.T) {
	t.Parallel()

	queries := dbtest.Queries(t)
	ctx := context.Background()

	err := queries.InsertImageUpdateRun(ctx, &db.InsertImageUpdateRunParams{
		ID:         "run-compose",
		TargetType: "compose_service",
		TargetID:   "cmp_media_web",
		TargetName: sql.NullString{String: "media/web", Valid: true},
		ImageRef:   "registry.example/web:1",
		Outcome:    "timeout",
		Actor:      "scheduler",
		StartedAt:  time.Now().UTC().Unix(),
	})
	if err != nil {
		t.Fatalf("insert compose run: %v", err)
	}

	err = queries.InsertImageUpdateRun(ctx, &db.InsertImageUpdateRunParams{
		ID:         "run-service",
		TargetType: "service",
		TargetID:   "svc-1",
		TargetName: sql.NullString{String: "api", Valid: true},
		ImageRef:   "registry.example/api:1",
		Outcome:    "failed",
		Actor:      "scheduler",
		StartedAt:  time.Now().UTC().Unix(),
	})
	if err != nil {
		t.Fatalf("insert service run: %v", err)
	}

	hdl := images.New(queries, noopChecker{})

	req := httptest.NewRequestWithContext(
		ctx, http.MethodGet, "/api/images/refresh-history/failed", http.NoBody)
	rec := httptest.NewRecorder()

	hdl.RefreshHistoryFailed(rec, req)

	resp := apitest.Decode[struct {
		Items []struct {
			ID         string  `json:"id"`
			TargetType string  `json:"targetType"`
			TargetID   string  `json:"targetId"`
			TargetName *string `json:"targetName"`
			ServiceID  *string `json:"serviceId"`
		} `json:"items"`
	}](t, rec)

	byID := map[string]int{}
	for idx := range resp.Items {
		byID[resp.Items[idx].ID] = idx
	}

	compose, ok := byID["run-compose"]
	if !ok {
		t.Fatalf("the Compose run is missing from the feed: %+v", resp.Items)
	}

	item := resp.Items[compose]

	if item.TargetType != "compose_service" || item.TargetID != "cmp_media_web" {
		t.Errorf("target = %q/%q, want the Compose workload", item.TargetType, item.TargetID)
	}

	if item.ServiceID != nil {
		t.Errorf("serviceId = %q, want it absent: a Compose workload has none", *item.ServiceID)
	}

	if item.TargetName == nil || *item.TargetName != "media/web" {
		t.Errorf("targetName = %v, want the workload's name", item.TargetName)
	}

	// The Swarm row alongside it still carries the field every existing client reads.
	service, ok := byID["run-service"]
	if !ok {
		t.Fatalf("the Swarm run is missing from the feed: %+v", resp.Items)
	}

	if resp.Items[service].ServiceID == nil || *resp.Items[service].ServiceID != "svc-1" {
		t.Errorf("serviceId = %v, want the Swarm service's own ID", resp.Items[service].ServiceID)
	}
}
