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

package server

import (
	"context"
	"fmt"
	"time"

	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/notify"
)

// releaseWatermarkWriteTimeout bounds the watermark write.
//
// It runs on its own deadline rather than the notifier's event context because the two answer to
// different things: the event context ends when the notifier stops, and this write is the record
// of a notification that has already gone out. Losing it costs a duplicate next pass, so a short,
// independent budget is the right trade — long enough for a local SQLite write, short enough that
// a wedged database cannot hold the consume loop.
const releaseWatermarkWriteTimeout = 5 * time.Second

// releaseWatermarkRecorder adapts db.Queries to notify.ReleaseWatermarkRecorder, keeping the
// notification engine DB-free: notify owns what a delivery means, the controller owns where it is
// written.
type releaseWatermarkRecorder struct {
	queries *db.Queries
}

// MarkReleaseNotified advances the delivery watermark for one image reference and kind.
//
// It is the only writer of those two columns. Detection rewrites everything else on the row every
// pass and never touches these, which is what makes "found" and "told somebody" separable facts.
func (r releaseWatermarkRecorder) MarkReleaseNotified(
	ctx context.Context,
	imageRef, kind, version string,
) error {
	// Deliberately detached from the caller's context: this records a notification that has
	// already been delivered, so a notifier shutting down mid-write must not turn a delivered
	// release into one that looks unsent forever.
	writeCtx, cancel := context.WithTimeout(
		context.WithoutCancel(ctx),
		releaseWatermarkWriteTimeout,
	)
	defer cancel()

	err := r.queries.MarkImageReleaseNotified(writeCtx, imageRef, kind, version)
	if err != nil {
		return fmt.Errorf("mark release notified: %w", err)
	}

	return nil
}

// compile-time check that the adapter satisfies the seam it is written for.
var _ notify.ReleaseWatermarkRecorder = releaseWatermarkRecorder{}
