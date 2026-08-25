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

package imagecheck

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/eventbus"
)

var errListImageChecksStub = errors.New("db unavailable")

type listImageChecksStub struct {
	checks     []db.ImageCheck
	err        error
	svcs       []db.Service
	containers []db.Container
}

func (st *listImageChecksStub) ListImageChecks(_ context.Context) ([]db.ImageCheck, error) {
	return st.checks, st.err
}

func (st *listImageChecksStub) ListServices(_ context.Context) ([]db.Service, error) {
	return st.svcs, nil
}

func (st *listImageChecksStub) ListContainers(_ context.Context) ([]db.Container, error) {
	return st.containers, nil
}

// trackingStub builds a listImageChecksStub whose ListServices always reports a service tracking
// imageRef, so image_checks rows under that reference are not filtered out as orphaned.
func trackingStub(imageRef string, checks []db.ImageCheck) *listImageChecksStub {
	return &listImageChecksStub{
		checks: checks,
		svcs:   []db.Service{{ServiceID: "svc-1", ImageRef: imageRef}},
	}
}

func staleImageCheckEvents(t *testing.T, bus *eventbus.Bus) <-chan eventbus.Event {
	t.Helper()

	sub := bus.Subscribe()
	t.Cleanup(sub.Unsubscribe)

	return sub.C()
}

