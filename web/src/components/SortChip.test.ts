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
import { mount } from '@vue/test-utils'
import SortChip from './SortChip.vue'
import { makeTestI18n } from '@/test/i18n'

const OPTIONS = [
  { value: 'attention', label: 'Attention first' },
  { value: 'name', label: 'Name A–Z' },
]

function mountChip(modelValue = 'attention', props: { label?: string } = { label: 'Sort nodes' }) {
  return mount(SortChip, {
    props: { ...props, options: OPTIONS, modelValue },
    global: { plugins: [makeTestI18n()], stubs: { teleport: true } },
  })
}

describe('SortChip', () => {
  it('shows the chosen order', () => {
    expect(mountChip('name').get('.sort-chip').text()).toContain('Name A–Z')
  })

  // A grid is always in some order, so an unknown value reads as the default rather than a blank.
  it('falls back to the first option for an unknown value', () => {
    expect(mountChip('vanished').get('.sort-chip').text()).toContain('Attention first')
  })

  it('names what it sorts and the current order for a screen reader', () => {
    expect(mountChip('name').get('.sort-chip').attributes('aria-label')).toBe('Sort nodes: Name A–Z')
  })

  it('defaults its accessible name to a bare Sort', () => {
    expect(mountChip('name', {}).get('.sort-chip').attributes('aria-label')).toBe('Sort: Name A–Z')
  })

  // A sort is always set; taking the selected treatment would make it read as an active filter.
  it('has no active state', () => {
    const classes = mountChip('name').get('.sort-chip').classes()
    expect(classes).toEqual(['sort-chip'])
  })
})
