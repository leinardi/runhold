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
import { coarseUptime, compactDuration, elapsedClock, spacedDuration } from './duration'
import { inLocale } from '@/test/inLocale'

// Every row is what the four formatters printed before they were collected here, taken from the
// implementations this module replaces. The point of the table is that the four columns disagree:
// 90 seconds is "1:30", "2m", "1m" and "1m", and each of those is the right answer for the surface
// that asks. A change that makes a column agree with its neighbour is a change to what that
// surface says, not a tidy-up.
const CASES: Array<{
  ms: number
  clock: string
  compact: string
  spaced: string
  coarse: string
  coarseSeconds: string
}> = [
  { ms: 0, clock: '0:00', compact: '0m', spaced: '0s', coarse: '0m', coarseSeconds: '0s' },
  { ms: 1, clock: '0:00', compact: '0m', spaced: '0s', coarse: '0m', coarseSeconds: '0s' },
  { ms: 999, clock: '0:01', compact: '0m', spaced: '1s', coarse: '0m', coarseSeconds: '0s' },
  { ms: 1_000, clock: '0:01', compact: '0m', spaced: '1s', coarse: '0m', coarseSeconds: '1s' },
  { ms: 1_500, clock: '0:02', compact: '0m', spaced: '2s', coarse: '0m', coarseSeconds: '1s' },
  { ms: 45_000, clock: '0:45', compact: '1m', spaced: '45s', coarse: '0m', coarseSeconds: '45s' },
  { ms: 59_999, clock: '1:00', compact: '1m', spaced: '1m', coarse: '0m', coarseSeconds: '59s' },
  { ms: 60_000, clock: '1:00', compact: '1m', spaced: '1m', coarse: '1m', coarseSeconds: '1m' },
  { ms: 90_000, clock: '1:30', compact: '2m', spaced: '1m', coarse: '1m', coarseSeconds: '1m' },
  { ms: 599_000, clock: '9:59', compact: '10m', spaced: '9m', coarse: '9m', coarseSeconds: '9m' },
  { ms: 3_599_000, clock: '59:59', compact: '1h', spaced: '59m', coarse: '59m', coarseSeconds: '59m' },
  { ms: 3_600_000, clock: '60:00', compact: '1h', spaced: '1h 0m', coarse: '1h', coarseSeconds: '1h' },
  { ms: 3_660_000, clock: '61:00', compact: '1h1m', spaced: '1h 1m', coarse: '1h', coarseSeconds: '1h' },
  { ms: 12_000_000, clock: '200:00', compact: '3h20m', spaced: '3h 20m', coarse: '3h', coarseSeconds: '3h' },
  { ms: 86_400_000, clock: '1440:00', compact: '24h', spaced: '24h 0m', coarse: '1d', coarseSeconds: '1d' },
  { ms: 90_000_000, clock: '1500:00', compact: '25h', spaced: '25h 0m', coarse: '1d', coarseSeconds: '1d' },
  { ms: 172_800_000, clock: '2880:00', compact: '48h', spaced: '48h 0m', coarse: '2d', coarseSeconds: '2d' },
]

describe('duration styles', () => {
  it.each(CASES)('renders $ms ms the way each surface asked for it', (row) => {
    expect(elapsedClock(row.ms)).toBe(row.clock)
    expect(compactDuration(row.ms)).toBe(row.compact)
    expect(spacedDuration(row.ms)).toBe(row.spaced)
    expect(coarseUptime(row.ms)).toBe(row.coarse)
    expect(coarseUptime(row.ms, { seconds: true })).toBe(row.coarseSeconds)
  })

  it('writes the units of the language of the console', () => {
    inLocale('it', () => {
      expect(compactDuration(12_000_000)).toBe('3 h 20 min')
      expect(spacedDuration(45_000)).toBe('45 s')
      expect(spacedDuration(3_600_000)).toBe('1 h 0 min')
      expect(coarseUptime(172_800_000)).toBe('2 g')
    })
  })
})
