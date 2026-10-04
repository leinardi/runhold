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
// @vitest-environment node

import { describe, expect, it } from 'vitest'

import { compareStyles, type StyledElement } from './style.ts'

const base = {
  'font-size': '13px',
  'font-weight': '500',
  'line-height': '18px',
  color: 'rgba(0, 0, 0, 255)',
  'background-color': 'rgba(0, 0, 0, 0)',
  'padding-top': '4px',
  'padding-right': '8px',
  'padding-bottom': '4px',
  'padding-left': '8px',
  'column-gap': 'normal',
  'border-top-left-radius': '6px',
  'border-top-width': '0px',
  'border-top-color': 'rgba(10, 10, 10, 255)',
  width: '80.0px',
  height: '28.0px',
  display: 'inline-block',
}

const el = (props: Partial<typeof base>, extra: Partial<StyledElement> = {}): StyledElement => ({
  region: 'main',
  role: 'button',
  name: 'Restart',
  occurrence: 1,
  props: { ...base, ...props },
  ...extra,
})

describe('compareStyles', () => {
  it('reports a property that differs on a paired element', () => {
    expect(compareStyles([el({})], [el({ 'font-weight': '600' })], ['main'])).toEqual([
      { layer: 'style', path: 'main > button "Restart"', kind: 'font-weight', detail: '500 → 600' },
    ])
  })

  it('tolerates a pixel of layout difference', () => {
    expect(compareStyles([el({})], [el({ width: '80.9px', height: '27.2px' })], ['main'])).toEqual([])
    expect(compareStyles([el({})], [el({ width: '82.0px' })], ['main'])).toHaveLength(1)
  })

  it('ignores a border colour with no border and a gap outside flex and grid', () => {
    const vue = el({ 'border-top-color': 'rgba(200, 0, 0, 255)', 'column-gap': '8px' })
    expect(compareStyles([el({})], [vue], ['main'])).toEqual([])
    expect(compareStyles([el({ display: 'inline-flex' })], [{ ...vue, props: { ...vue.props, display: 'inline-flex' } }], ['main'])).toEqual([
      { layer: 'style', path: 'main > button "Restart"', kind: 'column-gap', detail: 'normal → 8px' },
    ])
  })

  it('pairs a link with a button and leaves unpaired elements to the content layer', () => {
    expect(compareStyles([el({})], [el({ 'font-weight': '600' }, { role: 'link' })], ['main'])).toHaveLength(1)
    expect(compareStyles([el({})], [el({}, { name: 'Stop' })], ['main'])).toEqual([])
  })

  it('compares only the regions the scenario asks for', () => {
    expect(compareStyles([el({}, { region: 'sidebar' })], [el({ color: 'red' }, { region: 'sidebar' })], ['main'])).toEqual([])
  })
})
