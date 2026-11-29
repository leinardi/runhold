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
import { logTime, mergeByTime } from './logMerge'

interface Line { id: string; ts?: string }
const mergeLines = (lines: Line[], batch: Line[]) => mergeByTime(lines, batch, (line) => logTime(line.ts))
const merge = (lines: Line[], batch: Line[]) => mergeLines(lines, batch).map((line) => line.id)

describe('logTime', () => {
  // Docker trims trailing zeros, so string order puts ".1Z" after ".12Z".
  it('orders stamps by instant, not by their text', () => {
    const tenth = logTime('2026-11-29T10:00:00.1Z')!
    const twelfth = logTime('2026-11-29T10:00:00.12Z')!
    expect(tenth[0]).toBeLessThan(twelfth[0])
    // 100 µs past the millisecond.
    expect(logTime('2026-11-29T10:00:00.0001Z')![1]).toBe(100_000)
    expect(logTime('2026-11-29T10:00:00.000000123Z')![1]).toBe(123)
    expect(logTime('2026-11-29T11:00:00+01:00')![0]).toBe(logTime('2026-11-29T10:00:00Z')![0])
  })

  it('has no time for a missing or unreadable stamp', () => {
    expect(logTime(undefined)).toBeNull()
    expect(logTime('t')).toBeNull()
  })
})

describe('mergeByTime, QA-140', () => {
  it("merges two tasks' interleaved chunks into one timeline", () => {
    const first = [
      { id: 'a1', ts: '2026-11-29T10:00:01Z' },
      { id: 'a2', ts: '2026-11-29T10:00:03Z' },
    ]
    const second = [
      { id: 'b1', ts: '2026-11-29T10:00:00Z' },
      { id: 'b2', ts: '2026-11-29T10:00:02Z' },
      { id: 'b3', ts: '2026-11-29T10:00:04Z' },
    ]
    expect(merge(mergeLines([], first), second)).toEqual(['b1', 'a1', 'b2', 'a2', 'b3'])
  })

  it('keeps lines with the same stamp in the order they arrived', () => {
    const at = '2026-11-29T10:00:00Z'
    expect(merge([{ id: 'x', ts: at }], [{ id: 'y', ts: at }, { id: 'z', ts: at }])).toEqual(['x', 'y', 'z'])
  })

  it('leaves a line with no time where it arrived, and moves nothing past it', () => {
    const lines = [{ id: 'a', ts: '2026-11-29T10:00:05Z' }, { id: 'raw' }]
    expect(merge(lines, [{ id: 'early', ts: '2026-11-29T10:00:01Z' }, { id: 'late' }])).toEqual(['a', 'raw', 'early', 'late'])
  })
})
