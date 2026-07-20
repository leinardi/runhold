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

package maintenance

import (
	"sync"
	"time"
)

// HolderInfo identifies the run currently holding a job-type lock.
type HolderInfo struct {
	RunID   string
	JobName string
	Trigger string
	Since   time.Time
}

// LockManager enforces the maintenance job-locking rules (maintenance.md §10.11): a job type
// never runs concurrently with itself — except scan, which is read-only and never conflicts with
// anything, including another scan — and scheduled/manual triggers arbitrate through the same
// lock so the loser is skipped and recorded rather than queued.
//
// scan is read-only and never conflicts with anything. prune and digest_refresh conflict with
// each other in both directions (maintenance.md §10.11, edge-cases.md §15.9: pruning while a
// digest refresh is actively updating services is unsafe) in addition to each conflicting with
// itself. Locking is job-type granularity, not per-node — a single active prune run blocks any
// other prune run regardless of which nodes it targets; this is the simplest correct v1 (see
// jobTypesMutuallyExclusive).
type LockManager struct {
	mu   sync.Mutex
	held map[JobType]HolderInfo
}

// NewLockManager returns an empty LockManager.
func NewLockManager() *LockManager {
	return &LockManager{held: make(map[JobType]HolderInfo)}
}

// jobTypesMutuallyExclusive are the job types that must never run concurrently with each other,
// on top of each conflicting with itself (maintenance.md §10.11).
var jobTypesMutuallyExclusive = map[JobType]bool{
	JobTypePrune:         true,
	JobTypeDigestRefresh: true,
}

// conflictsWith reports whether jobType conflicts with an in-flight run of otherType.
func conflictsWith(jobType, otherType JobType) bool {
	if jobType == JobTypeScan || otherType == JobTypeScan {
		return false
	}

	if jobType == otherType {
		return true
	}

	return jobTypesMutuallyExclusive[jobType] && jobTypesMutuallyExclusive[otherType]
}

// TryAcquire attempts to acquire the lock for jobType. On success it returns a release function
// that must be called when the run finishes. On failure it returns the current holder and ok=false
// — callers must record a skipped run rather than wait or queue (§10.11).
func (lm *LockManager) TryAcquire(
	jobType JobType,
	info HolderInfo,
) (release func(), holder HolderInfo, ok bool) {
	lm.mu.Lock()
	defer lm.mu.Unlock()

	for heldType, heldInfo := range lm.held {
		if conflictsWith(jobType, heldType) {
			return nil, heldInfo, false
		}
	}

	lm.held[jobType] = info

	return func() {
		lm.mu.Lock()
		defer lm.mu.Unlock()

		delete(lm.held, jobType)
	}, HolderInfo{}, true
}
