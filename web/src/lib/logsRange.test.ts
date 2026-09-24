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

import { describe, it, expect } from 'vitest'
import { describeLogsRange } from './logsRange'

const t = (key: string) => `<${key}>`

describe('describeLogsRange', () => {
  const from = new Date('2026-01-01T00:00:00Z')
  const to = new Date('2026-01-01T01:00:00Z')

  it('names a preset', () => {
    expect(describeLogsRange({ from, to }, '1h', t)).toBe('<drawer.range.preset1h>')
  })

  it('calls no window all time', () => {
    expect(describeLogsRange(null, null, t)).toBe('<drawer.range.allTime>')
    expect(describeLogsRange({ from, to: null }, '1h', t)).toBe('<drawer.range.allTime>')
  })

  it('names a custom window by its two ends', () => {
    expect(describeLogsRange({ from, to }, null, t)).toMatch(/^[^<]+ -> [^<]+$/)
  })
})
