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

import { ref } from 'vue'

// "Swipe-down from the top of a full-sheet panel dismisses it" (docs/features/ui/viewports.md,
// Touch Targets and Gestures). The handlers belong on the sheet's header — a drag that starts on
// the content would fight the content's own scrolling, and a sheet listing thirty replicas is a
// scroller.

// How far down the drag has to travel to count. Far enough that a scroll that begins with a few
// pixels of vertical slop does not close the sheet under the operator, close enough to reach with
// one thumb.
const DISMISS_THRESHOLD_PX = 80

// A drag that wanders this far sideways is a horizontal gesture, not a dismissal.
const HORIZONTAL_TOLERANCE_PX = 40

export function useSwipeDismiss(onDismiss: () => void) {
  // How far the current drag has travelled down, for a caller that wants to follow the finger.
  const offset = ref(0)

  let startX: number | null = null
  let startY: number | null = null

  function reset() {
    startX = null
    startY = null
    offset.value = 0
  }

  function onPointerdown(event: PointerEvent) {
    // Mouse is left alone: a pointer that has a hover state has a close button it can see, and
    // turning a click-and-drag on a header into a dismissal would surprise anyone selecting text.
    if (event.pointerType === 'mouse') return

    startX = event.clientX
    startY = event.clientY
    offset.value = 0
  }

  function onPointermove(event: PointerEvent) {
    if (startY === null || startX === null) return

    if (Math.abs(event.clientX - startX) > HORIZONTAL_TOLERANCE_PX) {
      reset()

      return
    }

    offset.value = Math.max(0, event.clientY - startY)
  }

  function onPointerup() {
    const travelled = offset.value

    reset()

    if (travelled >= DISMISS_THRESHOLD_PX) onDismiss()
  }

  return {
    offset,
    // Spread onto the sheet's header with v-on.
    handlers: {
      pointerdown: onPointerdown,
      pointermove: onPointermove,
      pointerup: onPointerup,
      pointercancel: reset,
      pointerleave: reset,
    },
  }
}
