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

package maintenance_test

import (
	"testing"
	"time"

	"github.com/leinardi/runhold/internal/maintenance"
)

func TestLockManager_TryAcquire_SelfConflict(t *testing.T) {
	t.Parallel()

	lm := maintenance.NewLockManager()

	release, _, ok := lm.TryAcquire(maintenance.JobTypeDigestRefresh, maintenance.HolderInfo{
		RunID: "run-1", JobName: "digest-refresh", Trigger: "schedule", Since: time.Now(),
	})
	if !ok {
		t.Fatal("expected first acquire to succeed")
	}

	_, holder, ok := lm.TryAcquire(maintenance.JobTypeDigestRefresh, maintenance.HolderInfo{
		RunID: "run-2", JobName: "digest-refresh", Trigger: "manual", Since: time.Now(),
	})
	if ok {
		t.Fatal("expected second acquire of the same job type to be blocked")
	}

	if holder.RunID != "run-1" {
		t.Errorf("holder.RunID = %q, want run-1", holder.RunID)
	}

	release()

	_, _, ok = lm.TryAcquire(maintenance.JobTypeDigestRefresh, maintenance.HolderInfo{
		RunID: "run-3", JobName: "digest-refresh", Trigger: "manual", Since: time.Now(),
	})
	if !ok {
		t.Fatal("expected acquire to succeed after release")
	}
}

// TestLockManager_TryAcquire_ScanNeverSelfConflicts locks in maintenance.md §10.11: scan is
// read-only and never conflicts with anything, including another scan.
func TestLockManager_TryAcquire_ScanNeverSelfConflicts(t *testing.T) {
	t.Parallel()

	lm := maintenance.NewLockManager()

	release1, _, ok := lm.TryAcquire(maintenance.JobTypeScan, maintenance.HolderInfo{
		RunID: "run-1", JobName: "scan", Trigger: "schedule", Since: time.Now(),
	})
	if !ok {
		t.Fatal("expected first scan acquire to succeed")
	}

	release2, _, ok := lm.TryAcquire(maintenance.JobTypeScan, maintenance.HolderInfo{
		RunID: "run-2", JobName: "scan", Trigger: "manual", Since: time.Now(),
	})
	if !ok {
		t.Fatal("expected concurrent scan acquire to succeed")
	}

	release1()
	release2()
}

func TestLockManager_TryAcquire_DifferentTypesDoNotConflict(t *testing.T) {
	t.Parallel()

	lm := maintenance.NewLockManager()

	release, _, ok := lm.TryAcquire(maintenance.JobTypeDigestRefresh, maintenance.HolderInfo{
		RunID: "run-1", Since: time.Now(),
	})
	if !ok {
		t.Fatal("expected digest_refresh acquire to succeed")
	}

	defer release()

	_, _, ok = lm.TryAcquire(maintenance.JobTypeScan, maintenance.HolderInfo{
		RunID: "run-2", Since: time.Now(),
	})
	if !ok {
		t.Fatal("expected scan acquire to succeed concurrently with digest_refresh")
	}
}

// TestLockManager_TryAcquire_PruneConflictsWithDigestRefresh locks in edge-cases.md §15.9: prune
// must not run while digest refresh is active, and vice versa (both directions).
func TestLockManager_TryAcquire_PruneConflictsWithDigestRefresh(t *testing.T) {
	t.Parallel()

	lm := maintenance.NewLockManager()

	release, _, ok := lm.TryAcquire(maintenance.JobTypeDigestRefresh, maintenance.HolderInfo{
		RunID: "run-1", Since: time.Now(),
	})
	if !ok {
		t.Fatal("expected digest_refresh acquire to succeed")
	}

	_, holder, ok := lm.TryAcquire(maintenance.JobTypePrune, maintenance.HolderInfo{
		RunID: "run-2", Since: time.Now(),
	})
	if ok {
		t.Fatal("expected prune acquire to be blocked by an active digest_refresh")
	}

	if holder.RunID != "run-1" {
		t.Errorf("holder.RunID = %q, want run-1", holder.RunID)
	}

	release()

	release, _, ok = lm.TryAcquire(maintenance.JobTypePrune, maintenance.HolderInfo{
		RunID: "run-3", Since: time.Now(),
	})
	if !ok {
		t.Fatal("expected prune acquire to succeed once digest_refresh released")
	}

	defer release()

	_, _, ok = lm.TryAcquire(maintenance.JobTypeDigestRefresh, maintenance.HolderInfo{
		RunID: "run-4", Since: time.Now(),
	})
	if ok {
		t.Fatal("expected digest_refresh acquire to be blocked by an active prune")
	}
}

func TestLockManager_TryAcquire_PruneDoesNotConflictWithScan(t *testing.T) {
	t.Parallel()

	lm := maintenance.NewLockManager()

	release, _, ok := lm.TryAcquire(maintenance.JobTypePrune, maintenance.HolderInfo{
		RunID: "run-1", Since: time.Now(),
	})
	if !ok {
		t.Fatal("expected prune acquire to succeed")
	}

	defer release()

	_, _, ok = lm.TryAcquire(maintenance.JobTypeScan, maintenance.HolderInfo{
		RunID: "run-2", Since: time.Now(),
	})
	if !ok {
		t.Fatal("expected scan acquire to succeed concurrently with prune")
	}
}
