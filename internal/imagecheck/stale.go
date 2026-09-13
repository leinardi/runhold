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
	"fmt"
	"log/slog"
	"time"

	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/eventbus"
	"github.com/leinardi/runhold/internal/image"
	"github.com/leinardi/runhold/internal/imagecheck/checkmodel"
	"github.com/leinardi/runhold/internal/labels"
	"github.com/leinardi/runhold/internal/logger"
)

// StaleChecksLister is the narrow persistence surface PublishStaleImageChecks needs.
type StaleChecksLister interface {
	ListImageChecks(ctx context.Context) ([]db.ImageCheck, error)
	ListServices(ctx context.Context) ([]db.Service, error)
	ListContainers(ctx context.Context) ([]db.Container, error)
}

// StaleImage identifies one image_checks row currently stale — (ImageRef, Platform) is the
// image_checks primary key. LastSuccessAt is RFC3339-formatted, or "" if the row has never had a
// successful check.
type StaleImage struct {
	ImageRef      string `json:"imageRef"`
	Platform      string `json:"platform"`
	LastSuccessAt string `json:"lastSuccessAt,omitempty"`
}

// maxStaleImagesPerEvent bounds how many StaleImage entries one eventbus.EventImageCheckStale
// event carries. Every bus subscriber receives and must process the whole payload — not just the
// notifier, but also the unfiltered browser event stream (internal/api/stream), which JSON-encodes
// and forwards every event verbatim to every connected browser. An unbounded batch would mean an
// unbounded per-event JSON payload sent to browsers, and unbounded synchronous work inside the
// notifier's single-threaded consume loop (one external-channel send per row) before it can process
// its next bus event at all. Chunking at a fixed size bounds both, independent of how large the
// tracked image set grows.
const maxStaleImagesPerEvent = 100

// publishStaleImagesDeadline bounds the whole chunked-publish loop below, so a wedged or
// permanently-lagging notifier cannot block the scan run that calls PublishStaleImageChecks (its
// deferred caller in the maintenance Runner) forever. Comfortably longer than the notifier could
// plausibly take to drain a burst of chunks under ordinary load, without being so long that a truly
// stuck consumer holds this up for the whole scan run's shutdown path.
const publishStaleImagesDeadline = 10 * time.Second

// perSubscriberPublishTimeout is PublishBlocking's independent per-subscriber budget: it bounds
// how long any single subscriber (the notifier, the browser event stream, or any future one) can
// delay delivery to the next subscriber in line, so one slow consumer cannot exhaust
// publishStaleImagesDeadline before later subscribers ever get a chance.
const perSubscriberPublishTimeout = 2 * time.Second

