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

use std::time::Duration;

use super::*;

/// Go: `TestUIPublishBudget_ChargesOnlyWhatPublishingSpends`
#[test]
fn charges_only_what_publishing_spends() {
    let mut budget = UiPublishBudget::batch();
    assert_eq!(budget.next(), PUBLISH_TIMEOUT);

    budget.spend(Duration::from_millis(1));
    budget.spend(Duration::from_millis(1));

    assert_eq!(budget.next(), PUBLISH_TIMEOUT);
    assert_eq!(
        budget.remaining(),
        BATCH_DEADLINE.saturating_sub(Duration::from_millis(2))
    );
}

/// Go: `TestUIPublishBudget_ShrinksToWhatIsLeft`
#[test]
fn shrinks_to_what_is_left() {
    let mut budget = UiPublishBudget::batch();

    budget.spend(BATCH_DEADLINE.saturating_sub(PUBLISH_TIMEOUT / 2));

    assert_eq!(budget.next(), PUBLISH_TIMEOUT / 2);
}

/// Go: `TestUIPublishBudget_ExhaustedIsZeroNotNegative`
#[test]
fn exhausted_is_zero_not_negative() {
    let mut budget = UiPublishBudget::batch();

    budget.spend(BATCH_DEADLINE * 2);

    assert_eq!(budget.next(), Duration::ZERO);
    assert_eq!(budget.remaining(), Duration::ZERO);
}

/// Go: `TestUIPublishBudget_SingleIsTheOldPerPublishTimeout`
#[test]
fn single_is_the_old_per_publish_timeout() {
    assert_eq!(UiPublishBudget::single().next(), PUBLISH_TIMEOUT);
}
