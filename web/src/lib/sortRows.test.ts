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
import { sortResourceRows } from './sortRows'

const rows = [
  { name: 'b', usedBy: [1] },
  { name: 'a', usedBy: [1, 2, 3] },
  { name: 'c', usedBy: [] },
]

describe('sortResourceRows', () => {
  it('returns the rows untouched without a key or a direction', () => {
    expect(sortResourceRows(rows, null, 'asc')).toBe(rows)
    expect(sortResourceRows(rows, 'name', null)).toBe(rows)
  })

  it('orders "used by" on the count rather than the stringified array', () => {
    expect(sortResourceRows(rows, 'usedBy', 'asc').map((r) => r.name)).toEqual(['c', 'b', 'a'])
    expect(sortResourceRows(rows, 'usedBy', 'desc').map((r) => r.name)).toEqual(['a', 'b', 'c'])
  })

  it('orders any other column the way sortRows does', () => {
    expect(sortResourceRows(rows, 'name', 'asc').map((r) => r.name)).toEqual(['a', 'b', 'c'])
  })
})
