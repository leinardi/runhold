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

//! The image routes (`api/images`): the tracked-image list and detail, the digest-refresh
//! history by image and the failed runs, and the two check routes.
//!
//! The check routes are exempt from the audit log (the route table's exemption): they query the
//! remote registry and record what it answered, and change nothing about Docker's state.

mod diagnostics;
#[cfg(test)]
mod tests;

use std::collections::HashMap;
use std::sync::Arc;
use std::time::Duration;

use axum::body::Body;
use http::header::CONTENT_LENGTH;
use http::{HeaderMap, StatusCode};
use runhold_protocol::image;
use runhold_protocol::labels::{self, Policy};
use serde::Serialize;
use sqlx::SqlitePool;
use tokio::time::Instant;

use self::diagnostics::Diagnostics;
pub use self::diagnostics::{DEFAULT_DIAGNOSTIC_BUDGET, ScanRunDiagnostics};
use super::common::{self, Response};
use crate::db::repo::containers::{self, ListFilter};
use crate::db::repo::image_update_history;
use crate::db::repo::services;
use crate::http::body::{self, json};
use crate::image::check::{CheckResult, Engine, ReleaseResult, ReleaseSummary, Summary};
use crate::image::checkmodel::{self, RELEASE_STATUS_CHECK_FAILED};
use crate::projections::image_view;
use crate::projections::release_view::{self, ReleaseJson, refresh_runs};

/// The suffix that turns an image path into its history (`refreshHistorySuffix`).
const REFRESH_HISTORY_SUFFIX: &str = "/refresh-history";

/// How many failed runs `GET /api/images/refresh-history/failed` answers with.
const FAILED_RUNS_LIMIT: i64 = 50;

/// The body `POST /api/images/check` reads (`checkBody`).
const CHECK_FIELDS: [(&str, json::Kind); 1] = [("ref", json::Kind::String)];

/// One check result (`resultJSON`).
#[derive(Debug, Clone, Serialize)]
#[serde(rename_all = "camelCase")]
struct ResultJson {
    service_id: String,
    service_name: String,
    image_ref: String,
    platform: String,
    update_state: String,
    policy_source: String,
    #[serde(skip_serializing_if = "String::is_empty")]
    reason: String,
    #[serde(skip_serializing_if = "str::is_empty")]
    decision: &'static str,
    #[serde(skip_serializing_if = "String::is_empty")]
    remote_digest: String,
    #[serde(skip_serializing_if = "String::is_empty")]
    index_digest: String,
    #[serde(skip_serializing_if = "String::is_empty")]
    failure_class: String,
    #[serde(skip_serializing_if = "String::is_empty")]
    failure_detail: String,
    /// What release detection found, absent when it was not asked.
    #[serde(skip_serializing_if = "Option::is_none")]
    release: Option<ReleaseJson>,
}

impl ResultJson {
    fn of(result: &CheckResult) -> Self {
        Self {
            service_id: result.service_id.clone(),
            service_name: result.service_name.clone(),
            image_ref: result.image_ref.clone(),
            platform: result.platform.clone(),
            update_state: result.update_state.clone(),
            policy_source: result.policy_source.clone(),
            reason: result.reason.clone(),
            decision: result.decision_text(),
            remote_digest: result.remote_digest.clone(),
            index_digest: result.index_digest.clone(),
            failure_class: result.failure_class.clone(),
            failure_detail: result.failure_detail.clone(),
            release: None,
        }
    }
}

/// A full sweep's answer (`summaryJSON`).
#[derive(Debug, Serialize)]
#[serde(rename_all = "camelCase")]
struct SummaryJson {
    checked: usize,
    current: usize,
    update_available: usize,
    auth_failed: usize,
    pinned: usize,
    monitor: usize,
    releases: ReleasesJson,
    results: Vec<ResultJson>,
}

/// The release pass beside the sweep (`releasesJSON`).
#[derive(Debug, Serialize)]
#[serde(rename_all = "camelCase")]
struct ReleasesJson {
    checked: usize,
    major_available: usize,
    minor_available: usize,
    patch_available: usize,
    failed: usize,
    scheme_not_understood: usize,
}

