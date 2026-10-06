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
import { mount } from '@vue/test-utils'
import { h } from 'vue'
import BlockedBtn from './BlockedBtn.vue'

function mountBlocked(reason?: string) {
  return mount(BlockedBtn, {
    props: { reason },
    slots: {
      default: (slot: { describedBy?: string }) =>
        h('button', { 'aria-disabled': 'true', 'aria-describedby': slot.describedBy }, 'Restart'),
    },
  })
}

describe('BlockedBtn', () => {
  // The reason is in the DOM before any hover, so a screen reader reads it with the control.
  it('keeps the reason in the DOM as the tooltip the control is described by', () => {
    const wrapper = mountBlocked('Agent offline — action unavailable')

    const tip = wrapper.find('[role="tooltip"]')
    expect(tip.text()).toBe('Agent offline — action unavailable')
    expect(wrapper.find('button').attributes('aria-describedby')).toBe(tip.attributes('id'))
  })

  it('renders no tooltip and describes nothing when there is no reason', () => {
    const wrapper = mountBlocked()

    expect(wrapper.find('[role="tooltip"]').exists()).toBe(false)
    expect(wrapper.find('button').attributes('aria-describedby')).toBeUndefined()
  })
})
