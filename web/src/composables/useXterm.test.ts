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

import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { defineComponent, h, ref } from 'vue'
import { mount } from '@vue/test-utils'
import { useXterm } from './useXterm'

const xtermMocks = vi.hoisted(() => ({
  instance: null as null | { cols: number; rows: number; dataHandler: ((d: string) => void) | null },
  open: vi.fn(),
  dispose: vi.fn(),
  fit: vi.fn(),
}))

vi.mock('@xterm/xterm', () => ({
  Terminal: class {
    cols = 80
    rows = 24
    dataHandler: ((d: string) => void) | null = null
    constructor() {
      xtermMocks.instance = this
    }
    loadAddon() {}
    open = xtermMocks.open
    dispose = xtermMocks.dispose
    onData(handler: (d: string) => void) {
      this.dataHandler = handler
    }
  },
}))

vi.mock('@xterm/addon-fit', () => ({
  FitAddon: class {
    fit = xtermMocks.fit
  },
}))

vi.mock('@xterm/xterm/css/xterm.css', () => ({}))

const observers: { cb: () => void; disconnect: ReturnType<typeof vi.fn> }[] = []

class MockResizeObserver {
  disconnect = vi.fn()
  constructor(public cb: () => void) {
    observers.push(this)
  }
  observe() {}
}

describe('useXterm', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    observers.length = 0
    vi.stubGlobal('ResizeObserver', MockResizeObserver)
  })

  afterEach(() => {
    vi.unstubAllGlobals()
  })

  function mountHost(onData = vi.fn(), onResize = vi.fn()) {
    let api!: ReturnType<typeof useXterm>
    const wrapper = mount(defineComponent({
      setup() {
        const el = ref<HTMLElement | null>(null)
        api = useXterm(el, { onData, onResize })
        return () => h('div', { ref: el })
      },
    }))
    return { wrapper, api: () => api, onData, onResize }
  }

  it('opens on mount, fits, and reports the first size', () => {
    const { api, onResize } = mountHost()

    expect(xtermMocks.open).toHaveBeenCalledOnce()
    expect(xtermMocks.fit).toHaveBeenCalledOnce()
    expect(onResize).toHaveBeenCalledWith(80, 24)
    expect(api().size()).toEqual({ cols: 80, rows: 24 })
  })

  it('reports a resize only when the size changed', () => {
    const { onResize } = mountHost()

    observers[0]!.cb()
    expect(onResize).toHaveBeenCalledTimes(1)

    xtermMocks.instance!.cols = 100
    observers[0]!.cb()
    expect(onResize).toHaveBeenLastCalledWith(100, 24)
    expect(onResize).toHaveBeenCalledTimes(2)
  })

  it('forwards terminal data', () => {
    const { onData } = mountHost()

    xtermMocks.instance!.dataHandler!('ls\r')

    expect(onData).toHaveBeenCalledWith('ls\r')
  })

  it('leaves teardown to the caller: nothing is disposed until it asks', () => {
    const { wrapper, api } = mountHost()

    api().stopObserving()
    expect(observers[0]!.disconnect).toHaveBeenCalledOnce()
    expect(xtermMocks.dispose).not.toHaveBeenCalled()

    api().dispose()
    expect(xtermMocks.dispose).toHaveBeenCalledOnce()

    wrapper.unmount()
    expect(xtermMocks.dispose).toHaveBeenCalledOnce()
  })
})
