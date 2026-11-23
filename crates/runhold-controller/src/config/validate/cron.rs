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

//! The schedule check of robfig/cron v3.0.1's `ParseStandard` (`parser.go`), with its error
//! texts: five fields (minute, hour, day of month, month, day of week) of lists, ranges, steps,
//! `*`, `?` and the month and day names, or an `@` alias. Refused as difference 4 says: `@every`,
//! and a `CRON_TZ=` or `TZ=` prefix, since the time zone is `maintenance.timezone`. Only whether a
//! schedule parses is decided here, into robfig's field bits ([`Spec`]); when it fires is the
//! scheduler's (`maintenance::cron`).

/// A field's range and its names.
struct Bounds {
    min: u64,
    max: u64,
    names: &'static [(&'static str, u64)],
}

const MINUTES: Bounds = Bounds {
    min: 0,
    max: 59,
    names: &[],
};
const HOURS: Bounds = Bounds {
    min: 0,
    max: 23,
    names: &[],
};
const DAYS_OF_MONTH: Bounds = Bounds {
    min: 1,
    max: 31,
    names: &[],
};
const MONTHS: Bounds = Bounds {
    min: 1,
    max: 12,
    names: &[
        ("jan", 1),
        ("feb", 2),
        ("mar", 3),
        ("apr", 4),
        ("may", 5),
        ("jun", 6),
        ("jul", 7),
        ("aug", 8),
        ("sep", 9),
        ("oct", 10),
        ("nov", 11),
        ("dec", 12),
    ],
};
const DAYS_OF_WEEK: Bounds = Bounds {
    min: 0,
    max: 6,
    names: &[
        ("sun", 0),
        ("mon", 1),
        ("tue", 2),
        ("wed", 3),
        ("thu", 4),
        ("fri", 5),
        ("sat", 6),
    ],
};

/// robfig's `starBit`: set on a field written `*` or `?` without a step above 1. Only the day
/// fields' star decides anything (`dayMatches`).
const STAR_BIT: u64 = 1 << 63;

/// A schedule robfig's `ParseStandard` accepts, as its `SpecSchedule`: one bit per value of each
/// field (bit `n` is value `n`, Sunday 0), with the star bit kept.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub(crate) struct Spec {
    /// The minutes, 0 to 59.
    pub(crate) minute: u64,
    /// The hours, 0 to 23.
    pub(crate) hour: u64,
    /// The days of the month, 1 to 31.
    pub(crate) dom: u64,
    /// The months, 1 to 12.
    pub(crate) month: u64,
    /// The days of the week, 0 (Sunday) to 6.
    pub(crate) dow: u64,
}

impl Spec {
    /// Whether the day of the month was written as `*` or `?`.
    pub(crate) const fn star_dom(&self) -> bool {
        self.dom & STAR_BIT != 0
    }

    /// Whether the day of the week was written as `*` or `?`.
    pub(crate) const fn star_dow(&self) -> bool {
        self.dow & STAR_BIT != 0
    }
}

/// robfig's `all`: every value of a field, with the star bit.
const fn all(bounds: &Bounds) -> u64 {
    bits(bounds.min, bounds.max, 1) | STAR_BIT
}

/// robfig's `parseDescriptor` for the aliases the standard parser takes.
fn descriptor(spec: &str) -> Option<Spec> {
    let (dom, month, dow) = match spec {
        "@yearly" | "@annually" => (1 << DAYS_OF_MONTH.min, 1 << MONTHS.min, all(&DAYS_OF_WEEK)),
        "@monthly" => (1 << DAYS_OF_MONTH.min, all(&MONTHS), all(&DAYS_OF_WEEK)),
        "@weekly" => (all(&DAYS_OF_MONTH), all(&MONTHS), 1 << DAYS_OF_WEEK.min),
        "@daily" | "@midnight" | "@hourly" => {
            (all(&DAYS_OF_MONTH), all(&MONTHS), all(&DAYS_OF_WEEK))
        }
        _ => return None,
    };
    let hour = if spec == "@hourly" {
        all(&HOURS)
    } else {
        1 << HOURS.min
    };
    Some(Spec {
        minute: 1 << MINUTES.min,
        hour,
        dom,
        month,
        dow,
    })
}

