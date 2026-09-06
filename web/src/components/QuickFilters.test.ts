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
import QuickFilters from './QuickFilters.vue'

const OPTIONS = [
  { value: 'all', label: 'All', count: 14 },
  { value: 'attention', label: 'Needs attention', count: 2 },
  { value: 'updates', label: 'Updates available', count: 3 },
]

function mountAxis(modelValue = 'all') {
  return mount(QuickFilters, { props: { label: 'Workload state', options: OPTIONS, modelValue } })
}

describe('QuickFilters', () => {
  it('is one radiogroup with a radio per value', () => {
    const w = mountAxis()

    expect(w.get('[role="radiogroup"]').attributes('aria-label')).toBe('Workload state')
    expect(w.findAll('[role="radio"]')).toHaveLength(3)
  })

  it('marks only the selected value as checked', () => {
    const checked = mountAxis('attention')
      .findAll('[role="radio"]')
      .map((r) => r.attributes('aria-checked'))

    expect(checked).toEqual(['false', 'true', 'false'])
  })

  it('renders each value with its count', () => {
    expect(mountAxis().findAll('[role="radio"]')[1]!.text()).toContain('Needs attention')
    expect(mountAxis().findAll('[role="radio"]')[1]!.text()).toContain('2')
  })

  it('emits the value on click', async () => {
    const w = mountAxis()
    await w.findAll('[role="radio"]')[2]!.trigger('click')

    expect(w.emitted('update:modelValue')).toEqual([['updates']])
  })

  // Roving tabindex: exactly one radio is in the tab order, so the axis is a single tab stop and
  // the arrows move within it — the group element itself is never focusable.
  it('keeps exactly one radio in the tab order', () => {
    const tabindexes = mountAxis('updates')
      .findAll('[role="radio"]')
      .map((r) => r.attributes('tabindex'))

    expect(tabindexes).toEqual(['-1', '-1', '0'])
    expect(mountAxis().get('[role="radiogroup"]').attributes('tabindex')).toBeUndefined()
  })

  // Selection follows focus, so arrowing across the axis applies each filter as it is reached
  // rather than making the operator confirm every step.
  it('arrow keys move the selection and wrap', async () => {
    const w = mountAxis('all')
    await w.findAll('[role="radio"]')[0]!.trigger('keydown', { key: 'ArrowRight' })
    expect(w.emitted('update:modelValue')).toEqual([['attention']])

    const back = mountAxis('all')
    await back.findAll('[role="radio"]')[0]!.trigger('keydown', { key: 'ArrowLeft' })
    expect(back.emitted('update:modelValue')).toEqual([['updates']])
  })

  it('Home and End jump to the ends', async () => {
    const home = mountAxis('updates')
    await home.findAll('[role="radio"]')[2]!.trigger('keydown', { key: 'Home' })
    expect(home.emitted('update:modelValue')).toEqual([['all']])

    const end = mountAxis('all')
    await end.findAll('[role="radio"]')[0]!.trigger('keydown', { key: 'End' })
    expect(end.emitted('update:modelValue')).toEqual([['updates']])
  })

  it('ignores keys that are not axis navigation', async () => {
    const w = mountAxis()
    await w.findAll('[role="radio"]')[0]!.trigger('keydown', { key: 'a' })

    expect(w.emitted('update:modelValue')).toBeUndefined()
  })

  it('omits the count when an option has none', () => {
    const w = mount(QuickFilters, {
      props: { label: 'x', options: [{ value: 'a', label: 'A' }], modelValue: 'a' },
    })

    expect(w.find('.n').exists()).toBe(false)
  })
})
