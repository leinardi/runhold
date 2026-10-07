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

// Keep fixture chronology stable while anchoring it to the time the demo loads. Exported for the
// demo parity harness (web/parity/), which freezes the browser clock here so DEMO_NOW lands on the
// anchor and the demo prints the same relative times as data.js.
export const FIXTURE_NOW = '2026-06-03T14:05:00.000Z'
const FIXTURE_NOW_MS = new Date(FIXTURE_NOW).getTime()
const FIXTURE_DAY = FIXTURE_NOW.slice(0, 10)
const FIXTURE_DAY_MS = Date.parse(`${FIXTURE_DAY}T00:00:00.000Z`)
export const DEMO_NOW = new Date().toISOString()

/**
 * Convert a data.js relative time string to an ISO-8601 string.
 * Handles: "now", "14m ago", "14m", "3h", "9d", "13:46:02", "2026-05-31 02:00 UTC".
 */
export function relativeToISO(s: string | undefined | null, baseTime = DEMO_NOW): string {
  if (!s || s === '—') return baseTime
  const v = s.trim()
  if (v === 'now') return baseTime
  const baseTimeMs = new Date(baseTime).getTime()

  // "14m ago" / "6m ago"
  const ago = v.match(/^(\d+)([smhd])\s+ago$/i)
  if (ago) return fromNow(ago[2], +ago[1], baseTimeMs)

  // bare duration: "14m", "3h", "2d", "94d"
  const bare = v.match(/^(\d+)([smhd])$/i)
  if (bare) return fromNow(bare[2], +bare[1], baseTimeMs)

  // time only: "13:46:02" or "13:46"
  if (/^\d{2}:\d{2}(:\d{2})?$/.test(v)) {
    const full = v.length === 5 ? `${v}:00` : v
    return shiftFixtureTime(`${FIXTURE_DAY}T${full}.000Z`, baseTimeMs)
  }

  // "2026-05-31 02:00" or "2026-06-03 14:01:30 UTC"
  const absolute = v.replace(/ UTC$/, '')
  if (/^\d{4}-\d{2}-\d{2} \d{2}:\d{2}(:\d{2})?$/.test(absolute)) {
    const timestamp = absolute.length === 16 ? `${absolute}:00` : absolute
    return shiftFixtureTime(`${timestamp.replace(' ', 'T')}.000Z`, baseTimeMs)
  }

  return baseTime
}

/**
 * Convert a data.js calendar date ("2026-04-02") to midnight UTC of that date, moved with the
 * fixture clock. A calendar date is not a timestamp, so it moves by whole UTC days — the days
 * between the fixture day and baseTime's UTC date — and baseTime's time of day never moves it.
 * Anything but a bare, real YYYY-MM-DD gives null, so the console leaves the value out rather than
 * showing a wrong one.
 */
export function fixtureDateToISO(s: string | undefined | null, baseTime = DEMO_NOW): string | null {
  if (!s || !/^\d{4}-\d{2}-\d{2}$/.test(s)) return null
  const dateMs = Date.parse(`${s}T00:00:00.000Z`)
  // Date.parse rolls an impossible day such as 2026-02-30 into the next month instead of failing.
  if (Number.isNaN(dateMs) || new Date(dateMs).toISOString().slice(0, 10) !== s) return null
  const baseDayMs = Date.parse(`${new Date(baseTime).toISOString().slice(0, 10)}T00:00:00.000Z`)
  return new Date(dateMs + baseDayMs - FIXTURE_DAY_MS).toISOString()
}

function fromNow(unit: string, n: number, baseTimeMs: number): string {
  return new Date(baseTimeMs - unitMs(unit.toLowerCase(), n)).toISOString()
}

function shiftFixtureTime(timestamp: string, baseTimeMs: number): string {
  const fixtureTimeMs = new Date(timestamp).getTime()
  return new Date(baseTimeMs + fixtureTimeMs - FIXTURE_NOW_MS).toISOString()
}

function unitMs(unit: string, n: number): number {
  switch (unit) {
    case 's': return n * 1_000
    case 'm': return n * 60_000
    case 'h': return n * 3_600_000
    case 'd': return n * 86_400_000
    default: return 0
  }
}
