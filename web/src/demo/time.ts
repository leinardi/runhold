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

// All demo timestamps are relative to this frozen instant.
export const DEMO_NOW = '2026-06-03T14:30:00.000Z'
const NOW_MS = new Date(DEMO_NOW).getTime()

/**
 * Convert a data.js relative time string to an ISO-8601 string.
 * Handles: "now", "14m ago", "14m", "3h", "9d", "13:46:02", "2026-05-31 02:00".
 */
export function relativeToISO(s: string | undefined | null): string {
  if (!s || s === '—') return DEMO_NOW
  const v = s.trim()
  if (v === 'now') return DEMO_NOW

  // "14m ago" / "6m ago"
  const ago = v.match(/^(\d+)([smhd])\s+ago$/i)
  if (ago) return fromNow(ago[2], +ago[1])

  // bare duration: "14m", "3h", "2d", "94d"
  const bare = v.match(/^(\d+)([smhd])$/i)
  if (bare) return fromNow(bare[2], +bare[1])

  // time only: "13:46:02" or "13:46"
  if (/^\d{2}:\d{2}(:\d{2})?$/.test(v)) {
    const full = v.length === 5 ? `${v}:00` : v
    return `2026-06-03T${full}.000Z`
  }

  // "2026-05-31 02:00" or "2026-06-03 14:01"
  if (/^\d{4}-\d{2}-\d{2} \d{2}:\d{2}/.test(v)) {
    return v.replace(' ', 'T') + ':00.000Z'
  }

  return DEMO_NOW
}

function fromNow(unit: string, n: number): string {
  return new Date(NOW_MS - unitMs(unit.toLowerCase(), n)).toISOString()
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
