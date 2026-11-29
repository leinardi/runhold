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

/** A log line's time, to the nanosecond: milliseconds since the epoch, then the nanoseconds past them. */
export type LogTime = readonly [ms: number, subMsNanos: number]

/**
 * The time a line's RFC 3339 stamp names, or null when it has none or it does not parse. Stamps do
 * not sort as strings: Docker trims the trailing zeros of the fraction, so ".1Z" would sort after
 * ".12Z", and an offset other than Z sorts by its digits rather than by the instant.
 */
export function logTime(ts: string | undefined): LogTime | null {
  if (!ts) return null
  const ms = Date.parse(ts)
  if (Number.isNaN(ms)) return null
  const fraction = /\.(\d+)/.exec(ts)?.[1] ?? ''

  return [ms, Number(`${fraction}000000000`.slice(3, 9))]
}

function after(left: LogTime, right: LogTime): boolean {
  return left[0] > right[0] || (left[0] === right[0] && left[1] > right[1])
}

/**
 * `batch` merged into `lines` by time (QA-140). A service's logs come from every task at once, each
 * chunk in its own order, so a chunk can hold lines older than ones already shown. Each line goes
 * after the last line at or before its time: lines with equal stamps keep their arrival order, and a
 * line with no time stays where it arrived and is never passed, so it keeps its neighbours.
 */
export function mergeByTime<T>(lines: readonly T[], batch: readonly T[], timeOf: (line: T) => LogTime | null): T[] {
  const merged = [...lines]
  for (const line of batch) {
    const time = timeOf(line)
    let at = merged.length
    if (time) {
      while (at > 0) {
        const previous = timeOf(merged[at - 1]!)
        if (!previous || !after(previous, time)) break
        at--
      }
    }
    merged.splice(at, 0, line)
  }

  return merged
}
