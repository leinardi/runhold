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

import { afterEach, describe, it, expect } from 'vitest'
import { defineComponent, h, nextTick, ref } from 'vue'
import { flushPromises } from '@vue/test-utils'
import { useLogScrollPin, type LogLiveEdge } from '@/composables/useLogScrollPin'
import { mountWithI18n } from '@/test/mount'

// jsdom lays nothing out, so the view's geometry is set by hand: 1000px of lines in a 200px view,
// one line being 20px. The view is attached to the document: jsdom, as the CSSOM spec says, computes
// no style for a detached element, so its line height would read as empty.
const LINE = 20
const CONTENT = 1000
const VIEWPORT = 200
const BOTTOM = CONTENT - VIEWPORT

const mounted: Array<{ unmount: () => void }> = []

afterEach(() => {
  for (const wrapper of mounted.splice(0)) wrapper.unmount()
})

function mountPin(initial: { live?: boolean; edge?: LogLiveEdge } = {}) {
  const live = ref(initial.live ?? true)
  const newest = ref(0)
  const restart = ref(0)
  const edge = ref<LogLiveEdge>(initial.edge ?? 'bottom')
  const view = ref<HTMLElement | null>(null)
  let pin!: ReturnType<typeof useLogScrollPin>

  const wrapper = mountWithI18n(defineComponent({
    setup() {
      pin = useLogScrollPin(view, { live, newest, restart, edge })
      return () => h('div', { ref: view, style: { lineHeight: `${LINE}px` } })
    },
  }), { attach: true })
  mounted.push(wrapper)

  const el = view.value!
  Object.defineProperty(el, 'scrollHeight', { configurable: true, get: () => CONTENT })
  Object.defineProperty(el, 'clientHeight', { configurable: true, get: () => VIEWPORT })

  // What the browser does once the view has moved: report the scroll, a frame later.
  function scrollTo(top: number) {
    el.scrollTop = top
    el.dispatchEvent(new Event('scroll'))
  }

  return { el, pin, live, newest, restart, edge, scrollTo }
}

