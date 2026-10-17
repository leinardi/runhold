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
import { flushPromises, mount } from '@vue/test-utils'
import FacetChip from './FacetChip.vue'

const OPTIONS = [
  { value: 'castor', label: 'castor', count: 4 },
  { value: 'pollux', label: 'pollux', count: 2 },
]

function mountChip(modelValue = '') {
  return mount(FacetChip, {
    props: { label: 'Node', allLabel: 'All nodes', options: OPTIONS, modelValue },
    global: { stubs: { teleport: true } },
  })
}

describe('FacetChip', () => {
  // The chip has to say what it is doing to the list: a narrowed list whose filter is invisible is
  // how an operator ends up wondering where the other rows went.
  it('shows the facet name while unset', () => {
    expect(mountChip().get('.facet-chip').text()).toContain('All nodes')
  })

  it('shows the chosen value once set', () => {
    expect(mountChip('pollux').get('.facet-chip').text()).toContain('pollux')
  })

  it('turns selected only when a value is chosen', () => {
    expect(mountChip().get('.facet-chip').classes()).not.toContain('facet-chip--active')
    expect(mountChip('pollux').get('.facet-chip').classes()).toContain('facet-chip--active')
  })

  it('names both the facet and its current value for a screen reader', () => {
    expect(mountChip().get('.facet-chip').attributes('aria-label')).toBe('Node: All nodes')
    expect(mountChip('castor').get('.facet-chip').attributes('aria-label')).toBe('Node: castor')
  })

  // The reset entry is named like every other item, by a label of its own (QA-49).
  it('names the reset entry by its label', async () => {
    const wrapper = mount(FacetChip, {
      props: { label: 'Node', allLabel: 'All nodes', options: OPTIONS, modelValue: '' },
      attachTo: document.body,
    })
    await wrapper.get('.facet-chip').trigger('keydown', { key: 'ArrowDown' })
    await flushPromises()

    const items = Array.from(document.querySelectorAll<HTMLElement>('[role="menuitemradio"]'))
    expect(items.map((item) => item.querySelector('.fc-label')?.textContent)).toEqual(['All nodes', 'castor', 'pollux'])
    expect(items[0]!.textContent?.trim()).toBe('All nodes')
    wrapper.unmount()
  })

  // A value the menu no longer offers (a deleted project, an offline node, restored from a URL) is
  // still narrowing the list, so the chip has to say so rather than claim "All".
  it('names a value the menu does not offer and stays selected', () => {
    const chip = mountChip('vanished').get('.facet-chip')
    expect(chip.text()).toContain('vanished')
    expect(chip.text()).not.toContain('All nodes')
    expect(chip.classes()).toContain('facet-chip--active')
    expect(chip.attributes('aria-label')).toBe('Node: vanished')
  })
})
