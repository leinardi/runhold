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

import { describe, expect, it } from 'vitest'
import {
  addDays,
  addMonths,
  clampDate,
  formatDate,
  humanDuration,
  isSameDay,
  parseDate,
  resolvePreset,
  startOfDay,
  toDate,
} from './pickers-date'
import {
  formatTime,
  normalizeTime,
  parseTime,
  timeOf,
  withTime,
} from './pickers-time'

// ---------------------------------------------------------------------------
// pickers-date
// ---------------------------------------------------------------------------

describe('toDate', () => {
  it('returns null for null / undefined / empty string', () => {
    expect(toDate(null)).toBeNull()
    expect(toDate(undefined)).toBeNull()
    expect(toDate('')).toBeNull()
  })

  it('returns a copy for a valid Date', () => {
    const d = new Date(2024, 0, 15)
    const result = toDate(d)
    expect(result).not.toBe(d)
    expect(result?.getTime()).toBe(d.getTime())
  })

  it('parses a valid ISO string', () => {
    const result = toDate('2024-03-10')
    expect(result).toBeInstanceOf(Date)
  })

  it('returns null for an invalid date string', () => {
    expect(toDate('not-a-date')).toBeNull()
  })
})

describe('isSameDay', () => {
  it('returns true for the same day', () => {
    const a = new Date(2024, 2, 10, 8, 0)
    const b = new Date(2024, 2, 10, 20, 0)
    expect(isSameDay(a, b)).toBe(true)
  })

  it('returns false for different days', () => {
    expect(isSameDay(new Date(2024, 2, 10), new Date(2024, 2, 11))).toBe(false)
  })

  it('returns false when either argument is null', () => {
    expect(isSameDay(null, new Date())).toBe(false)
    expect(isSameDay(new Date(), null)).toBe(false)
  })
})

describe('clampDate', () => {
  const min = new Date(2024, 0, 1)
  const max = new Date(2024, 11, 31)

  it('clamps below min', () => {
    const result = clampDate(new Date(2023, 5, 1), min, max)
    expect(result.getTime()).toBe(min.getTime())
  })

  it('clamps above max', () => {
    const result = clampDate(new Date(2025, 5, 1), min, max)
    expect(result.getTime()).toBe(max.getTime())
  })

  it('returns unchanged when within range', () => {
    const d = new Date(2024, 5, 15)
    expect(clampDate(d, min, max).getTime()).toBe(d.getTime())
  })
})

describe('addDays / addMonths', () => {
  it('addDays advances by N days', () => {
    const d = new Date(2024, 0, 28)
    expect(addDays(d, 5).getDate()).toBe(2)
  })

  it('addMonths advances to first of next month', () => {
    const d = new Date(2024, 0, 15)
    const result = addMonths(d, 2)
    expect(result.getMonth()).toBe(2)
    expect(result.getDate()).toBe(1)
  })
})

describe('startOfDay', () => {
  it('resets time to midnight', () => {
    const d = new Date(2024, 3, 10, 15, 30, 45)
    const sod = startOfDay(d)
    expect(sod.getHours()).toBe(0)
    expect(sod.getMinutes()).toBe(0)
    expect(sod.getSeconds()).toBe(0)
  })
})

describe('formatDate', () => {
  const d = new Date(2024, 2, 5) // March 5 2024

  it('uses default format', () => {
    expect(formatDate(d)).toBe('Mar 5, 2024')
  })

  it('returns empty string for null', () => {
    expect(formatDate(null)).toBe('')
  })

  it('respects custom format tokens', () => {
    expect(formatDate(d, 'YYYY-MM-DD')).toBe('2024-03-05')
  })
})

describe('parseDate', () => {
  it('parses ISO YYYY-MM-DD', () => {
    const d = parseDate('2024-03-10')
    expect(d?.getFullYear()).toBe(2024)
    expect(d?.getMonth()).toBe(2)
    expect(d?.getDate()).toBe(10)
  })

  it('parses MM/DD/YYYY', () => {
    const d = parseDate('3/10/2024')
    expect(d?.getFullYear()).toBe(2024)
    expect(d?.getMonth()).toBe(2)
    expect(d?.getDate()).toBe(10)
  })

  it('returns null for empty string', () => {
    expect(parseDate('')).toBeNull()
  })

  it('returns null for invalid date numbers', () => {
    expect(parseDate('2024-13-01')).toBeNull()
  })
})

describe('humanDuration', () => {
  it('shows minutes for ranges under 1 h', () => {
    expect(humanDuration(30 * 60_000)).toBe('30 min range')
  })

  it('shows hours for ranges under 48 h', () => {
    expect(humanDuration(3 * 60 * 60_000)).toBe('3h range')
  })

  it('shows days for longer ranges', () => {
    expect(humanDuration(3 * 24 * 60 * 60_000)).toBe('3d range')
  })
})