/// The schedule `spec` is, as robfig's `ParseStandard` reads it.
///
/// # Errors
///
/// robfig's reason for a spec it refuses, or difference 4's for one it takes.
pub(crate) fn parse_standard(spec: &str) -> Result<Spec, String> {
    if spec.is_empty() {
        return Err("empty spec string".to_owned());
    }
    if spec.starts_with("TZ=") || spec.starts_with("CRON_TZ=") {
        return Err(
            "a TZ= or CRON_TZ= prefix is not supported: set maintenance.timezone".to_owned(),
        );
    }
    if spec.starts_with('@') {
        if let Some(parsed) = descriptor(spec) {
            return Ok(parsed);
        }
        if spec.starts_with("@every ") {
            return Err("@every is not supported: write the schedule as five fields".to_owned());
        }
        return Err(format!("unrecognized descriptor: {spec}"));
    }
    let fields: Vec<&str> = spec.split_whitespace().collect();
    if fields.len() != 5 {
        return Err(format!(
            "expected exactly 5 fields, found {}: [{}]",
            fields.len(),
            fields.join(" ")
        ));
    }
    let mut parsed = [0; 5];
    for ((field, bounds), slot) in fields
        .iter()
        .zip([&MINUTES, &HOURS, &DAYS_OF_MONTH, &MONTHS, &DAYS_OF_WEEK])
        .zip(&mut parsed)
    {
        // robfig's getField: FieldsFunc on ',' skips the empty items.
        for expr in field.split(',').filter(|expr| !expr.is_empty()) {
            *slot |= range(expr, bounds)?;
        }
    }
    let [minute, hour, dom, month, dow] = parsed;
    Ok(Spec {
        minute,
        hour,
        dom,
        month,
        dow,
    })
}

/// robfig's `getRange`: `*`, `?`, a number or name, or `a-b`, each with an optional `/step`;
/// its bits, the star bit set for `*` or `?` unless a step above 1 follows.
fn range(expr: &str, bounds: &Bounds) -> Result<u64, String> {
    let range_and_step: Vec<&str> = expr.split('/').collect();
    let low_and_high: Vec<&str> = range_and_step[0].split('-').collect();
    let star = matches!(low_and_high[0], "*" | "?");
    let (start, mut end) = if star {
        (bounds.min, bounds.max)
    } else {
        let start = int_or_name(low_and_high[0], bounds)?;
        match low_and_high.as_slice() {
            [_] => (start, start),
            [_, high] => (start, int_or_name(high, bounds)?),
            _ => return Err(format!("too many hyphens: {expr}")),
        }
    };
    let step = match range_and_step.as_slice() {
        [_] => 1,
        [_, step] => {
            let step = int(step)?;
            if low_and_high.len() == 1 {
                end = bounds.max;
            }
            step
        }
        _ => return Err(format!("too many slashes: {expr}")),
    };
    if start < bounds.min {
        return Err(format!(
            "beginning of range ({start}) below minimum ({}): {expr}",
            bounds.min
        ));
    }
    if end > bounds.max {
        return Err(format!(
            "end of range ({end}) above maximum ({}): {expr}",
            bounds.max
        ));
    }
    if start > end {
        return Err(format!(
            "beginning of range ({start}) beyond end of range ({end}): {expr}"
        ));
    }
    if step == 0 {
        return Err(format!("step of range should be a positive number: {expr}"));
    }
    let extra = if star && step <= 1 { STAR_BIT } else { 0 };
    Ok(bits(start, end, step) | extra)
}

/// robfig's `getBits`: every `step`th value from `min` to `max`; both are at most 59, so no
/// shift overflows.
const fn bits(min: u64, max: u64, step: u64) -> u64 {
    let mut bits = 0;
    let mut value = min;
    while value <= max {
        bits |= 1 << value;
        value += step;
    }
    bits
}

fn int_or_name(expr: &str, bounds: &Bounds) -> Result<u64, String> {
    let lower = expr.to_lowercase();
    bounds
        .names
        .iter()
        .find(|(name, _)| *name == lower)
        .map_or_else(|| int(expr), |&(_, value)| Ok(value))
}

/// robfig's `mustParseInt`: Go's `strconv.Atoi`, then no negative number.
fn int(expr: &str) -> Result<u64, String> {
    let number: i64 = expr.parse().map_err(|_| {
        // Atoi's two reasons: digits that do not fit, or anything else.
        let digits = expr.strip_prefix(['+', '-']).unwrap_or(expr);
        let reason = if !digits.is_empty() && digits.bytes().all(|byte| byte.is_ascii_digit()) {
            "value out of range"
        } else {
            "invalid syntax"
        };
        format!("failed to parse int from {expr}: strconv.Atoi: parsing {expr:?}: {reason}")
    })?;
    u64::try_from(number).map_err(|_| format!("negative number ({number}) not allowed: {expr}"))
}
