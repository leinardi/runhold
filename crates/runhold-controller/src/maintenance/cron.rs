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

//! When a schedule fires (robfig/cron v3.0.1's `SpecSchedule.Next`), searched by croner
//! (decision 4 of the M5 plan) in the zone `maintenance.timezone` names, read from the same
//! zoneinfo config validation reads (finding 104).
//!
//! The grammar is robfig's, parsed once by config validation (`config::validate::cron`) into its
//! field bits. croner is handed those bits rather than the text, as a list of values per field, so
//! a form only robfig reads (`5/10`, a star with a step, a list holding `*`) cannot be read
//! another way, and the day fields carry robfig's star bit: a day of the month or of the week
//! written `*` or `?` makes the two days an AND, otherwise an OR (`dayMatches`).
//!
//! croner is wrapped where its fires and robfig's part (the croner fallback of decision 4, from
//! the cron table): a fixed time inside a spring-forward gap, which croner carries to the first
//! instant after the gap, is skipped as robfig skips it, and a fixed time inside a fall-back fold
//! fires in both halves of the repeated hour, as robfig's walk over instants does, where croner
//! fires once. The fires still differ where a time zone shifts by half an hour (difference 28):
//! robfig skips real days there, croner fires on them.

#[cfg(test)]
mod tests;

use std::cmp::Ordering;
use std::fmt::Write as _;

use croner::errors::CronError;
use croner::time::{CivilDate, CivilDateTime, CivilTime, CronDateTime, Resolution, Weekday};
use croner::{Cron, parser::CronParser, parser::Seconds};
use jiff::civil::DateTime;
use jiff::tz::{AmbiguousOffset, TimeZone};
use jiff::{SignedDuration, ZonedDateTime};

use crate::config::validate::cron::{Spec, parse_standard};

/// How far ahead robfig searches before it gives up on a schedule (`yearLimit`).
const YEAR_LIMIT: i16 = 5;

/// A schedule as robfig's `ParseStandard` reads it.
#[derive(Debug, Clone)]
pub struct Schedule {
    /// robfig's field bits, which decide whether a wall clock time is a fire.
    spec: Spec,
    /// The search, or nothing for a schedule with a field no value satisfies (`, * * * *`), which
    /// never fires.
    cron: Option<Cron>,
}

/// How many of croner's fires the gap rule may pass over before it gives up: each is a gap, and a
/// zone has at most a few a year.
const GAP_SKIPS: usize = 64;

/// Why a spec is not a schedule: robfig's text, or difference 4's for a form it takes.
#[derive(Debug, Clone, PartialEq, Eq, thiserror::Error)]
#[error("{0}")]
pub struct ScheduleError(String);

impl Schedule {
    /// The schedule `spec` is.
    ///
    /// # Errors
    ///
    /// The spec is not one robfig's standard parser takes, or is one difference 4 refuses.
    pub fn parse(spec: &str) -> Result<Self, ScheduleError> {
        let parsed = parse_standard(spec).map_err(ScheduleError)?;
        Ok(Self {
            spec: parsed,
            cron: pattern(&parsed).and_then(|pattern| {
                CronParser::builder()
                    .seconds(Seconds::Disallowed)
                    .build()
                    .parse(&pattern)
                    .ok()
            }),
        })
    }

    /// The first fire strictly after `after`, at a whole second, in `after`'s zone; none when no
    /// day within robfig's five years fires (`0 0 30 2 *`), where robfig answers its zero time.
    #[must_use]
    pub fn next(&self, after: &ZonedDateTime) -> Option<ZonedDateTime> {
        let cron = self.cron.as_ref()?;
        // robfig starts at the upcoming second: the first whole second after `after`.
        let start = after
            .checked_sub(SignedDuration::from_nanos(i64::from(
                after.subsec_nanosecond(),
            )))
            .ok()?;
        let mut found = cron.find_next_occurrence(&Wall(start), false).ok()?.0;
        // A fire whose wall clock is not one the spec names is croner's carry over a gap.
        let mut skips = 0;
        while !self.matches(&found) {
            skips += 1;
            if skips > GAP_SKIPS {
                return None;
            }
            found = cron.find_next_occurrence(&Wall(found), false).ok()?.0;
        }
        let found = self.in_fold(after, &found).unwrap_or(found);
        (found.year() <= after.year().saturating_add(YEAR_LIMIT)).then_some(found)
    }

    /// The first instant after `after` and before `found` in the later half of a fall-back fold
    /// whose wall clock the spec names: robfig fires there, croner does not.
    fn in_fold(&self, after: &ZonedDateTime, found: &ZonedDateTime) -> Option<ZonedDateTime> {
        let zone = after.time_zone();
        for transition in zone.following(after.timestamp()) {
            let at = transition.timestamp();
            if at >= found.timestamp() {
                break;
            }
            let before = zone.to_offset(at.checked_sub(SignedDuration::from_secs(1)).ok()?);
            let repeated = before.seconds() - transition.offset().seconds();
            // A fold repeats the wall clock of the hour (or half hour) before it.
            let mut step = 0;
            while step < repeated {
                let instant = at
                    .checked_add(SignedDuration::from_secs(i64::from(step)))
                    .ok()?
                    .to_zoned_datetime(zone.clone());
                if instant > *after && instant < *found && self.matches(&instant) {
                    return Some(instant);
                }
                step += 60;
            }
        }
        None
    }