// PublishStaleImageChecks evaluates every tracked image_checks row against staleAfter and, if any
// are currently stale, publishes one or more eventbus.EventImageCheckStale events carrying them,
// each bounded to maxStaleImagesPerEvent entries (images.md §9.10.4). It is evaluated once at the
// end of each scan run — there is no separate timer.
//
// The stale set is chunked into a bounded number of entries per event, not published one event per
// row: the bus's per-subscriber channel is a small, lossy buffer (eventbus.subChanSize) that
// silently drops an event it has no room for, and PublishStaleImageChecks runs in a tight loop with
// nothing pacing it against the notifier's synchronous per-notification delivery — a scan whose
// stale set exceeds that buffer would otherwise lose notifications for the overflow with no signal
// that it happened. Each event still consumes exactly one buffer slot regardless of how many rows
// it carries, up to the cap.
//
// staleAfter <= 0 (maintenance.image_scan.stale_after: 0) disables the check entirely. A row with
// no successful check yet (last_success_at IS NULL) is immediately stale, since the absence of any
// success is itself the failure condition this event exists to surface — there is no grace period
// for a check that has never succeeded. Staleness is re-evaluated fresh on every call: there is no
// "recovered" event, since a row's staleness simply stops being reported once last_success_at
// advances past the threshold on a later successful check. Repeat firings for a persistently
// failing row are left to the notifier's standard dedup window rather than suppressed here.
//
// image_checks rows are never deleted when the service or container that produced them is removed
// (DeleteStaleImageChecks exists but nothing currently calls it — reconciliation only replaces a
// resolved reference's platform set as long as at least one service still resolves to it, per
// Engine.reconcilePlatforms). An orphaned row would otherwise generate a recurring image_check.stale
// notification for an image the Resources page no longer shows at all. Every check row is therefore
// filtered against trackedImageRefs — the exact set of keys a check would currently persist under
// — before it is evaluated for staleness. Unlike WarnUnmatchedRegistryHosts (which tracks both a
// service's raw and resolved reference, since either is a genuine match for its purpose),
// trackedImageRefs tracks only the resolved reference: image_checks is keyed by resolved reference
// alone, so a stale row under an old, no-longer-written raw-ref key must not be kept "tracked"
// forever just because the raw reference still exists on the service.
func PublishStaleImageChecks(
	ctx context.Context,
	queries StaleChecksLister,
	bus *eventbus.Bus,
	staleAfter time.Duration,
) {
	if staleAfter <= 0 || bus == nil {
		return
	}

	checks, err := queries.ListImageChecks(ctx)
	if err != nil {
		logger.L().Warn("list image checks for staleness detection failed",
			slog.String("err", err.Error()))

		return
	}

	if len(checks) == 0 {
		return
	}

	tracked, err := trackedImageRefs(ctx, queries)
	if err != nil {
		logger.L().Warn("list tracked images for staleness detection failed",
			slog.String("err", err.Error()))

		return
	}

	now := time.Now().UTC()

	var staleImages []StaleImage

	for idx := range checks {
		check := &checks[idx]

		if _, ok := tracked[check.ImageRef]; !ok {
			continue
		}

		lastSuccessAt := ""
		stale := !check.LastSuccessAt.Valid

		if check.LastSuccessAt.Valid {
			successTime := time.Unix(check.LastSuccessAt.Int64, 0).UTC()
			lastSuccessAt = successTime.Format(time.RFC3339)
			stale = now.Sub(successTime) >= staleAfter
		}

		if !stale {
			continue
		}

		staleImages = append(staleImages, StaleImage{
			ImageRef:      check.ImageRef,
			Platform:      check.Platform,
			LastSuccessAt: lastSuccessAt,
		})
	}

	if len(staleImages) == 0 {
		return
	}

	// PublishBlocking, not Publish: chunking bounds each event's size, but a plain Publish still
	// drops a chunk outright the instant any one subscriber's buffer is momentarily full — which a
	// tight publish loop across many chunks, or an unrelated burst of other bus traffic arriving
	// at the same time, can trigger well before the stale set is anywhere near large. Blocking
	// (bounded by publishDeadline below) waits for buffer space instead of discarding a
	// notification that must not go missing.
	publishCtx, cancel := context.WithTimeout(ctx, publishStaleImagesDeadline)
	defer cancel()

	for start := 0; start < len(staleImages); start += maxStaleImagesPerEvent {
		end := min(start+maxStaleImagesPerEvent, len(staleImages))

		delivered := bus.PublishBlocking(publishCtx, eventbus.Event{
			Type:    eventbus.EventImageCheckStale,
			Payload: staleImages[start:end],
		}, perSubscriberPublishTimeout)
		if !delivered {
			logger.L().Warn("image_check.stale event may not have reached every subscriber",
				slog.Int("chunkStart", start), slog.Int("chunkEnd", end))
		}
	}
}

// trackedImageRefs returns the exact set of image_checks keys a check would currently persist
// under: each service's DetermineResolveRef-resolved reference (never its raw ImageRef — a
// runhold.declared-image label or DeclaredImageRef override changes what persistCheck actually
// writes, and only the resolved key is ever written to again once one is in effect), plus every
// container's raw ImageRef (containers carry no such override, so their raw ref is the effective
// key).
func trackedImageRefs(ctx context.Context, queries StaleChecksLister) (map[string]struct{}, error) {
	svcs, err := queries.ListServices(ctx)
	if err != nil {
		return nil, fmt.Errorf("list services: %w", err)
	}

	containers, err := queries.ListContainers(ctx)
	if err != nil {
		return nil, fmt.Errorf("list containers: %w", err)
	}

	tracked := make(map[string]struct{}, len(svcs)+len(containers))

	for idx := range svcs {
		ref, parseErr := image.Parse(svcs[idx].ImageRef)
		if parseErr != nil {
			continue
		}

		// Only the resolved reference, never the raw ImageRef too: persistCheck always writes
		// under DetermineResolveRef's output, which equals the raw ImageRef when unoverridden but
		// diverges the moment a runhold.declared-image label or DeclaredImageRef points elsewhere.
		// Tracking the raw ref as well would keep an old, now-orphaned row under the pre-override
		// key "tracked" forever — nothing ever writes it again, so it would never get filtered out
		// as stale-and-orphaned, producing a permanent false image_check.stale notification.
		policy := labels.Read(labels.DecodeNullJSONStrict(svcs[idx].Labels), labels.Defaults{})
		_, resolvedRefStr := checkmodel.DetermineResolveRef(&svcs[idx], &policy, ref)

		tracked[resolvedRefStr] = struct{}{}
	}

	for idx := range containers {
		tracked[containers[idx].ImageRef] = struct{}{}
	}

	return tracked, nil
}
