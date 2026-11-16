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

//! One in-flight computation per key, shared by every caller that arrives while it runs (Go's
//! `singleflight.Group`).

use std::collections::HashMap;
use std::sync::{Arc, Mutex};

use tokio::sync::OnceCell;

use super::locked;

/// Concurrent callers of [`Flight::run`] with the same key share one computation's answer.
///
/// As in Go, the call is forgotten once it ends, so a caller arriving afterwards computes afresh:
/// this deduplicates concurrent work and caches nothing. One difference is inherent to futures: a
/// computing caller that is dropped mid-way leaves the call to the next waiter, which then
/// computes with its own context, where Go's goroutine would have run on to the end.
pub(super) struct Flight<V> {
    calls: Mutex<HashMap<String, Arc<OnceCell<V>>>>,
}

impl<V> Default for Flight<V> {
    fn default() -> Self {
        Self {
            calls: Mutex::new(HashMap::new()),
        }
    }
}

impl<V: Clone> Flight<V> {
    /// The answer of the call in flight for `key`, or of `compute` when none is.
    pub(super) async fn run<F, Fut>(&self, key: &str, compute: F) -> V
    where
        F: FnOnce() -> Fut,
        Fut: Future<Output = V>,
    {
        let call = Arc::clone(locked(&self.calls).entry(key.to_owned()).or_default());
        let answer = call.get_or_init(compute).await.clone();
        let mut calls = locked(&self.calls);
        if calls
            .get(key)
            .is_some_and(|current| Arc::ptr_eq(current, &call))
        {
            calls.remove(key);
        }
        answer
    }
}
