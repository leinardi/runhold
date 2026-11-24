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

//! Repeat suppression (`dedup.go`, notifications.md "Throttling and Deduplication"): one
//! notification per (event, resource) within the window. In memory only: one controller needs no
//! durable state.

use std::collections::HashMap;
use std::sync::{Mutex, PoisonError};
use std::time::Duration;

use tokio::time::Instant;

use super::EventName;

/// The seen pairs and when (`dedupTracker`). Ages are monotonic, as Go's `time.Now()` reading
/// is, so a wall-clock step neither replays nor extends a window.
#[derive(Debug)]
pub(super) struct Dedup {
    window: Duration,
    seen: Mutex<HashMap<(EventName, String), Instant>>,
}

impl Dedup {
    pub(super) fn new(window: Duration) -> Self {
        Self {
            window,
            seen: Mutex::new(HashMap::new()),
        }
    }

    /// Whether a notification for (`event`, `resource_id`) may go now, recording it if so
    /// (`allow`). Every expired entry is dropped then, so the map does not grow for ever.
    pub(super) fn allow(&self, event: EventName, resource_id: &str) -> bool {
        let now = Instant::now();
        let mut seen = self.seen.lock().unwrap_or_else(PoisonError::into_inner);
        let key = (event, resource_id.to_owned());
        if let Some(last) = seen.get(&key)
            && now.saturating_duration_since(*last) < self.window
        {
            return false;
        }
        seen.insert(key, now);
        seen.retain(|_, at| now.saturating_duration_since(*at) < self.window);
        true
    }
}
