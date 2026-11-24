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

use jiff::Timestamp;

use super::*;
use crate::db::repo::image_release_checks::{
    UpsertImageReleaseCheck, get_image_release_check, upsert_image_release_check,
};
use crate::db::testing::memory;
use crate::notify::{DispatchOutcome, EventName, Severity};

fn record(at: Timestamp) -> DispatchRecord {
    DispatchRecord {
        event: EventName::ServiceRolledBack,
        severity: Severity::Warning,
        target_type: "service".to_owned(),
        target_id: "svc-1".to_owned(),
        channel: "webhook".to_owned(),
        outcome: DispatchOutcome::Failure,
        error_class: "rejected",
        summary: "service web rolled back automatically".to_owned(),
        at,
    }
}

/// `notifyDispatchRecorder`: one attempt is one row, every field as the notifier gave it.
#[tokio::test]
async fn a_dispatch_record_is_one_row() {
    let db = memory().await;
    let at: Timestamp = "2026-11-24T10:00:00.5Z".parse().expect("a timestamp");

    DbDispatchRecorder(db.clone())
        .record(&record(at))
        .await
        .expect("a write");

    let rows = notification_dispatches::list_notification_dispatches_by_target(
        &db, "service", "svc-1", 10,
    )
    .await
    .expect("the rows");
    assert_eq!(rows.len(), 1);
    let row = &rows[0];
    assert_eq!(
        (
            row.event.as_str(),
            row.severity.as_str(),
            row.channel.as_str(),
            row.outcome.as_str(),
            row.error_class.as_str(),
            row.summary.as_str(),
        ),
        (
            "service.rolled_back",
            "warning",
            "webhook",
            "failure",
            "rejected",
            "service web rolled back automatically"
        )
    );
    assert_eq!(row.dispatched_at, at);
}

/// The dispatch history's retention removes what is older than its cutoff only
/// (`DeleteStaleNotificationDispatches`).
#[tokio::test]
async fn the_dispatch_history_keeps_what_is_recent() {
    let db = memory().await;
    let recorder = DbDispatchRecorder(db.clone());
    for at in ["2026-11-01T00:00:00Z", "2026-11-20T00:00:00Z"] {
        recorder
            .record(&record(at.parse().expect("a timestamp")))
            .await
            .expect("a write");
    }

    notification_dispatches::delete_stale_notification_dispatches(
        &db,
        "2026-11-10T00:00:00Z".parse().expect("a timestamp"),
    )
    .await
    .expect("a delete");

    let rows = notification_dispatches::list_notification_dispatches_by_target(
        &db, "service", "svc-1", 10,
    )
    .await
    .expect("the rows");
    assert_eq!(rows.len(), 1);
    assert_eq!(
        rows[0].dispatched_at,
        "2026-11-20T00:00:00Z"
            .parse::<Timestamp>()
            .expect("a timestamp")
    );
}

/// `releaseWatermarkRecorder` and `MarkImageReleaseNotified`: one kind is marked per call, the
/// other kind's watermark untouched.
#[tokio::test]
async fn a_release_watermark_marks_its_kind_only() {
    let db = memory().await;
    upsert_image_release_check(
        &db,
        &UpsertImageReleaseCheck {
            image_ref: "nginx:1.2.3".to_owned(),
            repository: "index.docker.io/library/nginx".to_owned(),
            running_tag: "1.2.3".to_owned(),
            status: "major-available".to_owned(),
            latest_patch: None,
            latest_minor: Some("1.3.0".to_owned()),
            latest_major: Some("2.0.0".to_owned()),
            candidates_json: "[]".to_owned(),
            checked_at: 1,
            last_success_at: Some(1),
            failure_class: None,
            failure_detail: None,
        },
    )
    .await
    .expect("a release check");
    let watermarks = DbReleaseWatermarks(db.clone());

    watermarks
        .mark_release_notified("nginx:1.2.3", "major", "2.0.0")
        .await
        .expect("a mark");
    let row = get_image_release_check(&db, "nginx:1.2.3")
        .await
        .expect("a read")
        .expect("the row");
    assert_eq!(row.notified_major.as_deref(), Some("2.0.0"));
    assert_eq!(row.notified_minor_patch, None);

    watermarks
        .mark_release_notified("nginx:1.2.3", "minor_patch", "1.3.0")
        .await
        .expect("a mark");
    let row = get_image_release_check(&db, "nginx:1.2.3")
        .await
        .expect("a read")
        .expect("the row");
    assert_eq!(row.notified_major.as_deref(), Some("2.0.0"));
    assert_eq!(row.notified_minor_patch.as_deref(), Some("1.3.0"));
}
