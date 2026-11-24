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

//! `image_update_history` (`queries_image_update_history.go`, `queries/image_update_history.sql`):
//! every digest-refresh attempt, the history the image and service views read. The refresh that
//! writes it is M5 phase 10's; the insert is here for the reads' tests and that phase.

use runhold_protocol::image;
use sqlx::SqliteExecutor;

#[cfg(test)]
mod tests;

/// How many runs one image's or one target's history answers with (`imageHistoryLimit`).
const HISTORY_LIMIT: usize = 100;

/// How many candidates one image's history reads at a time (`imageHistoryPage`).
const HISTORY_PAGE: i64 = 500;

/// One refresh attempt (`db.ImageUpdateHistory`).
#[derive(Debug, Clone, Default, PartialEq, Eq)]
pub struct ImageUpdateHistory {
    /// The run's ID.
    pub id: String,
    /// `service` or `compose_service`, the audit log's target type.
    pub target_type: String,
    /// The target's ID.
    pub target_id: String,
    /// Its name; `None` for rows written before generic targets existed.
    pub target_name: Option<String>,
    /// The reference refreshed.
    pub image_ref: String,
    /// The digest before.
    pub old_digest: Option<String>,
    /// The digest after, when the refresh landed one.
    pub new_digest: Option<String>,
    /// `applied`, `skipped`, `failed`, `partial` or `timeout`.
    pub outcome: String,
    /// The failure class.
    pub failure_class: Option<String>,
    /// Its detail.
    pub failure_detail: Option<String>,
    /// Who started it.
    pub actor: String,
    /// Unix seconds.
    pub started_at: i64,
    /// Unix seconds.
    pub finished_at: Option<i64>,
}

/// Records one attempt (`InsertImageUpdateRun`).
///
/// # Errors
///
/// What SQLite answers: the outcome and the target type are `CHECK`ed.
pub async fn insert_image_update_run(
    db: impl SqliteExecutor<'_>,
    run: &ImageUpdateHistory,
) -> Result<(), sqlx::Error> {
    sqlx::query!(
        r#"INSERT INTO image_update_history (
               id, target_type, target_id, target_name, image_ref, old_digest, new_digest,
               outcome, failure_class, failure_detail, actor, started_at, finished_at
           ) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)"#,
        run.id,
        run.target_type,
        run.target_id,
        run.target_name,
        run.image_ref,
        run.old_digest,
        run.new_digest,
        run.outcome,
        run.failure_class,
        run.failure_detail,
        run.actor,
        run.started_at,
        run.finished_at,
    )
    .execute(db)
    .await?;
    Ok(())
}

/// The 100 latest runs of one target, both halves of its identity (`ListImageUpdateRunsByTarget`):
/// a Compose project and a Swarm service sharing an ID are different targets.
///
/// # Errors
///
/// What SQLite answers.
pub async fn list_image_update_runs_by_target(
    db: impl SqliteExecutor<'_>,
    target_type: &str,
    target_id: &str,
) -> Result<Vec<ImageUpdateHistory>, sqlx::Error> {
    sqlx::query_as!(
        ImageUpdateHistory,
        r#"SELECT id AS "id!", target_type, target_id, target_name, image_ref, old_digest,
                  new_digest, outcome, failure_class, failure_detail, actor, started_at,
                  finished_at
           FROM image_update_history
           WHERE target_type = ? AND target_id = ?
           ORDER BY started_at DESC
           LIMIT 100"#,
        target_type,
        target_id,
    )
    .fetch_all(db)
    .await
}

/// The 100 latest runs of one image (`ListImageUpdateRunsByImage`): every run whose reference has
/// `image_ref`'s base reference, read a page of candidates at a time so memory stays one page.
///
/// # Errors
///
/// What SQLite answers.
pub async fn list_image_update_runs_by_image(
    db: &sqlx::SqlitePool,
    image_ref: &str,
) -> Result<Vec<ImageUpdateHistory>, sqlx::Error> {
    let row = image::base_ref_of(image_ref);
    let needle = history_needle(image_ref);
    let mut runs = Vec::new();
    let mut offset = 0_i64;
    while runs.len() < HISTORY_LIMIT {
        let page = sqlx::query_as!(
            ImageUpdateHistory,
            r#"SELECT id AS "id!", target_type, target_id, target_name, image_ref, old_digest,
                      new_digest, outcome, failure_class, failure_detail, actor, started_at,
                      finished_at
               FROM image_update_history
               WHERE instr(image_ref, ?) > 0
               ORDER BY started_at DESC, id DESC
               LIMIT ? OFFSET ?"#,
            needle,
            HISTORY_PAGE,
            offset,
        )
        .fetch_all(db)
        .await?;
        let full = i64::try_from(page.len()).unwrap_or(i64::MAX) >= HISTORY_PAGE;
        for run in page {
            if image::base_ref_of(&run.image_ref) != row {
                continue;
            }
            runs.push(run);
            if runs.len() == HISTORY_LIMIT {
                break;
            }
        }
        if !full {
            break;
        }
        offset += HISTORY_PAGE;
    }
    Ok(runs)
}

/// What every spelling of an image's reference contains (`historyNeedle`): the last segment of its
/// repository; the reference itself when it does not parse.
fn history_needle(image_ref: &str) -> String {
    image::parse(image_ref).map_or_else(
        |_| image_ref.to_owned(),
        |parsed| {
            parsed
                .repository
                .rsplit('/')
                .next()
                .unwrap_or_default()
                .to_owned()
        },
    )
}

/// The latest runs that need looking at, across every target (`ListRecentFailedImageUpdateRuns`):
/// `failed`, `partial` and `timeout`.
///
/// # Errors
///
/// What SQLite answers.
pub async fn list_recent_failed_image_update_runs(
    db: impl SqliteExecutor<'_>,
    limit: i64,
) -> Result<Vec<ImageUpdateHistory>, sqlx::Error> {
    sqlx::query_as!(
        ImageUpdateHistory,
        r#"SELECT id AS "id!", target_type, target_id, target_name, image_ref, old_digest,
                  new_digest, outcome, failure_class, failure_detail, actor, started_at,
                  finished_at
           FROM image_update_history
           WHERE outcome IN ('failed', 'partial', 'timeout')
           ORDER BY started_at DESC
           LIMIT ?"#,
        limit,
    )
    .fetch_all(db)
    .await
}

/// When one target last had a refresh land (`db.LastAppliedRefresh`).
#[derive(Debug, Clone, Default, PartialEq, Eq)]
pub struct LastAppliedRefresh {
    /// The target's type.
    pub target_type: String,
    /// The target's ID.
    pub target_id: String,
    /// The latest applied run's start, Unix seconds.
    pub last_applied_at: i64,
}

/// When each target last had a refresh actually land (`LatestAppliedImageUpdateRunPerTarget`),
/// which resolves a recorded failure. Keyed on both halves of the identity: one target's
/// successful refresh must not resolve another's failure that shares its ID.
///
/// # Errors
///
/// What SQLite answers.
pub async fn latest_applied_image_update_run_per_target(
    db: impl SqliteExecutor<'_>,
) -> Result<Vec<LastAppliedRefresh>, sqlx::Error> {
    sqlx::query_as!(
        LastAppliedRefresh,
        r#"SELECT target_type AS "target_type!", target_id AS "target_id!",
                  CAST(MAX(started_at) AS INTEGER) AS "last_applied_at!: i64"
           FROM image_update_history
           WHERE outcome = 'applied'
           GROUP BY target_type, target_id"#,
    )
    .fetch_all(db)
    .await
}
