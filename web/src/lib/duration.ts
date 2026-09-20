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

/*
 * How long something took, in the four shapes this console reads it in.
 *
 * They were four functions in four files, three of them called formatDuration, and they disagree
 * on purpose: a maintenance run is timed to the second, a terminal session is glanced at, an audit
 * row is read in a sentence, and a container's uptime is a single coarse unit. Collecting them
 * here does not merge them — it names them, so a call site picks a shape rather than inheriting
 * whichever formatter its file happened to have.
 *
 * Each takes a millisecond count and renders exactly what its old home rendered, down to the
 * rounding: `elapsedClock` and `spacedDuration` round to the nearest second, `compactDuration`
 * rounds to the nearest minute (so 90 s reads as "2m"), and `coarseUptime` truncates every unit.
 */

const MS_PER_SECOND = 1000
const SECONDS_PER_MINUTE = 60
const MINUTES_PER_HOUR = 60
const MS_PER_MINUTE = 60_000
const MS_PER_HOUR = 3_600_000
const MS_PER_DAY = 86_400_000
const HOURS_PER_DAY = 24
const SECONDS_PAD = 2

/**
 * `m:ss` — a stopwatch reading, for a maintenance run whose seconds matter and whose minutes are
 * never rolled up into hours: a 200-minute run reads "200:00", not "3:20:00".
 */
export function elapsedClock(ms: number): string {
  const totalSeconds = Math.round(ms / MS_PER_SECOND)

  return `${Math.floor(totalSeconds / SECONDS_PER_MINUTE)}:${String(totalSeconds % SECONDS_PER_MINUTE).padStart(SECONDS_PAD, '0')}`
}

/** `45m` / `3h` / `3h20m` — the terminal session's badge, where the space would not fit. */
export function compactDuration(ms: number): string {
  const minutes = Math.round(ms / MS_PER_MINUTE)
  if (minutes < MINUTES_PER_HOUR) return `${minutes}m`

  const hours = Math.floor(minutes / MINUTES_PER_HOUR)
  const rest = minutes % MINUTES_PER_HOUR

  return rest === 0 ? `${hours}h` : `${hours}h${rest}m`
}

/**
 * `45s` / `20m` / `3h 20m` — whole units, coarsest first, for an audit detail cell read as prose.
 * Hours keep their minutes even at zero ("1h 0m"), because the pair is the unit here.
 */
export function spacedDuration(ms: number): string {
  const seconds = Math.round(ms / MS_PER_SECOND)
  if (seconds < SECONDS_PER_MINUTE) return `${seconds}s`

  const minutes = Math.floor(seconds / SECONDS_PER_MINUTE)
  if (minutes < MINUTES_PER_HOUR) return `${minutes}m`

  return `${Math.floor(minutes / MINUTES_PER_HOUR)}h ${minutes % MINUTES_PER_HOUR}m`
}

/**
 * `45s` / `3m` / `2h` / `5d` — one unit and no more, for the uptime column of a list. Minutes are
 * the smallest unit unless `seconds` is set, and every unit truncates: 90 minutes is "1h".
 */
export function coarseUptime(ms: number, options: { seconds?: boolean } = {}): string {
  const secs = Math.floor(ms / MS_PER_SECOND)
  if (options.seconds && secs < SECONDS_PER_MINUTE) return `${secs}s`

  const mins = Math.floor(ms / MS_PER_MINUTE)
  if (mins < MINUTES_PER_HOUR) return `${mins}m`

  const hours = Math.floor(ms / MS_PER_HOUR)
  if (hours < HOURS_PER_DAY) return `${hours}h`

  return `${Math.floor(ms / MS_PER_DAY)}d`
}
