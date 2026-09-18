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
import { flushPromises } from '@vue/test-utils'
import { defineComponent, h } from 'vue'
import DetailMoreBtn from './DetailMoreBtn.vue'
import DropdownMenu from '@/components/ui/dropdown-menu/DropdownMenu.vue'
import DropdownMenuContent from '@/components/ui/dropdown-menu/DropdownMenuContent.vue'
import DropdownMenuItem from '@/components/ui/dropdown-menu/DropdownMenuItem.vue'
import { mountWithI18n } from '@/test/mount'

// The shape the detail pages write: the button lives inside the menu root, reaching it through
// Reka's context rather than being handed to it as a slot.
const Host = defineComponent({
  setup() {
    return () => h(DropdownMenu, null, {
      default: () => [
        h(DetailMoreBtn, { label: 'More actions for api' }),
        h(DropdownMenuContent, null, { default: () => h(DropdownMenuItem, null, { default: () => 'Remove' }) }),
      ],
    })
  },
})

describe('DetailMoreBtn', () => {
  // It sits at the end of a row of ActionBtns and has to read as one of them. The regression it
  // guards is the one that shipped: the trigger was a bare <button> carrying the console UI kit's
  // class names, which have no counterpart in web/ — so it rendered as unstyled text.
  it('is a secondary button carrying the icon, not a bare element', () => {
    const wrapper = mountWithI18n(Host, { attach: true })
    const btn = wrapper.get('button')

    expect(btn.classes()).toContain('dl-btn')
    expect(btn.classes()).toContain('dl-btn-secondary')
    expect(btn.find('svg').exists()).toBe(true)

    wrapper.unmount()
  })

  // An icon-only control names itself for pointer users through the native title and for
  // assistive tech through the label. Both read the same string the page passes. The title is
  // not a Reka Tooltip on purpose — see the component header.
  it('names itself for assistive tech and for a pointer', () => {
    const wrapper = mountWithI18n(Host, { attach: true })
    const btn = wrapper.get('button')

    expect(btn.attributes('aria-label')).toBe('More actions for api')
    expect(btn.attributes('title')).toBe('More actions for api')

    wrapper.unmount()
  })

  it('opens the menu on click', async () => {
    const wrapper = mountWithI18n(Host, { attach: true })

    await wrapper.get('button').trigger('click')
    await flushPromises()

    expect(document.body.textContent).toContain('Remove')

    wrapper.unmount()
  })
})
