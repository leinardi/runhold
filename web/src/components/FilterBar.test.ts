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
import FilterBar from './FilterBar.vue'
import { makeTestI18n } from '@/test/i18n'

function mountBar(props: Record<string, unknown> = {}) {
  return mount(FilterBar, {
    props: { label: 'Filter nodes', shown: 3, total: 4, ...props },
    slots: { default: '<button class="probe">chip</button>' },
    global: { plugins: [makeTestI18n()] },
  })
}

describe('FilterBar', () => {
  it('names the control group', () => {
    expect(mountBar().get('[role="group"]').attributes('aria-label')).toBe('Filter nodes')
  })

  it('renders the caller controls', () => {
    expect(mountBar().find('.probe').exists()).toBe(true)
  })

  it('shows the tally', () => {
    expect(mountBar().get('.fb-count').text()).toBe('3 of 4')
  })

  it('names the unit when one is given', () => {
    expect(mountBar({ unit: 'events' }).get('.fb-count').text()).toBe('3 of 4 events')
  })

  // A tally that changes under the operator's own keystroke should reach a screen reader without
  // interrupting them.
  it('announces the tally politely', () => {
    expect(mountBar().get('.fb-count').attributes('aria-live')).toBe('polite')
  })

  // Absent rather than disabled: a Clear filters that clears nothing is worse than none at all.
  it('hides Clear filters until a control leaves its default', () => {
    expect(mountBar().find('.fb-clear').exists()).toBe(false)
    expect(mountBar({ dirty: true }).find('.fb-clear').exists()).toBe(true)
  })

  it('emits clear', async () => {
    const w = mountBar({ dirty: true })
    await w.get('.fb-clear').trigger('click')

    expect(w.emitted('clear')).toHaveLength(1)
  })

  // Sort is order, not narrowing: it leads the tail, apart from the facet run, and never makes the
  // bar dirty on its own — only the caller's filters do.
  it('renders the sort slot first in the tail', () => {
    const w = mount(FilterBar, {
      props: { label: 'Filter nodes', shown: 3, total: 4, dirty: true },
      slots: { sort: '<button class="sort-probe">Sort</button>' },
      global: { plugins: [makeTestI18n()] },
    })

    const tail = w.get('.fb-tail')
    expect(tail.element.firstElementChild?.classList.contains('sort-probe')).toBe(true)
  })

  it('shows no Clear filters just because a sort is present', () => {
    const w = mount(FilterBar, {
      props: { label: 'Filter nodes', shown: 4, total: 4 },
      slots: { sort: '<button class="sort-probe">Sort</button>' },
      global: { plugins: [makeTestI18n()] },
    })

    expect(w.find('.sort-probe').exists()).toBe(true)
    expect(w.find('.fb-clear').exists()).toBe(false)
  })
})
