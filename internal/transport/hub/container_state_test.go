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

package hub_test

import (
	"context"
	"testing"
	"time"

	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/transport/wire"
)

// TestContainerState_UnreadableInspectPreservesStoredState is the guard on the one column whose
// meaning depends on its own previous value.
//
// A container's health verdict and restart counter come from a per-container inspect that can fail
// on its own, and both have a zero value that is also a real reading. A snapshot that could not read
// them says so with StateKnown false, and the hub must then keep what is stored: writing the zero
// would blank a genuinely unhealthy container's verdict, and — because restart_count_changed_at is
// stamped whenever the counter is seen to increase — would make the next successful reading look
// like a restart that never happened.
func TestContainerState_UnreadableInspectPreservesStoredState(t *testing.T) {
	t.Parallel()

	srv, _, agentID, queries := setupHubServerWithQueries(t)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	conn := dialHubAgent(t, srv, agentID)
	defer conn.CloseNow()

	sendContainerEvidenceSnapshot(t, ctx, conn, "2026-04-01T00:00:00Z", &wire.ContainerRecord{
		ContainerID:  "ctr-state",
		Name:         "state",
		ImageRef:     "nginx:1.27",
		Status:       "running",
		HealthStatus: "unhealthy",
		RestartCount: 7,
		StateKnown:   true,
		CollectedAt:  "2026-04-01T00:00:00Z",
	})

	cont := waitForContainer(t, ctx, queries, "ctr-state", func(c *db.Container) bool {
		return c.RestartCount == 7
	}, "the measured container state to land")

	if cont.HealthStatus.String != "unhealthy" {
		t.Fatalf("health_status: got %q, want unhealthy", cont.HealthStatus.String)
	}

	stampedAt := cont.RestartCountChangedAt

	// The same container, one cycle later, with the inspect unreadable: no reading at all.
	sendContainerEvidenceSnapshot(t, ctx, conn, "2026-04-01T00:00:01Z", &wire.ContainerRecord{
		ContainerID: "ctr-state",
		Name:        "state",
		ImageRef:    "nginx:1.27",
		Status:      "running",
		CollectedAt: "2026-04-01T00:00:01Z",
	})

	cont = waitForContainer(t, ctx, queries, "ctr-state", func(c *db.Container) bool {
		return c.CollectedAt == "2026-04-01T00:00:01Z"
	}, "the snapshot with no state reading to land")

	if cont.RestartCount != 7 {
		t.Errorf("restart_count after an unreadable inspect: got %d, want the stored 7",
			cont.RestartCount)
	}

	if cont.HealthStatus.String != "unhealthy" {
		t.Errorf("health_status after an unreadable inspect: got %q, want the stored unhealthy",
			cont.HealthStatus.String)
	}

	// The reading comes back unchanged, which must not read as a restart.
	sendContainerEvidenceSnapshot(t, ctx, conn, "2026-04-01T00:00:02Z", &wire.ContainerRecord{
		ContainerID:  "ctr-state",
		Name:         "state",
		ImageRef:     "nginx:1.27",
		Status:       "running",
		HealthStatus: "unhealthy",
		RestartCount: 7,
		StateKnown:   true,
		CollectedAt:  "2026-04-01T00:00:02Z",
	})

	cont = waitForContainer(t, ctx, queries, "ctr-state", func(c *db.Container) bool {
		return c.CollectedAt == "2026-04-01T00:00:02Z"
	}, "the restored state reading to land")

	if cont.RestartCountChangedAt != stampedAt {
		t.Errorf(
			"restart_count_changed_at moved to %v from %v: an unreadable inspect invented a restart",
			cont.RestartCountChangedAt,
			stampedAt,
		)
	}
}
