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
import { effectScope, nextTick } from 'vue'
import {
  PANEL_HEIGHT_DEFAULT,
  PANEL_HEIGHT_MIN,
  PANEL_HEIGHT_STEP,
  PANEL_PAGE_MIN,
  PANEL_SPLIT_MIN,
  useRuntimePanelGeometry,
} from './useRuntimePanelGeometry'
import { stubViewport } from '@/test/viewport'

// A ResizeObserver the test drives by hand: resize() changes the workspace and notifies.
const observers: FakeResizeObserver[] = []

class FakeResizeObserver {
  constructor(private readonly callback: () => void) {
    observers.push(this)
  }

  observe = vi.fn()
  disconnect = vi.fn()

  fire() {
    this.callback()
  }
}

function workspaceOf(height: number) {
  const el = document.createElement('div')
  let current = height
  el.getBoundingClientRect = () => ({ height: current } as DOMRect)

  return {
    el,
    resize(next: number) {
      current = next
      observers.forEach((observer) => observer.fire())
    },
  }
}

function mount(height: number) {
  const workspace = workspaceOf(height)
  const scope = effectScope()
  const geometry = scope.run(() => useRuntimePanelGeometry(workspace.el))!

  return { geometry, workspace, scope }
}

function key(name: string): KeyboardEvent {
  return new KeyboardEvent('keydown', { key: name, cancelable: true })
}

describe('useRuntimePanelGeometry', () => {
  beforeEach(() => {
    observers.length = 0
    window.sessionStorage.clear()
    vi.stubGlobal('ResizeObserver', FakeResizeObserver)
    stubViewport(false)
  })

  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('derives the split threshold from the panel and page minimums', () => {
    expect(PANEL_SPLIT_MIN).toBe(PANEL_HEIGHT_MIN + PANEL_PAGE_MIN)
    expect(PANEL_SPLIT_MIN).toBe(440)
  })

  it('splits at exactly 440px and forces full screen at 439px', () => {
    const { geometry: split } = mount(440)
    expect(split.forcedFull.value).toBe(false)
    expect(split.forcedReason.value).toBeNull()

    const { geometry: short } = mount(439)
    expect(short.forcedFull.value).toBe(true)
    expect(short.forcedReason.value).toBe('short')
  })

  it('forces full screen on a compact viewport whatever the height', () => {
    stubViewport(true)
    const { geometry } = mount(900)

    expect(geometry.forcedFull.value).toBe(true)
    expect(geometry.forcedReason.value).toBe('phone')
  })

  it('opens at the default height and clamps it as the workspace changes', async () => {
    const { geometry, workspace } = mount(1000)
    expect(geometry.applied.value).toBe(PANEL_HEIGHT_DEFAULT)

    // 500 - 240 leaves 260 for the panel.
    workspace.resize(500)
    await nextTick()
    expect(geometry.applied.value).toBe(260)
    expect(geometry.maxHeight.value).toBe(260)

    workspace.resize(300)
    await nextTick()
    expect(geometry.forcedFull.value).toBe(true)
    expect(geometry.applied.value).toBe(PANEL_HEIGHT_MIN)

    // The chosen height survives the squeeze.
    workspace.resize(1000)
    await nextTick()
    expect(geometry.applied.value).toBe(PANEL_HEIGHT_DEFAULT)
  })

  it('moves by one step on the arrow keys and resets on Home, Enter and double-click', () => {
    const { geometry } = mount(1000)

    const up = key('ArrowUp')
    geometry.onHandleKey(up)
    expect(up.defaultPrevented).toBe(true)
    expect(geometry.applied.value).toBe(PANEL_HEIGHT_DEFAULT + PANEL_HEIGHT_STEP)

    geometry.onHandleKey(key('ArrowDown'))
    geometry.onHandleKey(key('ArrowDown'))
    expect(geometry.applied.value).toBe(PANEL_HEIGHT_DEFAULT - PANEL_HEIGHT_STEP)

    geometry.onHandleKey(key('Home'))
    expect(geometry.applied.value).toBe(PANEL_HEIGHT_DEFAULT)

    geometry.onHandleKey(key('ArrowUp'))
    geometry.onHandleKey(key('Enter'))
    expect(geometry.applied.value).toBe(PANEL_HEIGHT_DEFAULT)

    geometry.onHandleKey(key('ArrowUp'))
    geometry.reset()
    expect(geometry.applied.value).toBe(PANEL_HEIGHT_DEFAULT)

    const other = key('a')
    geometry.onHandleKey(other)
    expect(other.defaultPrevented).toBe(false)
  })

  it('never steps past the minimum or the maximum', () => {
    const { geometry } = mount(500)

    for (let i = 0; i < 20; i++) geometry.onHandleKey(key('ArrowUp'))
    expect(geometry.applied.value).toBe(260)

    for (let i = 0; i < 20; i++) geometry.onHandleKey(key('ArrowDown'))
    expect(geometry.applied.value).toBe(PANEL_HEIGHT_MIN)
  })

  it('grows while the top edge is dragged up and stops on pointerup', () => {
    const { geometry } = mount(1000)

    geometry.startDrag(new PointerEvent('pointerdown', { clientY: 600, cancelable: true }))
    expect(geometry.dragging.value).toBe(true)

    window.dispatchEvent(new PointerEvent('pointermove', { clientY: 500 }))
    expect(geometry.applied.value).toBe(PANEL_HEIGHT_DEFAULT + 100)

    window.dispatchEvent(new PointerEvent('pointerup'))
    expect(geometry.dragging.value).toBe(false)

    window.dispatchEvent(new PointerEvent('pointermove', { clientY: 100 }))
    expect(geometry.applied.value).toBe(PANEL_HEIGHT_DEFAULT + 100)
  })

  it('remembers the height for the session', () => {
    const first = mount(1000)
    first.geometry.onHandleKey(key('ArrowUp'))
    first.scope.stop()

    const second = mount(1000)
    expect(second.geometry.applied.value).toBe(PANEL_HEIGHT_DEFAULT + PANEL_HEIGHT_STEP)
  })

  it('still works when session storage throws', () => {
    vi.spyOn(Storage.prototype, 'getItem').mockImplementation(() => { throw new Error('denied') })
    vi.spyOn(Storage.prototype, 'setItem').mockImplementation(() => { throw new Error('denied') })

    const { geometry } = mount(1000)
    expect(geometry.applied.value).toBe(PANEL_HEIGHT_DEFAULT)
    geometry.onHandleKey(key('ArrowUp'))
    expect(geometry.applied.value).toBe(PANEL_HEIGHT_DEFAULT + PANEL_HEIGHT_STEP)

    vi.restoreAllMocks()
  })

  it('stops observing when its scope ends', () => {
    const { scope } = mount(1000)
    const [observer] = observers

    scope.stop()
    expect(observer!.disconnect).toHaveBeenCalled()
  })
})