fn summary_json(summary: &Summary, releases: &ReleaseSummary) -> SummaryJson {
    SummaryJson {
        checked: summary.checked,
        current: summary.current,
        update_available: summary.update_available,
        auth_failed: summary.auth_failed,
        pinned: summary.pinned,
        monitor: summary.monitor,
        releases: ReleasesJson {
            checked: releases.checked,
            major_available: releases.major_available,
            minor_available: releases.minor_available,
            patch_available: releases.patch_available,
            failed: releases.failed,
            scheme_not_understood: releases.scheme_not_understood,
        },
        results: summary.results.iter().map(ResultJson::of).collect(),
    }
}

/// The image routes (`images.Handler`).
#[derive(Debug, Clone)]
pub struct Handler {
    db: SqlitePool,
    engine: Arc<Engine>,
    diagnostics: Diagnostics,
    body_deadline: Duration,
}

impl Handler {
    /// The routes over `db`, checking with `engine`, running `diagnostics` after a full sweep
    /// (`New`, `SetScanRunDiagnostics`); a check body must arrive within `body_deadline`.
    #[must_use]
    pub fn new(
        db: SqlitePool,
        engine: Arc<Engine>,
        diagnostics: ScanRunDiagnostics,
        body_deadline: Duration,
    ) -> Self {
        Self {
            diagnostics: Diagnostics::new(db.clone(), diagnostics),
            db,
            engine,
            body_deadline,
        }
    }

    /// The engine the routes check with, which the startup sweep shares.
    #[must_use]
    pub fn engine(&self) -> Arc<Engine> {
        Arc::clone(&self.engine)
    }

    /// The bus the diagnostics publish on, which the startup sweep shares.
    #[must_use]
    pub fn bus(&self) -> Option<crate::eventbus::Bus> {
        self.diagnostics.bus()
    }

    /// `GET /api/images` (`List`): one aggregate row per tracked reference, paged.
    pub async fn list(&self, query: Option<&str>) -> Response {
        let (limit, offset) = common::parse_pagination(query);
        match image_view::list(&self.db, self.engine.defaults()).await {
            Ok(items) => common::list(
                "encode images",
                common::paginate(&items, offset, limit).to_vec(),
                items.len(),
            ),
            Err(error) => common::internal("list images", &error),
        }
    }

    /// `GET /api/images/*` (`GetOrHistory`): the row of the reference the path names, or its
    /// history when the path ends in `/refresh-history`. `tail` is the wildcard as sent, which
    /// may be percent-encoded.
    pub async fn get_or_history(&self, tail: &str) -> Response {
        let raw = decode_image_ref(tail);
        match raw.strip_suffix(REFRESH_HISTORY_SUFFIX) {
            Some(reference) => self.refresh_history(reference).await,
            None => self.get(&raw).await,
        }
    }

    /// `GET /api/images/{imageRef}/refresh-history` (`RefreshHistoryByParam`): the route a
    /// one-segment reference reaches.
    pub async fn refresh_history_by_param(&self, image_ref: &str) -> Response {
        self.refresh_history(&decode_image_ref(image_ref)).await
    }

    /// `GET /api/images/refresh-history/failed` (`RefreshHistoryFailed`): the latest failed
    /// runs across every target.
    pub async fn refresh_history_failed(&self) -> Response {
        match image_update_history::list_recent_failed_image_update_runs(
            &self.db,
            FAILED_RUNS_LIMIT,
        )
        .await
        {
            Ok(runs) => {
                let items = refresh_runs(runs);
                let total = items.len();
                common::list("encode failed refresh history response", items, total)
            }
            Err(error) => common::internal("list failed refresh runs", &error),
        }
    }

    async fn get(&self, reference: &str) -> Response {
        let items = match image_view::list(&self.db, self.engine.defaults()).await {
            Ok(items) => items,
            Err(error) => return common::internal("get image", &error),
        };
        // The row is the base reference, so any spelling of the image finds it.
        let row = image::base_ref_of(reference);
        items
            .iter()
            .find(|item| item.image_ref == row)
            .map_or_else(common::not_found, |item| common::json("encode image", item))
    }

