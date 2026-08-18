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

import { describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import { defineComponent, h } from 'vue'
import UpdateBadge from './UpdateBadge.vue'
import { makeTestI18n } from '@/test/i18n'

// WorkloadCard.vue and ContainerCard.vue wrap their whole card in role="button" with @click and
// @keydown handlers that navigate to the detail page on click, Enter, or Space. UpdateBadge is a
// focusable, hover/focus-activated tooltip trigger nested inside those cards — without its own
// propagation guard, a keyboard user pressing Enter/Space to read the tooltip (or a mouse user
// just clicking it) would instead navigate away.
function mountBadgeInsideCard() {
  const navigate = vi.fn()

  const Card = defineComponent({
    setup() {
      function onKeydown(evt: KeyboardEvent) {
        if (evt.key === 'Enter' || evt.key === ' ') {
          evt.preventDefault()
          navigate()
        }
      }

      return () => h(
        'div',
        { role: 'button', tabindex: 0, onClick: navigate, onKeydown },
        [h(UpdateBadge, {
          updateStatus: 'no-credential',
          reason: 'no credential configured for "ghcr.io"',
        })],
      )
    },
  })

  const wrapper = mount(Card, { global: { plugins: [makeTestI18n()] } })

  return { wrapper, navigate }
}

describe('UpdateBadge event propagation inside a clickable card', () => {
  it('does not trigger card navigation on click', async () => {
    const { wrapper, navigate } = mountBadgeInsideCard()

    await wrapper.find('.update-badge').trigger('click')

    expect(navigate).not.toHaveBeenCalled()
  })

  it('does not trigger card navigation on Enter', async () => {
    const { wrapper, navigate } = mountBadgeInsideCard()

    await wrapper.find('.update-badge').trigger('keydown', { key: 'Enter' })

    expect(navigate).not.toHaveBeenCalled()
  })

  it('does not trigger card navigation on Space', async () => {
    const { wrapper, navigate } = mountBadgeInsideCard()

    await wrapper.find('.update-badge').trigger('keydown', { key: ' ' })

    expect(navigate).not.toHaveBeenCalled()
  })

  // A focusable element with no native button semantics still gets the browser's default
  // Space-scrolls-the-page behavior unless preventDefault() is called — stopPropagation alone
  // (which is all Enter needs, since Enter has no such default action) is not enough for Space.
  // vue-test-utils' trigger() doesn't hand back the dispatched event, so dispatch one directly.
  it('prevents the default Space action (page scroll)', () => {
    const { wrapper } = mountBadgeInsideCard()

    const evt = new KeyboardEvent('keydown', { key: ' ', cancelable: true, bubbles: true })
    wrapper.find('.update-badge').element.dispatchEvent(evt)

    expect(evt.defaultPrevented).toBe(true)
  })
})
