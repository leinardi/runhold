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

import { nextTick } from 'vue'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import TableScrollWrap from './TableScrollWrap.vue'

describe('TableScrollWrap', () => {
  let resizeCallback: ResizeObserverCallback
  const observe = vi.fn()
  const disconnect = vi.fn()

  beforeEach(() => {
    observe.mockClear()
    disconnect.mockClear()
    vi.stubGlobal('ResizeObserver', class {
      constructor(callback: ResizeObserverCallback) {
        resizeCallback = callback
      }

      observe = observe
      disconnect = disconnect
    })
  })

  afterEach(() => vi.unstubAllGlobals())

  it('shows the pinned-column shadow only while content remains to the right', async () => {
    const wrapper = mount(TableScrollWrap, { slots: { default: '<table />' } })
    const wrap = wrapper.get('.tbl-wrap')
    const el = wrap.element as HTMLDivElement

    Object.defineProperties(el, {
      clientWidth: { configurable: true, value: 100 },
      scrollWidth: { configurable: true, value: 300 },
      scrollLeft: { configurable: true, writable: true, value: 0 },
    })

    await wrap.trigger('scroll')
    expect(wrap.classes()).toContain('show-pin-shadow')

    el.scrollLeft = 200
    await wrap.trigger('scroll')
    expect(wrap.classes()).not.toContain('show-pin-shadow')
  })

  it('recalculates the shadow when the wrapper resizes and disconnects on unmount', async () => {
    const wrapper = mount(TableScrollWrap, { slots: { default: '<table />' } })
    const wrap = wrapper.get('.tbl-wrap')
    const el = wrap.element as HTMLDivElement

    Object.defineProperties(el, {
      clientWidth: { configurable: true, value: 100 },
      scrollWidth: { configurable: true, value: 300 },
      scrollLeft: { configurable: true, writable: true, value: 0 },
    })

    resizeCallback([], {} as ResizeObserver)
    await nextTick()

    expect(observe).toHaveBeenCalledWith(el)
    expect(wrap.classes()).toContain('show-pin-shadow')

    wrapper.unmount()
    expect(disconnect).toHaveBeenCalledOnce()
  })
})
