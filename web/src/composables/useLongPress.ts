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

import { onScopeDispose } from 'vue'

// "Long-press on a status badge opens its explanation tooltip (mobile substitute for hover)"
// (docs/features/ui/viewports.md, Touch Targets and Gestures). A badge whose only explanation is a
// hover tooltip explains nothing on a touch screen, and these badges are the ones that say why an
// action is unavailable or why a resource is not safe to remove.

// Long enough not to fire while an operator is tapping or starting to scroll; short enough that
// holding it feels like it did something. Matches the platform convention for a press-and-hold.
const LONG_PRESS_MS = 450

// A press that wanders this far is a scroll, not a hold.
const MOVE_TOLERANCE_PX = 10

export function useLongPress(onLongPress: () => void) {
  let timer: ReturnType<typeof setTimeout> | null = null
  let startX = 0
  let startY = 0

  function cancel() {
    if (timer === null) return

    clearTimeout(timer)
    timer = null
  }

  function onPointerdown(event: PointerEvent) {
    // Mouse is left alone: it has hover, which is the affordance this stands in for.
    if (event.pointerType === 'mouse') return

    startX = event.clientX
    startY = event.clientY

    cancel()
    timer = setTimeout(() => {
      timer = null
      onLongPress()
    }, LONG_PRESS_MS)
  }

  function onPointermove(event: PointerEvent) {
    if (timer === null) return

    const moved = Math.abs(event.clientX - startX) > MOVE_TOLERANCE_PX
      || Math.abs(event.clientY - startY) > MOVE_TOLERANCE_PX

    if (moved) cancel()
  }

  onScopeDispose(cancel)

  return {
    // Spread onto the element with v-on.
    handlers: {
      pointerdown: onPointerdown,
      pointermove: onPointermove,
      pointerup: cancel,
      pointercancel: cancel,
      pointerleave: cancel,
    },
  }
}