func TestPublishStaleImageChecks_NullLastSuccessAtIsStale(t *testing.T) {
	t.Parallel()

	bus := eventbus.New()
	events := staleImageCheckEvents(t, bus)

	queries := trackingStub("nginx:latest", []db.ImageCheck{
		{ImageRef: "nginx:latest", Platform: "linux/amd64", LastCheckAt: time.Now().Unix()},
	})

	PublishStaleImageChecks(context.Background(), queries, bus, time.Hour)

	select {
	case evt := <-events:
		if evt.Type != eventbus.EventImageCheckStale {
			t.Fatalf("event type = %q, want %q", evt.Type, eventbus.EventImageCheckStale)
		}

		payload, ok := evt.Payload.([]StaleImage)
		if !ok {
			t.Fatalf("payload type = %T, want []StaleImage", evt.Payload)
		}

		if len(payload) != 1 || payload[0].ImageRef != "nginx:latest" ||
			payload[0].Platform != "linux/amd64" {
			t.Errorf(
				"payload = %+v, want one entry imageRef=nginx:latest platform=linux/amd64",
				payload,
			)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for image_check.stale event")
	}
}

func TestPublishStaleImageChecks_RecentSuccessNotStale(t *testing.T) {
	t.Parallel()

	bus := eventbus.New()
	events := staleImageCheckEvents(t, bus)

	queries := trackingStub("nginx:latest", []db.ImageCheck{
		{
			ImageRef:      "nginx:latest",
			Platform:      "linux/amd64",
			LastCheckAt:   time.Now().Unix(),
			LastSuccessAt: sql.NullInt64{Int64: time.Now().Add(-time.Minute).Unix(), Valid: true},
		},
	})

	PublishStaleImageChecks(context.Background(), queries, bus, time.Hour)

	select {
	case evt := <-events:
		t.Fatalf("expected no stale event for a recent success, got %+v", evt)
	case <-time.After(50 * time.Millisecond):
	}
}

func TestPublishStaleImageChecks_OldSuccessIsStale(t *testing.T) {
	t.Parallel()

	bus := eventbus.New()
	events := staleImageCheckEvents(t, bus)

	oldSuccess := time.Now().Add(-2 * time.Hour).Unix()

	queries := trackingStub("ghcr.io/acme/app:latest", []db.ImageCheck{
		{
			ImageRef:      "ghcr.io/acme/app:latest",
			Platform:      "linux/arm64",
			LastCheckAt:   time.Now().Unix(),
			LastSuccessAt: sql.NullInt64{Int64: oldSuccess, Valid: true},
		},
	})

	PublishStaleImageChecks(context.Background(), queries, bus, time.Hour)

	select {
	case evt := <-events:
		payload, ok := evt.Payload.([]StaleImage)
		if !ok {
			t.Fatalf("payload type = %T, want []StaleImage", evt.Payload)
		}

		if len(payload) != 1 || payload[0].LastSuccessAt == "" {
			t.Errorf(
				"expected one entry with LastSuccessAt set for a once-successful, now-stale row, got %+v",
				payload,
			)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for image_check.stale event")
	}
}

// TestPublishStaleImageChecks_OrphanedRowNeverTrackedIsSkipped locks in that a stale image_checks
// row for a service/container no longer tracked in inventory (deleted since the row was written —
// nothing currently deletes image_checks rows on removal) never produces a notification. Without
// this filter, a removed workload would generate a recurring image_check.stale alert forever for
// an image the Resources page no longer lists at all.
func TestPublishStaleImageChecks_OrphanedRowNeverTrackedIsSkipped(t *testing.T) {
	t.Parallel()

	bus := eventbus.New()
	events := staleImageCheckEvents(t, bus)

	// No service or container tracks this image_ref: the row is orphaned.
	queries := &listImageChecksStub{checks: []db.ImageCheck{
		{
			ImageRef:    "ghcr.io/acme/removed-app:latest",
			Platform:    "linux/amd64",
			LastCheckAt: time.Now().Unix(),
		},
	}}

	PublishStaleImageChecks(context.Background(), queries, bus, time.Hour)

	select {
	case evt := <-events:
		t.Fatalf(
			"expected no stale event for an orphaned, untracked image_checks row, got %+v",
			evt,
		)
	case <-time.After(50 * time.Millisecond):
	}
}

// TestPublishStaleImageChecks_TrackedByContainerNotSkipped locks in that a row tracked only by a
// standalone/Compose container (no Swarm service) is still evaluated, not filtered out as
// orphaned.
func TestPublishStaleImageChecks_TrackedByContainerNotSkipped(t *testing.T) {
	t.Parallel()

	bus := eventbus.New()
	events := staleImageCheckEvents(t, bus)

	queries := &listImageChecksStub{
		checks: []db.ImageCheck{
			{
				ImageRef:    "ghcr.io/acme/app:latest",
				Platform:    "linux/amd64",
				LastCheckAt: time.Now().Unix(),
			},
		},
		containers: []db.Container{
			{ContainerID: "c1", ImageRef: "ghcr.io/acme/app:latest"},
		},
	}

	PublishStaleImageChecks(context.Background(), queries, bus, time.Hour)

	select {
	case evt := <-events:
		payload, ok := evt.Payload.([]StaleImage)
		if !ok || len(payload) != 1 {
			t.Fatalf("payload = %+v (ok=%v), want one StaleImage entry", evt.Payload, ok)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for image_check.stale event")
	}
}

// TestPublishStaleImageChecks_TrackedByDeclaredImageOverrideNotSkipped locks in that a row keyed
// by a runhold.declared-image-resolved reference (not the service's raw ImageRef) is still
// recognized as tracked, matching persistCheck's own resolved-ref keying.
func TestPublishStaleImageChecks_TrackedByDeclaredImageOverrideNotSkipped(t *testing.T) {
	t.Parallel()

	bus := eventbus.New()
	events := staleImageCheckEvents(t, bus)

	queries := &listImageChecksStub{
		checks: []db.ImageCheck{
			{
				ImageRef:    "ghcr.io/acme/app:latest",
				Platform:    "linux/amd64",
				LastCheckAt: time.Now().Unix(),
			},
		},
		svcs: []db.Service{
			{
				ServiceID: "svc-1",
				ImageRef:  "nginx:latest",
				Labels: sql.NullString{
					Valid:  true,
					String: `{"runhold.declared-image":"ghcr.io/acme/app:latest"}`,
				},
			},
		},
	}

	PublishStaleImageChecks(context.Background(), queries, bus, time.Hour)

	select {
	case evt := <-events:
		payload, ok := evt.Payload.([]StaleImage)
		if !ok || len(payload) != 1 {
			t.Fatalf("payload = %+v (ok=%v), want one StaleImage entry", evt.Payload, ok)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for image_check.stale event")
	}
}

// TestPublishStaleImageChecks_OldRawRefRowSkippedAfterOverrideAdded locks in that adding a
// runhold.declared-image override retires the old, pre-override image_checks row: the service now
// only ever resolves to (and persistCheck only ever writes) the override's reference, so a stale
// row still sitting under the old raw ImageRef key must be treated as orphaned, not "tracked
// forever" just because the raw ImageRef string still exists on the service.
func TestPublishStaleImageChecks_OldRawRefRowSkippedAfterOverrideAdded(t *testing.T) {
	t.Parallel()

	bus := eventbus.New()
	events := staleImageCheckEvents(t, bus)

	queries := &listImageChecksStub{
		// A stale row left over from before the override was added — never written again once
		// the override is in effect, since persistCheck now only writes under the resolved key.
		checks: []db.ImageCheck{
			{ImageRef: "nginx:latest", Platform: "linux/amd64", LastCheckAt: time.Now().Unix()},
		},
		svcs: []db.Service{
			{
				ServiceID: "svc-1",
				ImageRef:  "nginx:latest", // raw ImageRef unchanged
				Labels: sql.NullString{
					Valid:  true,
					String: `{"runhold.declared-image":"ghcr.io/acme/app:latest"}`,
				},
			},
		},
	}

	PublishStaleImageChecks(context.Background(), queries, bus, time.Hour)

	select {
	case evt := <-events:
		t.Fatalf(
			"expected no stale event for the old raw-ref row once an override retires it, got %+v",
			evt,
		)
	case <-time.After(50 * time.Millisecond):
	}
}

// TestPublishStaleImageChecks_SmallSetBatchesIntoOneEvent locks in that a stale set within the
// per-event cap still publishes as a single event carrying all of it, not one bus publish per row.
func TestPublishStaleImageChecks_SmallSetBatchesIntoOneEvent(t *testing.T) {
	t.Parallel()

	bus := eventbus.New()
	events := staleImageCheckEvents(t, bus)

	const rowCount = 10

	checks := make([]db.ImageCheck, rowCount)
	for i := range checks {
		checks[i] = db.ImageCheck{
			ImageRef:    "nginx:latest",
			Platform:    fmt.Sprintf("linux/plat%d", i),
			LastCheckAt: time.Now().Unix(),
		}
	}

	queries := trackingStub("nginx:latest", checks)

	PublishStaleImageChecks(context.Background(), queries, bus, time.Hour)

	select {
	case evt := <-events:
		payload, ok := evt.Payload.([]StaleImage)
		if !ok {
			t.Fatalf("payload type = %T, want []StaleImage", evt.Payload)
		}

		if len(payload) != rowCount {
			t.Errorf("payload has %d entries, want %d", len(payload), rowCount)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for the batched image_check.stale event")
	}

	// A second event must never arrive: everything was carried in the first one.
	select {
	case evt := <-events:
		t.Fatalf("expected exactly one batched event, got a second: %+v", evt)
	case <-time.After(50 * time.Millisecond):
	}
}

// TestPublishStaleImageChecks_LargeSetChunksAcrossBoundedEvents locks in that a stale set larger
// than the per-event cap is split across multiple events, each individually bounded — never one
// unbounded event carrying the whole set. An unbounded event would mean an unbounded JSON payload
// forwarded verbatim to every connected browser on the unfiltered event stream, and unbounded
// synchronous per-row work inside the notifier's single-threaded consume loop.
func TestPublishStaleImageChecks_LargeSetChunksAcrossBoundedEvents(t *testing.T) {
	t.Parallel()

	bus := eventbus.New()
	events := staleImageCheckEvents(t, bus)

	const rowCount = 250 // 2.5x the cap: exercises a partial final chunk

	checks := make([]db.ImageCheck, rowCount)
	for i := range checks {
		checks[i] = db.ImageCheck{
			ImageRef:    "nginx:latest",
			Platform:    fmt.Sprintf("linux/plat%d", i),
			LastCheckAt: time.Now().Unix(),
		}
	}

	queries := trackingStub("nginx:latest", checks)

	PublishStaleImageChecks(context.Background(), queries, bus, time.Hour)

	var (
		totalEntries int
		chunkCount   int
	)

	deadline := time.Now().Add(time.Second)

	for time.Now().Before(deadline) && totalEntries < rowCount {
		select {
		case evt := <-events:
			payload, ok := evt.Payload.([]StaleImage)
			if !ok {
				t.Fatalf("payload type = %T, want []StaleImage", evt.Payload)
			}

			if len(payload) == 0 || len(payload) > 100 {
				t.Fatalf("chunk has %d entries, want 1..100 (bounded)", len(payload))
			}

			totalEntries += len(payload)
			chunkCount++
		case <-time.After(50 * time.Millisecond):
		}
	}

	if totalEntries != rowCount {
		t.Fatalf(
			"received %d total entries across %d events, want %d",
			totalEntries,
			chunkCount,
			rowCount,
		)
	}

	if chunkCount < 2 {
		t.Errorf(
			"expected the %d-row set to span multiple bounded events, got %d",
			rowCount,
			chunkCount,
		)
	}
}

func TestPublishStaleImageChecks_ZeroStaleAfterDisables(t *testing.T) {
	t.Parallel()

	bus := eventbus.New()
	events := staleImageCheckEvents(t, bus)

	queries := trackingStub("nginx:latest", []db.ImageCheck{
		{ImageRef: "nginx:latest", Platform: "linux/amd64", LastCheckAt: time.Now().Unix()},
	})

	PublishStaleImageChecks(context.Background(), queries, bus, 0)

	select {
	case evt := <-events:
		t.Fatalf("expected stale_after: 0 to disable the check entirely, got %+v", evt)
	case <-time.After(50 * time.Millisecond):
	}
}

func TestPublishStaleImageChecks_NilBusNoop(t *testing.T) {
	t.Parallel()

	queries := trackingStub("nginx:latest", []db.ImageCheck{
		{ImageRef: "nginx:latest", Platform: "linux/amd64", LastCheckAt: time.Now().Unix()},
	})

	// Must not panic with a nil bus.
	PublishStaleImageChecks(context.Background(), queries, nil, time.Hour)
}

func TestPublishStaleImageChecks_ListImageChecksErrorIsNonFatal(t *testing.T) {
	t.Parallel()

	bus := eventbus.New()
	events := staleImageCheckEvents(t, bus)

	queries := &listImageChecksStub{err: errListImageChecksStub}

	// Must not panic; must not publish anything.
	PublishStaleImageChecks(context.Background(), queries, bus, time.Hour)

	select {
	case evt := <-events:
		t.Fatalf("expected no event when ListImageChecks errors, got %+v", evt)
	case <-time.After(50 * time.Millisecond):
	}
}
