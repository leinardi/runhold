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
use super::*;

/// An event with Go's zero values but `action`, as Go's tests build `&Event{Action: …}`.
pub(crate) fn event(action: &str) -> Event {
    Event {
        operation_id: String::new(),
        run_id: String::new(),
        trigger: Trigger::Manual,
        actor: String::new(),
        target_type: TargetType::Service,
        target_id: String::new(),
        target_name: String::new(),
        node_id: String::new(),
        action: action.to_owned(),
        prev_state: String::new(),
        result: AuditResult::Success,
        error_details: String::new(),
        started_at: "2026-11-19T10:00:00Z".parse().expect("a timestamp"),
        ended_at: None,
        outcome: None,
    }
}

/// The closed vocabularies read their stored texts back and refuse anything else.
#[test]
fn the_vocabularies_round_trip_their_texts() {
    for trigger in Trigger::ALL {
        assert_eq!(trigger.as_str().parse::<Trigger>(), Ok(*trigger));
    }
    for target in TargetType::ALL {
        assert_eq!(target.as_str().parse::<TargetType>(), Ok(*target));
    }
    for result in AuditResult::ALL {
        assert_eq!(result.as_str().parse::<AuditResult>(), Ok(*result));
    }
    assert_eq!(
        "Manual".parse::<Trigger>(),
        Err(UnknownValue("Manual".to_owned()))
    );
}

/// `ACTIONS` lists each action once.
#[test]
fn the_action_list_has_no_repeat() {
    let mut sorted = ACTIONS.to_vec();
    sorted.sort_unstable();
    sorted.dedup();
    assert_eq!(sorted.len(), ACTIONS.len());
}
