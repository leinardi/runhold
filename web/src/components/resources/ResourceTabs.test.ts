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

import { mount } from '@vue/test-utils'
import { afterEach, describe, expect, it } from 'vitest'
import ResourceTabs from './ResourceTabs.vue'
import { i18n } from '@/i18n'
import { RES_TAB_IDS, type ResTab } from '@/pages/resources/kinds'

const counts = Object.fromEntries(RES_TAB_IDS.map((tab) => [tab, 1])) as Record<ResTab, number>

function mountTabs(active: ResTab) {
  const wrapper = mount(ResourceTabs, {
    props: { active, counts, 'onChange': (tab: ResTab) => wrapper.setProps({ active: tab }) },
    global: { plugins: [i18n] },
    attachTo: document.body,
  })
  return wrapper
}

// QA-208: the tablist pattern. One Tab stop, the arrow keys move between tabs and open each.
describe('ResourceTabs', () => {
  afterEach(() => { document.body.innerHTML = '' })

  it('is one Tab stop: only the active tab is in the Tab order', () => {
    const wrapper = mountTabs(RES_TAB_IDS[1]!)
    const tabs = wrapper.findAll('[role="tab"]')

    expect(tabs.map((tab) => tab.attributes('tabindex'))).toEqual(RES_TAB_IDS.map((_, at) => (at === 1 ? '0' : '-1')))
    wrapper.unmount()
  })

  it.each([
    ['ArrowRight', 0, 1],
    ['ArrowLeft', 0, RES_TAB_IDS.length - 1],
    ['End', 0, RES_TAB_IDS.length - 1],
    ['Home', 2, 0],
  ])('%s from tab %i opens and focuses tab %i', async (key, from, to) => {
    const wrapper = mountTabs(RES_TAB_IDS[from]!)

    await wrapper.findAll('[role="tab"]')[from]!.trigger('keydown', { key })
    await wrapper.vm.$nextTick()

    expect(wrapper.emitted('change')?.at(-1)).toEqual([RES_TAB_IDS[to]])
    expect(document.activeElement).toBe(wrapper.findAll('[role="tab"]')[to]!.element)
    wrapper.unmount()
  })
})
