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
import { countedOptions, facetOptions } from './facets'

type Row = { node?: string | null; role: string }

describe('facetOptions', () => {
  it('counts each value and sorts by label', () => {
    const rows: Row[] = [
      { node: 'pollux', role: 'worker' },
      { node: 'castor', role: 'manager' },
      { node: 'pollux', role: 'worker' },
    ]

    expect(facetOptions(rows, (r) => r.node)).toEqual([
      { value: 'castor', label: 'castor', count: 1 },
      { value: 'pollux', label: 'pollux', count: 2 },
    ])
  })

  // A value with no rows must never reach the menu: offering a filter that can only return an
  // empty list is a dead end the operator has to back out of.
  it('omits values that no row carries', () => {
    const rows: Row[] = [{ role: 'worker' }, { role: 'worker' }]

    expect(facetOptions(rows, (r) => r.role).map((o) => o.value)).toEqual(['worker'])
  })

  // "Has no value" is a distinct choice a caller adds deliberately (Workloads' "No project"),
  // never an automatic facet entry — an empty string is not a name.
  it('skips rows with a null, undefined or empty value', () => {
    const rows: Row[] = [
      { node: null, role: 'a' },
      { node: undefined, role: 'a' },
      { node: '', role: 'a' },
      { node: 'castor', role: 'a' },
    ]

    expect(facetOptions(rows, (r) => r.node)).toEqual([
      { value: 'castor', label: 'castor', count: 1 },
    ])
  })

  it('labels through the formatter while keeping the raw value', () => {
    const rows: Row[] = [{ node: 'n1abc', role: 'a' }]

    expect(facetOptions(rows, (r) => r.node, (id) => `node-${id}`)).toEqual([
      { value: 'n1abc', label: 'node-n1abc', count: 1 },
    ])
  })

  it('returns nothing for an empty row set', () => {
    expect(facetOptions([], (r: Row) => r.node)).toEqual([])
  })
})

describe('countedOptions', () => {
  it('maps server counts to labelled options', () => {
    expect(
      countedOptions([{ value: 'edge', count: 3 }], '', (value) => value.toUpperCase()),
    ).toEqual([{ value: 'edge', label: 'EDGE', count: 3 }])
  })

  // The chip names its value from this list; dropping the chosen value would leave it reading
  // "All groups" over a list that is still narrowed to that group.
  it('keeps the chosen value when the other filters leave it no rows', () => {
    expect(countedOptions([{ value: 'edge', count: 3 }], 'core')).toEqual([
      { value: 'core', label: 'core', count: 0 },
      { value: 'edge', label: 'edge', count: 3 },
    ])
  })

  it('offers the chosen value without a count before anything has loaded', () => {
    expect(countedOptions(undefined, 'core')).toEqual([{ value: 'core', label: 'core' }])
  })
})
