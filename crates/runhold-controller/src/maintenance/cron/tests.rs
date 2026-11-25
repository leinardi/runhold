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

//! The cron table (`testenv/fixtures/cron/next_fire.json`, written by a Go run) replayed, and
//! the grammar's corners robfig decides.

use jiff::Timestamp;
use jiff::tz::TimeZone;
use serde_json::Value;

use super::Schedule;

const CRON_FIXTURE: &str = include_str!("../../../../../testenv/fixtures/cron/next_fire.json");

/// Go's `time.RFC3339` of a zoned time: `Z` for a zero offset.
fn rfc3339(zoned: &jiff::ZonedDateTime) -> String {
    let text = zoned.strftime("%Y-%m-%dT%H:%M:%S%:z").to_string();
    match text.strip_suffix("+00:00") {
        Some(head) => format!("{head}Z"),
        None => text,
    }
}

fn zone(name: &str) -> TimeZone {
    if name == "UTC" {
        return TimeZone::UTC;
    }
    jiff::tz::db()
        .get(name)
        .expect("the zone is in the system's zoneinfo")
}

/// Five fires from `start` in `zone`, each searched from the one before, as the fixture's.
fn fires(schedule: &Schedule, zone: &TimeZone, start: &str) -> Vec<String> {
    let start: Timestamp = start.parse().expect("an RFC 3339 start");
    let mut at = start.to_zoned_datetime(zone.clone());
    let mut fires = Vec::new();
    for _ in 0..5 {
        let Some(next) = schedule.next(&at) else {
            break;
        };
        fires.push(rfc3339(&next));
        at = next;
    }
    fires
}

fn strings(value: &Value) -> Vec<String> {
    value
        .as_array()
        .expect("a list")
        .iter()
        .map(|item| item.as_str().expect("a string").to_owned())
        .collect()
}

/// The fires a row expects of Rust for one zone and start: difference 28's where the row lists
/// them, else Go's.
fn expected(row: &Value, zone: &str, start: &Value) -> Vec<String> {
    let begin = &start["start"];
    row["expect"]["fires"]
        .as_array()
        .into_iter()
        .flatten()
        .filter(|entry| entry["zone"] == zone)
        .flat_map(|entry| entry["starts"].as_array().expect("starts"))
        .find(|listed| listed["start"] == *begin)
        .map_or_else(
            || strings(&start["fires"]),
            |listed| strings(&listed["fires"]),
        )
}

/// Every row of the cron table: Go's fires where the row is `same`, croner's where difference
/// 28 lists them (the half-hour shift of `Australia/Lord_Howe`), Go's refusal text, and
/// difference 4's refusals.
#[test]
fn the_cron_table_fires_as_go_but_for_difference_28() {
    let fixture: Value = serde_json::from_str(CRON_FIXTURE).expect("the fixture is JSON");
    let rows = fixture["rows"].as_array().expect("rows");
    let mut differs = 0;
    for row in rows {
        let spec = row["input"].as_str().expect("an input");
        let parsed = Schedule::parse(spec);
        match row["expect"]["rust"].as_str() {
            Some("refuse") => {
                assert_eq!(row["expect"]["difference"], 4, "{spec}");
                assert!(parsed.is_err(), "{spec}: difference 4");
                continue;
            }
            Some("differs") => {
                assert_eq!(row["expect"]["difference"], 28, "{spec}");
                differs += 1;
            }
            other => assert_eq!(other, Some("same"), "{spec}"),
        }
        if let Some(error) = row["go"]["error"].as_str() {
            assert_eq!(
                parsed.map(drop).map_err(|error| error.to_string()),
                Err(error.to_owned()),
                "{spec}"
            );
            continue;
        }
        let schedule = parsed.unwrap_or_else(|error| panic!("{spec}: {error}"));
        for entry in row["go"]["fires"].as_array().expect("fires") {
            let name = entry["zone"].as_str().expect("a zone");
            for start in entry["starts"].as_array().expect("starts") {
                let begin = start["start"].as_str().expect("a start");
                assert_eq!(
                    fires(&schedule, &zone(name), begin),
                    expected(row, name, start),
                    "{spec} in {name} from {begin}"
                );
            }
        }
    }
    assert_eq!(differs, 9, "difference 28's rows");
}

fn at(text: &str) -> jiff::ZonedDateTime {
    text.parse::<Timestamp>()
        .expect("an instant")
        .to_zoned_datetime(TimeZone::UTC)
}

fn next(spec: &str, after: &str) -> Option<String> {
    Schedule::parse(spec)
        .expect("a schedule")
        .next(&at(after))
        .map(|next| rfc3339(&next))
}

/// robfig's `N/step` is `N-max/step`, a form croner's own grammar refuses.
#[test]
fn a_start_with_a_step_runs_to_the_end_of_the_range() {
    assert_eq!(
        next("50/5 * * * *", "2026-01-01T00:51:00Z").as_deref(),
        Some("2026-01-01T00:55:00Z")
    );
    assert_eq!(
        next("50/5 * * * *", "2026-01-01T00:56:00Z").as_deref(),
        Some("2026-01-01T01:50:00Z")
    );
}

/// Both day fields restricted is an OR (`dayMatches`): the 13th, or any Friday.
#[test]
fn two_restricted_days_are_either() {
    // 2026-02-06 is a Friday, before the 13th.
    assert_eq!(
        next("0 0 13 * 5", "2026-02-01T00:00:00Z").as_deref(),
        Some("2026-02-06T00:00:00Z")
    );
}

/// A day field written as a star with a step is not a star to robfig, so the days are an OR;
/// `?` is one, so they are an AND.
#[test]
fn a_stepped_star_is_not_a_star() {
    // Odd days of the month, or Mondays: 2026-02-02 is a Monday, an even day.
    assert_eq!(
        next("0 0 */2 * 1", "2026-02-01T12:00:00Z").as_deref(),
        Some("2026-02-02T00:00:00Z")
    );
    // Any day that is a Monday: `?` keeps the star.
    assert_eq!(
        next("0 0 ? * 1", "2026-02-03T00:00:00Z").as_deref(),
        Some("2026-02-09T00:00:00Z")
    );
}

/// A fire is strictly after the instant asked about, at a whole second.
#[test]
fn the_next_fire_is_after_the_instant() {
    assert_eq!(
        next("0 4 * * *", "2026-01-01T04:00:00Z").as_deref(),
        Some("2026-01-02T04:00:00Z")
    );
    assert_eq!(
        next("0 4 * * *", "2026-01-01T03:59:59.5Z").as_deref(),
        Some("2026-01-01T04:00:00Z")
    );
}

/// A day that never comes, and a field left with no value, never fire, where robfig's `Next`
/// answers its zero time.
#[test]
fn a_schedule_that_never_fires_has_no_next() {
    assert_eq!(next("0 0 30 2 *", "2026-01-01T00:00:00Z"), None);
    assert_eq!(next(", * * * *", "2026-01-01T00:00:00Z"), None);
}