    /// robfig's match of a wall clock time: the second 0, then each field's bit, the days by
    /// `dayMatches`.
    fn matches(&self, at: &ZonedDateTime) -> bool {
        let bit =
            |bits: u64, value: i8| u32::try_from(value).is_ok_and(|value| bits & (1 << value) != 0);
        let spec = &self.spec;
        let dom = bit(spec.dom, at.day());
        let dow = bit(spec.dow, at.weekday().to_sunday_zero_offset());
        let day = if spec.star_dom() || spec.star_dow() {
            dom && dow
        } else {
            dom || dow
        };
        at.second() == 0
            && bit(spec.minute, at.minute())
            && bit(spec.hour, at.hour())
            && bit(spec.month, at.month())
            && day
    }
}

/// The croner pattern for robfig's bits: each field's values listed, the day fields `*` where
/// robfig set the star bit; none when a field has no value at all.
fn pattern(spec: &Spec) -> Option<String> {
    let dom = if spec.star_dom() {
        "*".to_owned()
    } else {
        values(spec.dom, 1, 31)?
    };
    let dow = if spec.star_dow() {
        "*".to_owned()
    } else {
        values(spec.dow, 0, 6)?
    };
    Some(format!(
        "{} {} {dom} {} {dow}",
        values(spec.minute, 0, 59)?,
        values(spec.hour, 0, 23)?,
        values(spec.month, 1, 12)?,
    ))
}

/// The values of `bits` from `min` to `max`, comma separated; none when there is none.
fn values(bits: u64, min: u32, max: u32) -> Option<String> {
    let mut list = String::new();
    for value in (min..=max).filter(|value| bits & (1 << value) != 0) {
        if !list.is_empty() {
            list.push(',');
        }
        let _ = write!(list, "{value}");
    }
    (!list.is_empty()).then_some(list)
}

/// A zoned instant croner searches over: jiff's `ZonedDateTime`, which croner's own `jiff` feature
/// (jiff 1) does not cover, so the zone stays the one config validation checked.
#[derive(Debug, Clone)]
struct Wall(ZonedDateTime);

fn civil(datetime: DateTime) -> CivilDateTime {
    let part = |value: i8| u32::try_from(value).unwrap_or_default();
    CivilDateTime::new(
        CivilDate::from_parts_unchecked(
            i32::from(datetime.year()),
            part(datetime.month()),
            part(datetime.day()),
        ),
        CivilTime::from_parts_unchecked(
            part(datetime.hour()),
            part(datetime.minute()),
            part(datetime.second()),
        ),
    )
}

fn datetime(civil: CivilDateTime) -> Result<DateTime, CronError> {
    let part = |value: u32| i8::try_from(value).map_err(|_| CronError::InvalidDate);
    let year = i16::try_from(civil.year()).map_err(|_| CronError::InvalidDate)?;
    DateTime::new(
        year,
        part(civil.month())?,
        part(civil.day())?,
        part(civil.hour())?,
        part(civil.minute())?,
        part(civil.second())?,
        0,
    )
    .map_err(|_| CronError::InvalidDate)
}

impl CronDateTime for Wall {
    fn to_civil(&self) -> CivilDateTime {
        civil(self.0.datetime())
    }

    fn civil_weekday(&self) -> Weekday {
        Weekday::from_days_from_sunday(
            u32::try_from(self.0.weekday().to_sunday_zero_offset()).unwrap_or_default(),
        )
    }

    fn resolve_civil(&self, civil: CivilDateTime) -> Result<Resolution<Self>, CronError> {
        let zone: &TimeZone = self.0.time_zone();
        let ambiguous = zone.to_ambiguous_zoned_datetime(datetime(civil)?);
        Ok(match ambiguous.offset() {
            AmbiguousOffset::Unambiguous { .. } => Resolution::Single(Self(
                ambiguous
                    .unambiguous()
                    .map_err(|_| CronError::InvalidTime)?,
            )),
            AmbiguousOffset::Fold { .. } => Resolution::Ambiguous(
                Self(
                    ambiguous
                        .clone()
                        .earlier()
                        .map_err(|_| CronError::InvalidTime)?,
                ),
                Self(ambiguous.later().map_err(|_| CronError::InvalidTime)?),
            ),
            AmbiguousOffset::Gap { .. } => Resolution::Gap,
        })
    }

    fn checked_add_seconds(&self, seconds: i64) -> Option<Self> {
        self.0
            .checked_add(SignedDuration::from_secs(seconds))
            .ok()
            .map(Self)
    }

    fn cmp_instant(&self, other: &Self) -> Ordering {
        self.0.timestamp().cmp(&other.0.timestamp())
    }
}
