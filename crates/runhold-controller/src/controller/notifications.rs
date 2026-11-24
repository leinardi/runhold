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

//! The notification engine's database seams (`notify_recorder.go`,
//! `release_watermark_recorder.go`) and its construction (`newNotifier`): the engine owns what a
//! delivery means, the controller where it is written.

use std::sync::Arc;
use std::time::Duration;

use clock::Clock;
use sqlx::SqlitePool;

use crate::config::Notifications;
use crate::db::repo::{image_release_checks, notification_dispatches};
use crate::eventbus::Bus;
use crate::metrics;
use crate::notify::{
    DispatchRecord, DispatchRecorder, Notifier, RecordError, ReleaseWatermarkRecorder,
    build_channels,
};

/// The watermark write's own bound (`releaseWatermarkWriteTimeout`): it records a notification
/// that already went out, so it never runs on the notifier's lifetime, and a wedged database
/// costs a duplicate on the next pass, never the consume loop.
const RELEASE_WATERMARK_WRITE_TIMEOUT: Duration = Duration::from_secs(5);

/// The notification engine over `config`, its channels built from it, every delivery attempt
/// recorded and every delivered release remembered (`newNotifier`).
pub(crate) fn notifier(
    bus: &Bus,
    config: &Notifications,
    database: &SqlitePool,
    metrics: Arc<dyn metrics::Recorder>,
    clock: &Arc<dyn Clock>,
) -> Notifier {
    Notifier::new(
        bus.clone(),
        config,
        build_channels(&config.channels),
        Some(Arc::new(DbDispatchRecorder(database.clone()))),
        Arc::clone(clock),
    )
    // The watermark is what stops a release being announced on every scan, and it moves only
    // once the notification has been delivered.
    .with_release_watermarks(Arc::new(DbReleaseWatermarks(database.clone())))
    .with_metrics(metrics)
}

/// `notification_dispatches` as the notifier's [`DispatchRecorder`] (`notifyDispatchRecorder`).
#[derive(Debug, Clone)]
pub(crate) struct DbDispatchRecorder(pub(crate) SqlitePool);

impl DispatchRecorder for DbDispatchRecorder {
    fn record<'a>(&'a self, record: &'a DispatchRecord) -> crate::notify::Recording<'a> {
        Box::pin(async move {
            notification_dispatches::insert_notification_dispatch(
                &self.0,
                &notification_dispatches::InsertNotificationDispatch {
                    event: record.event.as_str(),
                    severity: record.severity.as_str(),
                    target_type: &record.target_type,
                    target_id: &record.target_id,
                    channel: &record.channel,
                    outcome: record.outcome.as_str(),
                    error_class: record.error_class,
                    summary: &record.summary,
                    dispatched_at: record.at,
                },
            )
            .await
            .map_err(|error| RecordError(format!("record notification dispatch: {error}")))
        })
    }
}

/// `image_release_checks`'s delivery watermarks as the notifier's [`ReleaseWatermarkRecorder`]
/// (`releaseWatermarkRecorder`).
#[derive(Debug, Clone)]
pub(crate) struct DbReleaseWatermarks(pub(crate) SqlitePool);

impl ReleaseWatermarkRecorder for DbReleaseWatermarks {
    fn mark_release_notified<'a>(
        &'a self,
        image_ref: &'a str,
        kind: &'a str,
        version: &'a str,
    ) -> crate::notify::Marking<'a> {
        Box::pin(async move {
            let write = image_release_checks::mark_image_release_notified(
                &self.0, image_ref, kind, version,
            );
            match tokio::time::timeout(RELEASE_WATERMARK_WRITE_TIMEOUT, write).await {
                Ok(Ok(())) => Ok(()),
                Ok(Err(error)) => Err(RecordError(format!("mark release notified: {error}"))),
                Err(_) => Err(RecordError(
                    "mark release notified: context deadline exceeded".to_owned(),
                )),
            }
        })
    }
}

#[cfg(test)]
mod tests;
