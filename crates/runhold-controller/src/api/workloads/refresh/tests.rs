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
//! The refresh operation's budget (`refresh_budget_test.go`).

use super::*;
use crate::dispatcher::{INTENT_EXPIRY, Tracker};

/// Go: `TestComposeRefreshOperationBudget_IsARungOfItsOwn`: the history write is on top of the
/// settle headroom, not carved out of it, and the whole stays under the intent expiry.
#[test]
fn the_operation_budget_is_a_rung_of_its_own() {
    let settle_headroom = operation_budget_for(COMPOSE_REFRESH_TIMEOUT)
        .checked_sub(COMPOSE_REFRESH_TIMEOUT)
        .expect("the dispatcher's budget covers the action");
    assert_eq!(
        operation_budget(),
        COMPOSE_REFRESH_TIMEOUT + settle_headroom + HISTORY_WRITE_TIMEOUT
    );
    assert!(
        operation_budget() < INTENT_EXPIRY,
        "the sweep could settle an action that is still running"
    );
}

/// Go: `TestComposeRefreshOperation_SurvivesTheDispatchersOwnDetach`: the dispatcher's nested
/// operation keeps the handler's deadline and its end does not end the handler's, which the
/// history write after the wait runs under.
#[test]
fn the_operation_survives_the_dispatcher_s_nested_one() {
    let tracker = Tracker::new();
    let op = tracker
        .detach(Caller::from_identity(None, ""), operation_budget())
        .expect("admission is open");
    let nested = op.nested();
    assert_eq!(nested.deadline(), op.deadline(), "a second, shorter budget");
    drop(nested);
    assert_eq!(
        tracker.open_operations().len(),
        1,
        "the nested operation's end released the handler's"
    );
    drop(op);
    assert!(tracker.open_operations().is_empty());
}