describe('resolvePreset', () => {
  it('resolves a known duration key', () => {
    const p = resolvePreset('1h')
    expect(p.key).toBe('1h')
    expect(p.label).toBe('Last 1 hour')
    const { from, to } = p.getRange()
    expect(to!.getTime() - from!.getTime()).toBeCloseTo(60 * 60_000, -2)
  })

  it('resolves "today"', () => {
    const p = resolvePreset('today')
    expect(p.key).toBe('today')
    const { from } = p.getRange()
    expect(from?.getHours()).toBe(0)
  })

  it('resolves "yesterday"', () => {
    const p = resolvePreset('yesterday')
    expect(p.key).toBe('yesterday')
    const { from, to } = p.getRange()
    expect(from?.getHours()).toBe(0)
    expect(to?.getHours()).toBe(23)
  })

  it('returns a passthrough preset for unknown string', () => {
    const p = resolvePreset('custom')
    expect(p.key).toBe('custom')
    expect(p.getRange()).toEqual({ from: null, to: null })
  })

  it('passes through an existing RangePreset object', () => {
    const existing = { key: 'x', label: 'X', getRange: () => ({ from: null, to: null }) }
    expect(resolvePreset(existing)).toBe(existing)
  })
})

// ---------------------------------------------------------------------------
// pickers-time
// ---------------------------------------------------------------------------

describe('parseTime', () => {
  it('parses HH:MM', () => {
    expect(parseTime('14:30')).toEqual({ h: 14, m: 30, s: 0 })
  })

  it('parses HH:MM:SS', () => {
    expect(parseTime('09:05:45')).toEqual({ h: 9, m: 5, s: 45 })
  })

  it('parses 12h AM', () => {
    expect(parseTime('12:00 am')).toEqual({ h: 0, m: 0, s: 0 })
  })

  it('parses 12h PM', () => {
    expect(parseTime('1:30pm')).toEqual({ h: 13, m: 30, s: 0 })
  })

  it('parses compact HHMM', () => {
    expect(parseTime('0930')).toEqual({ h: 9, m: 30, s: 0 })
  })

  it('returns null for empty string', () => {
    expect(parseTime('')).toBeNull()
  })

  it('returns null for out-of-range values', () => {
    expect(parseTime('25:00')).toBeNull()
    expect(parseTime('12:60')).toBeNull()
  })
})

describe('formatTime', () => {
  const t = { h: 14, m: 5, s: 30 }

  it('formats in 24h without seconds', () => {
    expect(formatTime(t)).toBe('14:05')
  })

  it('formats in 24h with seconds', () => {
    expect(formatTime(t, '24h', true)).toBe('14:05:30')
  })

  it('formats in 12h', () => {
    expect(formatTime(t, '12h')).toBe('02:05 PM')
  })

  it('formats midnight in 12h', () => {
    expect(formatTime({ h: 0, m: 0 }, '12h')).toBe('12:00 AM')
  })

  it('returns empty string for null', () => {
    expect(formatTime(null)).toBe('')
  })
})

describe('normalizeTime', () => {
  it('returns null for falsy', () => {
    expect(normalizeTime(null)).toBeNull()
    expect(normalizeTime('')).toBeNull()
  })

  it('extracts time from a Date', () => {
    const d = new Date(2024, 0, 1, 9, 30, 15)
    expect(normalizeTime(d)).toEqual({ h: 9, m: 30, s: 15 })
  })

  it('passes through a TimeValue object', () => {
    expect(normalizeTime({ h: 8, m: 0 })).toEqual({ h: 8, m: 0, s: 0 })
  })

  it('parses a string', () => {
    expect(normalizeTime('10:30')).toEqual({ h: 10, m: 30, s: 0 })
  })
})

describe('withTime', () => {
  const base = new Date(2024, 2, 10)

  it('applies time to a date', () => {
    const result = withTime(base, { h: 9, m: 30, s: 0 })
    expect(result?.getHours()).toBe(9)
    expect(result?.getMinutes()).toBe(30)
  })

  it('uses start-of-day fallback when time is null', () => {
    const result = withTime(base, null)
    expect(result?.getHours()).toBe(0)
  })

  it('uses end-of-day fallback when fallbackEnd is true', () => {
    const result = withTime(base, null, true)
    expect(result?.getHours()).toBe(23)
    expect(result?.getMinutes()).toBe(59)
  })

  it('returns null for null date', () => {
    expect(withTime(null, { h: 9, m: 0 })).toBeNull()
  })
})

describe('timeOf', () => {
  it('extracts h/m/s from a Date', () => {
    const d = new Date(2024, 0, 1, 11, 22, 33)
    expect(timeOf(d)).toEqual({ h: 11, m: 22, s: 33 })
  })

  it('returns null for null', () => {
    expect(timeOf(null)).toBeNull()
  })
})