    async fn refresh_history(&self, image_ref: &str) -> Response {
        match image_update_history::list_image_update_runs_by_image(&self.db, image_ref).await {
            Ok(runs) => {
                let items = refresh_runs(runs);
                let total = items.len();
                common::list("encode refresh history response", items, total)
            }
            Err(error) => common::internal("list refresh runs for image", &error),
        }
    }

    /// `POST /api/images/check` (`CheckAll`): with `{"ref": …}`, the targets running that
    /// reference's row, each under its own reference; without, a full sweep and its release
    /// pass, then the end-of-scan-run diagnostics. A body is read only when `Content-Length` is
    /// positive, and only its first value: Go's plain `Decode` reads no further.
    pub async fn check_all(&self, headers: &HeaderMap, body: Body) -> Response {
        let mut reference = String::new();
        if declared_length(headers) > 0 {
            let deadline = Instant::now() + self.body_deadline;
            let read = json::read_leading_value(body, deadline).await;
            let decoded = read.value.and_then(|value| {
                json::decode_fields(&value, CHECK_FIELDS, json::UnknownFields::Skip)
            });
            match decoded {
                Ok([Some(json::Scalar::String(value))]) => reference = value,
                Ok(_) => {}
                Err(_) => {
                    let refused = common::error(
                        StatusCode::BAD_REQUEST,
                        "invalid_body",
                        "invalid request body",
                    );
                    return if read.close {
                        body::closing(refused)
                    } else {
                        refused
                    };
                }
            }
        }
        if !reference.is_empty() {
            return match self.engine.check_by_ref(&reference).await {
                Ok(results) => common::json("encode results", &self.with_releases(&results).await),
                Err(error) => common::internal("image check by ref", &error),
            };
        }
        // A full sweep is a scan run, as the scheduled job and the startup sweep are; the
        // unmatched-host warning runs whatever the sweep's outcome, after it.
        let warning = self.diagnostics.unmatched_hosts();
        let response = match self.engine.sweep_all().await {
            Ok((summary, releases)) => {
                // Staleness reflects what the sweep just wrote, so only after it succeeded.
                self.diagnostics.publish_stale().await;
                common::json("encode summary", &summary_json(&summary, &releases))
            }
            Err(error) => common::internal("image check all", &error),
        };
        warning.run().await;
        response
    }

    /// `POST /api/services/{id}/check` (`CheckService`): one service's check.
    pub async fn check_service(&self, service_id: &str) -> Response {
        let service = match services::get_service_by_id(&self.db, service_id).await {
            Ok(Some(service)) => service,
            Ok(None) => return common::not_found(),
            Err(error) => return common::internal("get service", &error),
        };
        let checked = self.engine.check(&service).await;
        if let Some(error) = checked.error {
            return common::internal("image check", &error);
        }
        let items = self
            .with_releases(std::slice::from_ref(&checked.result))
            .await;
        match items.first() {
            Some(item) => common::json("encode result", item),
            None => common::not_found(),
        }
    }

    /// The results with the release answer for what the digest check just looked at
    /// (`resultsWithReleases`): the digest check has returned already, a release failure is
    /// reported inside the release object, and nothing is forced.
    async fn with_releases(&self, results: &[CheckResult]) -> Vec<ResultJson> {
        let mut items: Vec<ResultJson> = results.iter().map(ResultJson::of).collect();
        // A local image asks for no release: its tag names nothing in the registry, and its
        // `runhold.declared-image` must not start a pass for workloads this check left out.
        let refs: Vec<String> = results
            .iter()
            .filter(|result| !is_local(result))
            .map(|result| result.resolved_ref.clone())
            .collect();
        let releases = match self.engine.check_releases_for_refs(&refs, false).await {
            Ok(releases) => releases,
            Err(error) => {
                common::log_degraded("release check for checked refs failed", &error);
                return with_failed_releases(items, results, &error.to_string());
            }
        };
        if releases.is_empty() {
            return items;
        }
        let by_ref: HashMap<&str, &ReleaseResult> = releases
            .iter()
            .map(|release| (release.image_ref.as_str(), release))
            .collect();
        let defaults = self.engine.defaults();
        let target_labels = self.target_labels().await;
        for (item, result) in items.iter_mut().zip(results) {
            // A local image's tag names nothing in the registry: a pulled image sharing the
            // reference does not lend it its release.
            if is_local(result) {
                continue;
            }
            let blob = target_labels
                .get(&result.service_id)
                .map(String::as_str)
                .unwrap_or_default();
            let policy: Policy =
                labels::read(&labels::decode_json(blob).unwrap_or_default(), defaults);
            match by_ref.get(result.resolved_ref.as_str()) {
                Some(release) => {
                    item.release = Some(release_view::build(Some(&release.row()), &policy));
                }
                // A reference the pass skipped because this target opted out still reports
                // disabled, whatever an unrelated workload sharing it asked.
                None if release_view::disabled_for(&policy) => {
                    item.release = Some(release_view::build(None, &policy));
                }
                None => {}
            }
        }
        items
    }

