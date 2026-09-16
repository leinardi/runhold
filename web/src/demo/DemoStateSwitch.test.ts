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

import { afterEach, describe, expect, it, vi } from 'vitest'
import { flushPromises } from '@vue/test-utils'

import { makeQueryClient, mountWithQuery } from '@/test/mountQuery'
import { demoControllerLost, setDemoControllerLost } from './connectivity'
import DemoStateSwitch from './DemoStateSwitch.vue'

function mountSwitch(queryClient = makeQueryClient()) {
  return mountWithQuery(DemoStateSwitch, { attach: true, queryClient })
}

async function pick(wrapper: ReturnType<typeof mountSwitch>, name: RegExp) {
  await wrapper.get('button.demo-btn').trigger('keydown', { key: 'Enter' })
  await flushPromises()

  const item = [...document.body.querySelectorAll<HTMLElement>('[role="menuitemradio"]')]
    .find(el => name.test(el.textContent ?? ''))
  item!.click()
  await flushPromises()
}

describe('DemoStateSwitch', () => {
  afterEach(() => {
    setDemoControllerLost(false)
  })

  it('names itself and shows the healthy dot while connected', () => {
    const btn = mountSwitch().get('button.demo-btn')

    expect(btn.text()).toContain('Demo state')
    expect(btn.get('.demo-dot').classes()).not.toContain('demo-dot--bad')
  })

  it('shows the danger dot while the controller is simulated lost', async () => {
    const wrapper = mountSwitch()

    setDemoControllerLost(true)
    await flushPromises()

    expect(wrapper.get('button.demo-btn .demo-dot').classes()).toContain('demo-dot--bad')
  })

  it('switches connectivity from the menu', async () => {
    const wrapper = mountSwitch()

    await wrapper.get('button.demo-btn').trigger('keydown', { key: 'Enter' })
    await flushPromises()

    // The menu is portaled to <body>, outside the wrapper.
    const items = [...document.body.querySelectorAll<HTMLElement>('[role="menuitemradio"]')]
    expect(items.map(item => item.textContent)).toEqual([
      expect.stringContaining('Connected'),
      expect.stringContaining('Controller unreachable'),
    ])

    items[1]!.click()
    await flushPromises()

    expect(demoControllerLost.value).toBe(true)
  })

  // Queries that gave up while offline must be re-asked on recovery, or pages stay errored.
  it('invalidates queries when switching back to connected, and only then', async () => {
    const queryClient = makeQueryClient()
    const invalidate = vi.spyOn(queryClient, 'invalidateQueries')
    const wrapper = mountSwitch(queryClient)

    await pick(wrapper, /unreachable/)
    expect(invalidate).not.toHaveBeenCalled()

    await pick(wrapper, /^\s*Connected/)
    expect(demoControllerLost.value).toBe(false)
    expect(invalidate).toHaveBeenCalledTimes(1)
  })
})
