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

//! A row's check data (`applyCheckData`, `setNodeSizes`).

use std::collections::HashMap;

use jiff::Timestamp;

use super::ImageJson;
use crate::db::repo::image_checks::ImageCheck;
use crate::db::stamp;

/// The check data one workload's rows fold into.
#[derive(Debug, Default)]
pub(super) struct CheckData {
    pub(super) platforms: Vec<String>,
    pub(super) remote_digest: Option<String>,
    pub(super) index_digest: Option<String>,
    pub(super) anonymous: Option<bool>,
    pub(super) failure_class: Option<String>,
    pub(super) failure_detail: Option<String>,
    pub(super) last_check_at: Option<String>,
    pub(super) last_success_at: Option<String>,
    pub(super) size_bytes: Option<i64>,
}

/// RFC 3339 of Unix seconds.
fn stamp_of(seconds: i64) -> String {
    stamp::rfc3339(Timestamp::from_second(seconds).unwrap_or(Timestamp::UNIX_EPOCH))
}

/// Folds per-platform rows, the latest attempt first (`applyCheckData`): the failure and the last
/// attempt from the first row that has them, the digests, the size, `anonymous` and the last
/// success from the row that succeeded last.
pub(super) fn apply_check_data(checks: &[&ImageCheck]) -> CheckData {
    let mut data = CheckData::default();
    let mut best_success: Option<&ImageCheck> = None;
    for check in checks {
        data.platforms.push(check.platform.clone());
        if let Some(success) = check.last_success_at
            && best_success.is_none_or(|best| Some(success) > best.last_success_at)
        {
            best_success = Some(check);
        }
        if data.failure_class.is_none() {
            data.failure_class.clone_from(&check.failure_class);
        }
        if data.failure_detail.is_none() {
            data.failure_detail.clone_from(&check.failure_detail);
        }
        if data.last_check_at.is_none() {
            data.last_check_at = Some(stamp_of(check.last_check_at));
        }
    }
    let Some(best) = best_success else {
        return data;
    };
    data.remote_digest.clone_from(&best.remote_digest);
    data.index_digest.clone_from(&best.index_digest);
    data.last_success_at = best.last_success_at.map(stamp_of);
    data.size_bytes = best.size_bytes;
    data.anonymous = Some(best.anonymous != 0);
    data
}

/// Gives each node the size of the image built for its platform, from the winner's rows, and
/// clears it for a platform they did not size (`setNodeSizes`).
pub(super) fn set_node_sizes(img: &mut ImageJson, checks: &[&ImageCheck]) {
    if img.nodes.is_empty() {
        return;
    }
    let sizes: HashMap<&str, i64> = checks
        .iter()
        .filter_map(|check| check.size_bytes.map(|size| (check.platform.as_str(), size)))
        .collect();
    for node in &mut img.nodes {
        node.size_bytes = sizes.get(node.platform.as_str()).copied();
    }
}
