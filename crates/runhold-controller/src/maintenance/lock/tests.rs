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

use super::*;

fn holder(run_id: &str) -> HolderInfo {
    HolderInfo {
        run_id: run_id.to_owned(),
        job_name: "job".to_owned(),
        trigger: "manual".to_owned(),
        since: Timestamp::UNIX_EPOCH,
    }
}

/// Go: `TestLockManager_TryAcquire_SelfConflict`
#[test]
fn a_job_type_conflicts_with_itself() {
    let locks = LockManager::new();
    let first = locks
        .try_acquire(JobType::DigestRefresh, holder("run-1"))
        .expect("the first acquire");
    let refused = locks
        .try_acquire(JobType::DigestRefresh, holder("run-2"))
        .expect_err("the same type is held");
    assert_eq!(refused.run_id, "run-1");
    drop(first);
    let _third = locks
        .try_acquire(JobType::DigestRefresh, holder("run-3"))
        .expect("free once released");
}

/// Go: `TestLockManager_TryAcquire_ScanNeverSelfConflicts`
#[test]
fn a_scan_never_conflicts_with_a_scan() {
    let locks = LockManager::new();
    let first = locks
        .try_acquire(JobType::Scan, holder("run-1"))
        .expect("first scan");
    let second = locks
        .try_acquire(JobType::Scan, holder("run-2"))
        .expect("second scan");
    drop(first);
    drop(second);
}

/// Go: `TestLockManager_TryAcquire_DifferentTypesDoNotConflict`
#[test]
fn a_scan_runs_beside_a_digest_refresh() {
    let locks = LockManager::new();
    let _refresh = locks
        .try_acquire(JobType::DigestRefresh, holder("run-1"))
        .expect("refresh");
    let _scan = locks
        .try_acquire(JobType::Scan, holder("run-2"))
        .expect("scan beside it");
}

/// Go: `TestLockManager_TryAcquire_PruneConflictsWithDigestRefresh`
#[test]
fn the_prune_and_the_digest_refresh_exclude_each_other() {
    let locks = LockManager::new();
    let refresh = locks
        .try_acquire(JobType::DigestRefresh, holder("run-1"))
        .expect("refresh");
    let refused = locks
        .try_acquire(JobType::Prune, holder("run-2"))
        .expect_err("a refresh holds it");
    assert_eq!(refused.run_id, "run-1");
    drop(refresh);
    let _prune = locks
        .try_acquire(JobType::Prune, holder("run-3"))
        .expect("prune");
    assert!(
        locks
            .try_acquire(JobType::DigestRefresh, holder("run-4"))
            .is_err()
    );
}

/// Go: `TestLockManager_TryAcquire_PruneDoesNotConflictWithScan`
#[test]
fn a_scan_runs_beside_a_prune() {
    let locks = LockManager::new();
    let _prune = locks
        .try_acquire(JobType::Prune, holder("run-1"))
        .expect("prune");
    let _scan = locks
        .try_acquire(JobType::Scan, holder("run-2"))
        .expect("scan beside it");
}
