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
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/leinardi/runhold/internal/api/apitest"
	"github.com/leinardi/runhold/internal/api/images"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/db/dbtest"
	"github.com/leinardi/runhold/internal/eventbus"
	"github.com/leinardi/runhold/internal/imagecheck"
	"github.com/leinardi/runhold/internal/logtest"
)

// slowSweepBudget and slowSweep are the two durations this test is about: the sweep outlasts the
// budget one diagnostic gets, which is the situation a budget started before the sweep could not
// survive. Both are large enough that an ordinary scheduling hiccup cannot reorder them.
const (
	slowSweepBudget = 250 * time.Millisecond
	slowSweep       = 700 * time.Millisecond
)

// slowSweepChecker is a Checker whose full sweep takes longer than one diagnostic's whole budget,
// the way a real sweep of a hundred images against a slow registry does. Everything else about it
// is the no-op checker the other tests use.
type slowSweepChecker struct {
	noopChecker
}

func (slowSweepChecker) Sweep(
	ctx context.Context,
) (imagecheck.Summary, imagecheck.ReleaseSummary, error) {
	select {
	case <-time.After(slowSweep):
	case <-ctx.Done():
	}

	return imagecheck.Summary{}, imagecheck.ReleaseSummary{}, nil
}

// TestCheckAll_SlowSweepStillDeliversTheDiagnostics: both end-of-scan-run diagnostics get their
// budget from the moment they start, not from the moment CheckAll did.
//
// The unmatched-host warning is the one that shows it. It is deferred, so it runs after a sweep
// that here takes nearly three times one diagnostic's whole budget; a context created before the
// sweep would have expired long before, and the operator would have gotten a line about a context
// deadline instead of the configured registry nothing uses.
//
// The staleness diagnostic runs on the far side of the same sweep, and the seeded check row is
// what makes it a real test of the same property: with a row to find, it reads the checks, reads
// the tracked images, and publishes -- three uses of a context built after the sweep, where an
// empty table would have let it return after the first read.
//
// Not parallel: it swaps the process-global logger.
func TestCheckAll_SlowSweepStillDeliversTheDiagnostics(t *testing.T) {
	capture := logtest.Install(t)

	queries := dbtest.Queries(t)
	ctx := context.Background()

	const staleRef = "nginx:latest"

	apitest.SeedService(t, queries, &db.UpsertServiceParams{
		ServiceID: "svc-slow",
		Name:      "app",
		ImageRef:  staleRef,
	})

	// A check that last succeeded long ago, so the staleness diagnostic has something to find and
	// runs all the way through rather than returning on an empty table.
	err := queries.UpsertImageCheck(ctx, &db.UpsertImageCheckParams{
		ImageRef:    staleRef,
		Platform:    "linux/amd64",
		LastCheckAt: 100,
	})
	if err != nil {
		t.Fatalf("upsert image check: %v", err)
	}

	bus := eventbus.New()
	sub := bus.Subscribe()

	t.Cleanup(sub.Unsubscribe)

	hdl := images.NewWithDiagnosticBudget(queries, slowSweepChecker{}, slowSweepBudget)
	hdl.SetScanRunDiagnostics(bus, time.Hour, []string{"ghcr.io"})

	req := httptest.NewRequestWithContext(
		ctx,
		http.MethodPost,
		"/api/images/check",
		http.NoBody,
	)

	rec := httptest.NewRecorder()
	hdl.CheckAll(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status: got %d want 200; body: %s", rec.Code, rec.Body.String())
	}

	messages := capture.Messages()

	if !containsLine(messages, "configured registry host matches no tracked image") {
		t.Errorf("the unmatched-host warning never arrived; logged %v", messages)
	}

	for _, unwanted := range []string{
		"check configured registry hosts against tracked images failed",
		"list image checks for staleness detection failed",
		"list tracked images for staleness detection failed",
	} {
		if containsLine(messages, unwanted) {
			t.Errorf("a diagnostic failed instead of running (%q): its budget was spent by the "+
				"sweep rather than started at its own moment; logged %v", unwanted, messages)
		}
	}
}

// containsLine reports whether any captured message contains want.
func containsLine(messages []string, want string) bool {
	for _, message := range messages {
		if strings.Contains(message, want) {
			return true
		}
	}

	return false
}