    /// Every check target's raw label blob by its ID (`targetLabels`); a read that fails adds
    /// nothing, which means the defaults apply.
    async fn target_labels(&self) -> HashMap<String, String> {
        let mut by_id = HashMap::new();
        if let Ok(rows) = services::list_services(&self.db).await {
            for row in rows {
                by_id.insert(row.service_id, row.labels.unwrap_or_default());
            }
        }
        if let Ok(rows) = containers::list_containers(&self.db, ListFilter::All).await {
            for row in rows {
                by_id.insert(row.container_id, row.labels.unwrap_or_default());
            }
        }
        by_id
    }
}

/// Every result's release reported as `check-failed` with `cause` (`withFailedReleases`).
fn with_failed_releases(
    mut items: Vec<ResultJson>,
    results: &[CheckResult],
    cause: &str,
) -> Vec<ResultJson> {
    for (item, _) in items
        .iter_mut()
        .zip(results)
        .filter(|(_, result)| !is_local(result))
    {
        item.release = Some(ReleaseJson {
            status: RELEASE_STATUS_CHECK_FAILED.to_owned(),
            running_tag: item.image_ref.clone(),
            candidates: Some(Vec::new()),
            failure_detail: Some(cause.to_owned()),
            policy_source: labels::PolicySource::Default.as_str().to_owned(),
            ..ReleaseJson::default()
        });
    }
    items
}

/// Whether a check answered for a local image, which has no release.
fn is_local(result: &CheckResult) -> bool {
    result.update_state == checkmodel::STATE_LOCAL_IMAGE
}

/// The request's `Content-Length`, zero when absent (Go's `ContentLength` is then 0 or -1).
fn declared_length(headers: &HeaderMap) -> u64 {
    headers
        .get(CONTENT_LENGTH)
        .and_then(|value| value.to_str().ok())
        .and_then(|value| value.trim().parse().ok())
        .unwrap_or(0)
}

/// Undoes the percent-encoding a client may have applied to a reference (`decodeImageRef`): a
/// reference holds no `%`, so decoding is unambiguous; a malformed escape is left as it came.
fn decode_image_ref(raw: &str) -> String {
    path_unescape(raw.as_bytes()).map_or_else(
        || raw.to_owned(),
        |decoded| String::from_utf8_lossy(&decoded).into_owned(),
    )
}

/// Go's `url.PathUnescape`: every `%XX` decoded; `None` for a `%` without two hex digits.
fn path_unescape(text: &[u8]) -> Option<Vec<u8>> {
    let hex = |byte: u8| {
        char::from(byte)
            .to_digit(16)
            .and_then(|digit| u8::try_from(digit).ok())
    };
    let mut decoded = Vec::with_capacity(text.len());
    let mut rest = text;
    while let Some((&byte, tail)) = rest.split_first() {
        if byte == b'%' {
            let (&high, &low) = (tail.first()?, tail.get(1)?);
            decoded.push(hex(high)? << 4 | hex(low)?);
            rest = tail.get(2..).unwrap_or_default();
        } else {
            decoded.push(byte);
            rest = tail;
        }
    }
    Some(decoded)
}
