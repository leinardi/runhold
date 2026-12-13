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

//! `prune_test.go`.

use super::{ago, find, now, options, text};
use crate::db::repo::ops_history::OpsRun;
use crate::problems::{Kind, Severity, Snapshot, project};

fn run(job: &str, status: &str, summary: &str) -> OpsRun {
    OpsRun {
        id: 1,
        run_id: "r1".to_owned(),
        job_name: job.to_owned(),
        job_type: job.to_owned(),
        trigger: "schedule".to_owned(),
        actor: "scheduler".to_owned(),
        status: status.to_owned(),
        dry_run: false,
        started_at: ago(60),
        ended_at: None,
        summary_json: text(summary),
        detail_json: None,
        resumed_from: None,
    }
}

/// Go: `TestPruneFailures`
#[test]
fn prune_failures() {
    let cases = [
        (
            "failed",
            r#"{"scanned":3,"failed":2}"#,
            Severity::Danger,
            "prune failed \u{b7} 2 targets failed",
        ),
        (
            "partial",
            r#"{"scanned":3,"failed":1}"#,
            Severity::Warn,
            "prune partial \u{b7} 1 target failed",
        ),
        ("failed", "", Severity::Danger, "prune failed"),
    ];
    for (status, summary, severity, detail) in cases {
        let snapshot = Snapshot {
            job_runs: vec![run("prune", status, summary)],
            ..Snapshot::default()
        };
        let problem = find(&project(&snapshot, &options()), Kind::PruneFailed);
        assert_eq!(problem.detail, detail, "{status}");
        assert_eq!(problem.severity, severity, "{status}");
    }
}

/// Go: `TestNonPruneJobFailureIsNotAPruneProblem`
#[test]
fn non_prune_job_failure_is_not_a_prune_problem() {
    let snapshot = Snapshot {
        job_runs: vec![OpsRun {
            started_at: now(),
            ..run("digest_refresh", "failed", "")
        }],
        ..Snapshot::default()
    };
    assert!(
        project(&snapshot, &options()).is_empty(),
        "only prune runs feed the prune-failure row"
    );
}

/// The summary is read as Go's `json.Unmarshal` reads it into `pruneSummary`: keys folded,
/// the last match winning, `null` leaving the count, anything else no count at all (a portgen run
/// of `pruneDetail`).
#[test]
fn prune_summary_decodes_as_go() {
    let cases = [
        (r#"{"FAILED":2}"#, "prune failed \u{b7} 2 targets failed"),
        (
            r#"{"failed":2,"Failed":1}"#,
            "prune failed \u{b7} 1 target failed",
        ),
        (
            r#"{"failed":2,"failed":null}"#,
            "prune failed \u{b7} 2 targets failed",
        ),
        (r#"{"failed":2.5}"#, "prune failed"),
        (r#"{"failed":"2"}"#, "prune failed"),
        ("null", "prune failed"),
        ("[1]", "prune failed"),
        ("{", "prune failed"),
        (r#"{"failed":-1}"#, "prune failed \u{b7} -1 targets failed"),
    ];
    for (summary, detail) in cases {
        let snapshot = Snapshot {
            job_runs: vec![run("prune", "failed", summary)],
            ..Snapshot::default()
        };
        let problem = find(&project(&snapshot, &options()), Kind::PruneFailed);
        assert_eq!(problem.detail, detail, "{summary}");
    }
}
