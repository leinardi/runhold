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

//! The list order (`sort.go`): attention tiers, name, project or last action, with the name as
//! the final tie-break so the order is total and the grid does not reshuffle between polls.

use std::cmp::Ordering;

use runhold_protocol::go_text;

use super::{STATUS_FAILED, Workload};
use crate::image::checkmodel::{STATE_AUTH_FAILED, STATE_FORBIDDEN, STATE_NO_CREDENTIAL};
use crate::inventory::container_state::HEALTH_UNHEALTHY;
use crate::inventory::rollout;

const SORT_NAME: &str = "name";
const SORT_PROJECT: &str = "project";
const SORT_LAST_ACTION: &str = "lastAction";

const DIR_ASC: &str = "asc";
const DIR_DESC: &str = "desc";

const ROLLOUT_PAUSED: &str = "paused";
const ROLLOUT_UPDATING: &str = "updating";

/// The attention tiers, coarse buckets rather than a ranking: a card moves only when it crosses
/// one (the console kit's `WL_TIER`).
#[derive(Debug, Clone, Copy, PartialEq, Eq, PartialOrd, Ord)]
pub enum Tier {
    /// Failed.
    Failed,
    /// Rolling back right now.
    RollingBack,
    /// A paused rollout or a registry credential problem: only a human clears these.
    WaitingOnHuman,
    /// A badge, an offline agent or an unhealthy instance.
    StandingCondition,
    /// A forward rollout in flight.
    InFlight,
    /// Nothing to look at.
    Steady,
}

/// A workload's bucket (`attentionTier`): its position agrees with the badges it shows.
#[must_use]
pub fn attention_tier(workload: &Workload) -> Tier {
    if workload.status == STATUS_FAILED {
        Tier::Failed
    } else if rollout::is_active(&workload.rollout_state) {
        Tier::RollingBack
    } else if workload.rollout_state == ROLLOUT_PAUSED
        || matches!(
            workload.update_state,
            STATE_AUTH_FAILED | STATE_FORBIDDEN | STATE_NO_CREDENTIAL
        )
    {
        Tier::WaitingOnHuman
    } else if !workload.flags.is_empty() || workload.stale || workload.health == HEALTH_UNHEALTHY {
        Tier::StandingCondition
    } else if workload.rollout_state == ROLLOUT_UPDATING {
        Tier::InFlight
    } else {
        Tier::Steady
    }
}

/// Orders `all` by `key` in `dir` (`sortWorkloads`): unknown keys are attention first, `dir`
/// overrides a key's natural direction, and empty values sort last either way.
pub fn sort_workloads(all: &mut [Workload], key: &str, dir: &str) {
    match key {
        // Name A-Z: dir reverses the name order itself.
        SORT_NAME => all.sort_by(|left, right| directed(dir, DIR_ASC, compare_names(left, right))),
        SORT_PROJECT => all.sort_by(|left, right| {
            compare_empty_last(&left.project, &right.project, effective(dir, DIR_ASC))
                .then_with(|| compare_names(left, right))
        }),
        // Most recent first by default: what was touched last.
        SORT_LAST_ACTION => all.sort_by(|left, right| {
            compare_empty_last(
                &left.last_action_at,
                &right.last_action_at,
                effective(dir, DIR_DESC),
            )
            .then_with(|| compare_names(left, right))
        }),
        _ => all.sort_by(|left, right| {
            directed(
                dir,
                DIR_ASC,
                attention_tier(left).cmp(&attention_tier(right)),
            )
            .then_with(|| compare_names(left, right))
        }),
    }
}

/// Non-empty values in `dir`, every empty one after them (`compareEmptyLast`).
fn compare_empty_last(left: &str, right: &str, dir: &str) -> Ordering {
    if left == right {
        Ordering::Equal
    } else if left.is_empty() {
        Ordering::Greater
    } else if right.is_empty() {
        Ordering::Less
    } else {
        directed(dir, DIR_ASC, left.cmp(right))
    }
}

/// Case-insensitive first, so `api` and `Api` sit together, then exact (`compareNames`).
fn compare_names(left: &Workload, right: &Workload) -> Ordering {
    go_text::to_lower(&left.name)
        .cmp(&go_text::to_lower(&right.name))
        .then_with(|| left.name.cmp(&right.name))
}

/// An explicit `asc` or `desc`, else the key's own (`directedString`).
fn effective<'dir>(dir: &'dir str, natural: &'dir str) -> &'dir str {
    if dir == DIR_ASC || dir == DIR_DESC {
        dir
    } else {
        natural
    }
}

/// The effective direction applied to an ascending comparison (`directed`).
fn directed(dir: &str, natural: &str, order: Ordering) -> Ordering {
    if effective(dir, natural) == DIR_DESC {
        order.reverse()
    } else {
        order
    }
}

#[cfg(test)]
mod tests;
