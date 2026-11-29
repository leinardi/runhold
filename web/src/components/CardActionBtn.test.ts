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


import { afterEach, describe, expect, it } from 'vitest'
import { h, nextTick, ref } from 'vue'
import { flushPromises, mount } from '@vue/test-utils'
import { RotateCw } from '@lucide/vue'
import CardActionBtn from './CardActionBtn.vue'

describe('CardActionBtn', () => {
  afterEach(() => { document.body.innerHTML = '' })

  // QA-180: a confirmed Restart puts the service in a rollout, which blocks the button, and the
  // block swaps the focused button for another element.
  it('hands focus to the card overflow trigger when blocking takes its focused button away', async () => {
    const blocked = ref(false)
    const wrapper = mount({
      render: () => h('article', { 'data-shortcut-row': 'w1' }, [
        h(CardActionBtn, { label: 'Restart', icon: RotateCw, blocked: blocked.value, reason: 'Rolling out' }),
        h('button', { id: 'ovf', 'aria-haspopup': 'menu' }, '⋯'),
      ]),
    }, { attachTo: document.body })
    ;(wrapper.get('button[aria-label="Restart"]').element as HTMLElement).focus()

    blocked.value = true
    await nextTick()
    await flushPromises()

    expect(document.activeElement).toBe(document.getElementById('ovf'))
    wrapper.unmount()
  })

  it('leaves focus alone when the button that was blocked did not have it', async () => {
    const blocked = ref(false)
    const wrapper = mount({
      render: () => h('article', { 'data-shortcut-row': 'w1' }, [
        h(CardActionBtn, { label: 'Restart', icon: RotateCw, blocked: blocked.value }),
        h('button', { id: 'logs' }, 'Logs'),
        h('button', { id: 'ovf', 'aria-haspopup': 'menu' }, '⋯'),
      ]),
    }, { attachTo: document.body })
    document.getElementById('logs')!.focus()

    blocked.value = true
    await nextTick()
    await flushPromises()

    expect(document.activeElement).toBe(document.getElementById('logs'))
    wrapper.unmount()
  })
})