describe('useLogScrollPin', () => {
  it('snaps to the bottom on a new line while live and pinned', async () => {
    const { el, newest } = mountPin()

    newest.value++
    await nextTick()

    expect(el.scrollTop).toBe(CONTENT)
  })

  it('counts a view within one line of the edge as pinned, and one further as not', () => {
    const { pin, scrollTo } = mountPin()

    scrollTo(BOTTOM - LINE)
    expect(pin.pinned.value).toBe(true)

    scrollTo(BOTTOM - LINE - 1)
    expect(pin.pinned.value).toBe(false)
  })

  // The operator scrolled up to read: a new line must not take the view away from it.
  it('leaves a view scrolled away from the edge where it is', async () => {
    const { el, newest, scrollTo } = mountPin()

    scrollTo(100)
    newest.value++
    await nextTick()

    expect(el.scrollTop).toBe(100)
  })

  // A line that lands between the operator's wheel and the browser's scroll event must not undo
  // the scroll: the wheel itself is the intent.
  it('unpins on a wheel toward history before any scroll event, and a new line leaves the view', async () => {
    const { el, pin, newest, scrollTo } = mountPin()
    scrollTo(BOTTOM)

    el.dispatchEvent(new WheelEvent('wheel', { deltaY: -5 }))
    el.scrollTop = BOTTOM - 5
    newest.value++
    await nextTick()

    expect(pin.pinned.value).toBe(false)
    expect(el.scrollTop).toBe(BOTTOM - 5)
  })

  // A trackpad's first steps move less than a line; the late scroll event must not re-pin them.
  it('keeps a small step away unpinned, and re-pins on the way back to the edge', async () => {
    const { el, pin, newest, scrollTo } = mountPin()
    scrollTo(BOTTOM)

    el.dispatchEvent(new WheelEvent('wheel', { deltaY: -5 }))
    scrollTo(BOTTOM - 5)
    newest.value++
    await nextTick()
    expect(pin.pinned.value).toBe(false)
    expect(el.scrollTop).toBe(BOTTOM - 5)

    scrollTo(BOTTOM - 2)
    expect(pin.pinned.value).toBe(true)
  })

  it('leaves the pin alone on a wheel toward the edge', () => {
    const { el, pin, scrollTo } = mountPin()
    scrollTo(BOTTOM)

    el.dispatchEvent(new WheelEvent('wheel', { deltaY: 5 }))

    expect(pin.pinned.value).toBe(true)
  })

  it('unpins on a key toward history, Shift+Space included, and not on one toward the edge', () => {
    const { el, pin } = mountPin()

    el.dispatchEvent(new KeyboardEvent('keydown', { key: 'End' }))
    el.dispatchEvent(new KeyboardEvent('keydown', { key: ' ' }))
    expect(pin.pinned.value).toBe(true)

    el.dispatchEvent(new KeyboardEvent('keydown', { key: ' ', shiftKey: true }))
    expect(pin.pinned.value).toBe(false)
  })

  // A press that does not move the view is not a scroll away: on release the view is as pinned as
  // it was, and catches up on the lines that arrived while it was held.
  it.each([
    ['a press on the scrollbar', 'pointerdown', 'pointerup'],
    ['a touch', 'touchstart', 'touchend'],
  ])('holds the snap during %s that never moves the view, then snaps on release', async (_, down, up) => {
    const { el, pin, newest, scrollTo } = mountPin()
    scrollTo(BOTTOM)

    el.dispatchEvent(new Event(down, { bubbles: true }))
    newest.value++
    await nextTick()
    expect(el.scrollTop).toBe(BOTTOM)

    window.dispatchEvent(new Event(up))
    expect(pin.pinned.value).toBe(true)
    expect(el.scrollTop).toBe(CONTENT)

    scrollTo(BOTTOM)
    newest.value++
    await nextTick()
    expect(el.scrollTop).toBe(CONTENT)
  })

  it('unpins on the release of a press that moved the view away, even by less than a line', async () => {
    const { el, pin, newest, scrollTo } = mountPin()
    scrollTo(BOTTOM)

    el.dispatchEvent(new Event('touchstart'))
    scrollTo(BOTTOM - 5)
    window.dispatchEvent(new Event('touchend'))
    newest.value++
    await nextTick()

    expect(pin.pinned.value).toBe(false)
    expect(el.scrollTop).toBe(BOTTOM - 5)
  })

  // A pan cancels the touch's pointer as it begins: that is not the touch ending, and the drag that
  // follows must still be held from snapping and judged on the touch's own release.
  it('keeps a touch held through the pointer cancel a pan begins with', async () => {
    const { el, pin, newest, scrollTo } = mountPin()
    scrollTo(BOTTOM)

    el.dispatchEvent(new Event('touchstart'))
    el.dispatchEvent(Object.assign(new Event('pointerdown', { bubbles: true }), { pointerType: 'touch' }))
    window.dispatchEvent(Object.assign(new Event('pointercancel'), { pointerType: 'touch' }))
    newest.value++
    await nextTick()
    expect(el.scrollTop).toBe(BOTTOM)

    scrollTo(BOTTOM - 5)
    newest.value++
    await nextTick()
    expect(el.scrollTop).toBe(BOTTOM - 5)

    window.dispatchEvent(new Event('touchend'))
    expect(pin.pinned.value).toBe(false)
    expect(el.style.overflowAnchor).toBe('')
  })

  it('turns scroll anchoring off only while a press lasts', () => {
    const { el } = mountPin()

    el.dispatchEvent(new Event('pointerdown', { bubbles: true }))
    expect(el.style.overflowAnchor).toBe('none')

    window.dispatchEvent(new Event('pointerup'))
    expect(el.style.overflowAnchor).toBe('')
  })

  // Only the view itself is the scrollbar; a press on a line is not a scroll at all.
  it('takes no hold from a press on a line', async () => {
    const { el, newest } = mountPin()
    const line = document.createElement('div')
    el.appendChild(line)

    line.dispatchEvent(new Event('pointerdown', { bubbles: true }))
    newest.value++
    await nextTick()

    expect(el.scrollTop).toBe(CONTENT)
  })

  it('never snaps while the tail is not live, even when pinned', async () => {
    const { el, newest } = mountPin({ live: false })

    el.scrollTop = 50
    newest.value++
    await nextTick()

    expect(el.scrollTop).toBe(50)
  })

  it('re-pins when Live is turned on', async () => {
    const { el, pin, live, scrollTo } = mountPin({ live: false })

    scrollTo(100)
    live.value = true
    await flushPromises()

    expect(pin.pinned.value).toBe(true)
    expect(el.scrollTop).toBe(CONTENT)
  })

  it('re-pins when the stream restarts', async () => {
    const { el, pin, restart, scrollTo } = mountPin()

    scrollTo(100)
    restart.value++
    await flushPromises()

    expect(pin.pinned.value).toBe(true)
    expect(el.scrollTop).toBe(CONTENT)
  })

  // Newest first puts the live edge at the top: that is where the view goes, and where it is pinned.
  it('re-pins to the top when the order flips to newest first, and pins there', async () => {
    const { el, pin, edge, newest, scrollTo } = mountPin()

    scrollTo(100)
    edge.value = 'top'
    await flushPromises()
    expect(pin.pinned.value).toBe(true)
    expect(el.scrollTop).toBe(0)

    scrollTo(LINE)
    expect(pin.pinned.value).toBe(true)
    scrollTo(LINE + 1)
    expect(pin.pinned.value).toBe(false)

    scrollTo(0)
    el.scrollTop = 5
    newest.value++
    await nextTick()
    expect(el.scrollTop).toBe(0)
  })
})
