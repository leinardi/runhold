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
 *
 */

use super::*;

/// `formatBytes`'s decimal units and one decimal, values from a Go run.
#[test]
fn format_bytes_matches_go() {
    for (bytes, want) in [
        (0, "0 B"),
        (999, "999 B"),
        (1000, "1.0 KB"),
        (1250, "1.2 KB"),
        (1350, "1.4 KB"),
        (4_700_000_000, "4.7 GB"),
        (2_000_000_000, "2.0 GB"),
        (999_950_000, "1000.0 MB"),
        (u64::MAX, "18446.7 PB"),
    ] {
        assert_eq!(format_bytes(bytes), want, "{bytes}");
    }
}
/// A run the shutdown cut short notifies as a failure, naming what it left unfinished, even when
/// what it did finish succeeded.
#[test]
fn an_interrupted_refresh_notifies_as_a_failure() {
    let mut run = crate::notify::testing::refreshed(3, 1);
    run.status = crate::maintenance::report::STATUS_INTERRUPTED;
    run.notify.on_failure = true;
    for (id, result) in [("a", "updated"), ("b", "not_started"), ("c", "unresolved")] {
        let mut line = TargetResult::default();
        id.clone_into(&mut line.target_id);
        result.clone_into(&mut line.result);
        run.targets.push(line);
    }
    let (event, summary) = classify_run_report(&run).expect("notified");
    assert_eq!(event, EventName::DigestRefreshFailed);
    assert!(summary.contains("2 of 3 targets not finished"), "{summary}");
}

/// A scan or a prune the shutdown cut short notifies as a failure too, even when nothing it
/// counted failed: an interrupted prune whose next node never started has no failed line.
#[test]
fn an_interrupted_scan_or_prune_notifies_as_a_failure() {
    for (job_type, want) in [
        (JobType::Scan, EventName::ImageScanFailed),
        (JobType::Prune, EventName::PruneFailed),
    ] {
        let mut run = crate::notify::testing::refreshed(2, 0);
        run.job_type = job_type;
        run.status = crate::maintenance::report::STATUS_INTERRUPTED;
        run.notify.on_failure = true;
        run.summary.failed = 0;
        for (id, result) in [("a", "pruned"), ("b", "not_started")] {
            let mut line = TargetResult::default();
            id.clone_into(&mut line.target_id);
            result.clone_into(&mut line.result);
            run.targets.push(line);
        }
        let (event, summary) = classify_run_report(&run).expect("notified");
        assert_eq!(event, want);
        assert!(summary.contains("1 of 2 targets not finished"), "{summary}");
    }
}
