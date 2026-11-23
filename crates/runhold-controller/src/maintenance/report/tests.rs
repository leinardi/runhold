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

use jiff::SignedDuration;

use super::*;

/// Go: `TestNewPrunePolicySummary_UntilReadsAsConfigured`
#[test]
fn the_age_filter_reads_as_configured() {
    let hour = 3600;
    for (seconds, want) in [
        (168 * hour, "168h"),
        (90 * 60, "1h30m"),
        (10 * 60, "10m"),
        (45, "45s"),
        (hour + 5, "1h0m5s"),
        (2 * hour + 10 * 60 + 1, "2h10m1s"),
        (0, ""),
    ] {
        let policy = PrunePolicy {
            until: SignedDuration::from_secs(seconds),
            ..PrunePolicy::default()
        };
        let got = PrunePolicySummary::new(&policy).until;
        assert_eq!(got, want, "until {seconds}s");
        if !want.is_empty() {
            let parsed = runhold_protocol::go_text::parse_duration(&got).expect("Go's text");
            assert_eq!(parsed, SignedDuration::from_secs(seconds));
        }
    }
}

/// A run fails only when nothing else happened; any failure beside work done is partial.
#[test]
fn a_run_s_status_follows_its_tally() {
    let tally = |updated, skipped, failed| RunSummary {
        scanned: updated + skipped + failed,
        updated,
        skipped,
        failed,
    };
    assert_eq!(run_status(&tally(0, 0, 0)), STATUS_COMPLETED);
    assert_eq!(run_status(&tally(1, 2, 0)), STATUS_COMPLETED);
    assert_eq!(run_status(&tally(0, 0, 2)), STATUS_FAILED);
    assert_eq!(run_status(&tally(1, 0, 1)), STATUS_PARTIAL);
    assert_eq!(run_status(&tally(0, 1, 1)), STATUS_PARTIAL);
}
