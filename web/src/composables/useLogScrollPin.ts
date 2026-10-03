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

import { nextTick, ref, toValue, watch, type MaybeRefOrGetter, type Ref } from 'vue'

/** Which end of the view the newest line is at: the bottom when oldest first, the top when not. */
export type LogLiveEdge = 'top' | 'bottom'

// Whether a key scrolls a focused view away from the edge, toward history. Space pages down, and
// with Shift up.
function isAwayKey(event: KeyboardEvent, edge: LogLiveEdge): boolean {
  if (event.key === ' ') return edge === 'bottom' ? event.shiftKey : !event.shiftKey

  return edge === 'bottom'
    ? ['ArrowUp', 'PageUp', 'Home'].includes(event.key)
    : ['ArrowDown', 'PageDown', 'End'].includes(event.key)
}

// One rendered line, in pixels: the computed line height, resolved against the font size when the
// style gives it as a bare multiplier.
function lineHeightOf(el: HTMLElement): number {
  const style = getComputedStyle(el)
  const lineHeight = parseFloat(style.lineHeight)
  if (!Number.isFinite(lineHeight)) return 0

  return style.lineHeight.endsWith('px') ? lineHeight : lineHeight * parseFloat(style.fontSize)
}

/**
 * Keeps a Live tail on its live edge (docs/features/ui/panels-and-overlays.md § Logs Tab). The view
 * is pinned while it sits within one line of that edge; new lines snap it back there only while the
 * tail is live and pinned, so an operator who scrolled away to read is never yanked off the line
 * they were reading. Turning Live on, restarting the stream and flipping the order all re-pin: each
 * is the operator asking for the live edge again.
 *
 * The browser reports a scroll a frame after the view moved, and lines arrive whenever the server
 * sends them. Waiting for the scroll event alone would let a line that lands in between snap the
 * view back, so on a busy stream the operator could never leave the edge. A wheel or a key toward
 * history unpins at once, and a scroll re-pins only on the way to the edge, never on the first
 * small step away from it. A press — a touch, or the scrollbar — is not yet a scroll: it holds the
 * snapping off while it lasts, and its release decides, by whether the view moved away.
 */
export function useLogScrollPin(el: Ref<HTMLElement | null>, options: {
  live: MaybeRefOrGetter<boolean>
  // Changes whenever something lands at the live edge: a line, or the stream's end.
  newest: MaybeRefOrGetter<unknown>
  // Changes whenever the stream restarts.
  restart: MaybeRefOrGetter<unknown>
  edge?: MaybeRefOrGetter<LogLiveEdge>
}) {
  const pinned = ref(true)
  const edgeOf = (): LogLiveEdge => toValue(options.edge) ?? 'bottom'

  // How far from the edge the previous scroll left the view, to tell a step toward it from one away.
  let lastDistance = 0

  // A press in progress: which input began it, where the view was then, and whether it was pinned.
  let hold: { input: 'pointer' | 'touch'; top: number; pinned: boolean } | null = null

  // A touch reaches the pointer listeners too, and a pan cancels its pointer the moment it begins;
  // a touch is the touch listeners' alone.
  const isTouchPointer = (event: Event): boolean => (event as PointerEvent).pointerType === 'touch'

  function distanceFromEdge(view: HTMLElement): number {
    return edgeOf() === 'top'
      ? view.scrollTop
      : view.scrollHeight - view.scrollTop - view.clientHeight
  }

  function onScroll() {
    const view = el.value
    if (!view) return

    const distance = distanceFromEdge(view)
    if (distance > lineHeightOf(view)) pinned.value = false
    else if (distance <= lastDistance) pinned.value = true
    lastDistance = distance
  }

  function onWheel(event: WheelEvent) {
    if (edgeOf() === 'bottom' ? event.deltaY < 0 : event.deltaY > 0) pinned.value = false
  }

  function onKeydown(event: KeyboardEvent) {
    if (isAwayKey(event, edgeOf())) pinned.value = false
  }

  // Scroll anchoring is off while a press lasts. Lines dropped off the top under the line cap would
  // otherwise move the view with no hand on it, and the release would read that as a scroll away.
  function startHold(input: 'pointer' | 'touch') {
    const view = el.value
    if (!view || hold) return
    hold = { input, top: view.scrollTop, pinned: pinned.value }
    view.style.overflowAnchor = 'none'
  }

  // A press on the view itself rather than on a line is a press on its scrollbar or its padding.
  function onPointerdown(event: Event) {
    if (event.target === el.value && !isTouchPointer(event)) startHold('pointer')
  }

  function onTouchstart() {
    startHold('touch')
  }

  function onPointerRelease(event: Event) {
    if (!isTouchPointer(event)) release('pointer')
  }

  function onTouchRelease() {
    release('touch')
  }

  // A press that moved the view away from the edge was a scroll away; one that did not leaves the
  // view as pinned as it was, and catches up on whatever arrived while it was held.
  function release(input: 'pointer' | 'touch') {
    const view = el.value
    const held = hold
    if (!view || held?.input !== input) return
    hold = null
    view.style.overflowAnchor = ''

    const movedAway = edgeOf() === 'top' ? view.scrollTop > held.top : view.scrollTop < held.top
    if (movedAway) pinned.value = false
    else if (held.pinned || distanceFromEdge(view) <= lineHeightOf(view)) pinned.value = true
    if (pinned.value && toValue(options.live)) snap()
  }

  // Synchronous, so the listeners are on the view the moment it exists and no input slips past.
  watch(el, (view, _, onCleanup) => {
    if (!view) return
    const listeners: [string, (event: never) => void][] = [
      ['scroll', onScroll],
      ['wheel', onWheel],
      ['keydown', onKeydown],
      ['pointerdown', onPointerdown],
      ['touchstart', onTouchstart],
    ]
    // A press can end anywhere, so its release is heard on the window.
    const releases: [string, (event: never) => void][] = [
      ['pointerup', onPointerRelease],
      ['pointercancel', onPointerRelease],
      ['touchend', onTouchRelease],
      ['touchcancel', onTouchRelease],
    ]
    for (const [type, listener] of listeners) view.addEventListener(type, listener as EventListener, { passive: true })
    for (const [type, listener] of releases) window.addEventListener(type, listener as EventListener, { passive: true })
    onCleanup(() => {
      for (const [type, listener] of listeners) view.removeEventListener(type, listener as EventListener)
      for (const [type, listener] of releases) window.removeEventListener(type, listener as EventListener)
      hold = null
    })
  }, { immediate: true, flush: 'sync' })

  function snap() {
    const view = el.value
    if (!view) return
    view.scrollTop = edgeOf() === 'top' ? 0 : view.scrollHeight
    lastDistance = 0
  }

  async function repin() {
    pinned.value = true
    await nextTick()
    snap()
  }

  // After the render, so what just arrived is already there to scroll to.
  watch(() => toValue(options.newest), () => {
    if (toValue(options.live) && pinned.value && !hold) snap()
  }, { flush: 'post' })

  watch(() => toValue(options.live), (live) => {
    if (live) void repin()
  })

  watch([() => toValue(options.restart), edgeOf], () => {
    void repin()
  })

  return { pinned }
}
