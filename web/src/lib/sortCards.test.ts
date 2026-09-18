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
import { cmpName, sortCards, type SortSpec } from './sortCards'

interface Row { name: string; tier: number; n: number | null }

const rows: Row[] = [
  { name: 'web-10', tier: 1, n: 3 },
  { name: 'web-2', tier: 1, n: null },
  { name: 'api', tier: 0, n: 1 },
  { name: 'Cache', tier: 2, n: 3 },
]
const name = (r: Row) => r.name

describe('cmpName', () => {
  it('orders numerically and case-insensitively', () => {
    expect(['web-10', 'web-2', 'Api', 'api2'].sort(cmpName)).toEqual(['Api', 'api2', 'web-2', 'web-10'])
  })

  it('treats null as empty', () => {
    expect(cmpName(null, 'a')).toBeLessThan(0)
  })
})

describe('sortCards', () => {
  it('sorts by name when the spec has neither tier nor key', () => {
    expect(sortCards(rows, {}, name).map(name)).toEqual(['api', 'Cache', 'web-2', 'web-10'])
  })

  it('buckets by tier and breaks ties by name', () => {
    const spec: SortSpec<Row> = { tier: (r) => r.tier }
    expect(sortCards(rows, spec, name).map(name)).toEqual(['api', 'web-2', 'web-10', 'Cache'])
  })

  it('applies dir to the key and keeps unknown values last', () => {
    const asc: SortSpec<Row> = { key: (r) => r.n }
    const desc: SortSpec<Row> = { key: (r) => r.n, dir: -1 }
    expect(sortCards(rows, asc, name).map(name)).toEqual(['api', 'Cache', 'web-10', 'web-2'])
    expect(sortCards(rows, desc, name).map(name)).toEqual(['Cache', 'web-10', 'api', 'web-2'])
  })

  it('compares string keys with the name collation', () => {
    const spec: SortSpec<Row> = { key: (r) => (r.name === 'api' ? undefined : r.name.toUpperCase()) }
    expect(sortCards(rows, spec, name).map(name)).toEqual(['Cache', 'web-2', 'web-10', 'api'])
  })

  it('does not mutate its input', () => {
    const copy = [...rows]
    sortCards(rows, { tier: (r) => r.tier }, name)
    expect(rows).toEqual(copy)
  })
})
