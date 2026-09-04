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

import { describe, it, expect, vi } from 'vitest'
import { useSwipeDismiss } from './useSwipeDismiss'

function pointer(init: Partial<PointerEvent> & { pointerType?: string }): PointerEvent {
  return { pointerType: 'touch', clientX: 0, clientY: 0, ...init } as PointerEvent
}

function drag(
  swipe: ReturnType<typeof useSwipeDismiss>,
  points: { x: number; y: number }[],
  pointerType = 'touch',
) {
  const [first, ...rest] = points

  swipe.handlers.pointerdown(pointer({ pointerType, clientX: first!.x, clientY: first!.y }))
  for (const point of rest) {
    swipe.handlers.pointermove(pointer({ pointerType, clientX: point.x, clientY: point.y }))
  }
  swipe.handlers.pointerup()
}

// viewports.md, Touch Targets and Gestures: "Swipe-down from the top of a full-sheet panel
// dismisses it".
describe('useSwipeDismiss', () => {
  it('dismisses on a downward drag past the threshold', () => {
    const onDismiss = vi.fn()
    const swipe = useSwipeDismiss(onDismiss)

    drag(swipe, [{ x: 100, y: 40 }, { x: 100, y: 90 }, { x: 100, y: 140 }])

    expect(onDismiss).toHaveBeenCalledOnce()
  })

  // A sheet that closed on every few pixels of vertical slop would close under an operator who was
  // starting to scroll it.
  it('ignores a short drag', () => {
    const onDismiss = vi.fn()
    const swipe = useSwipeDismiss(onDismiss)

    drag(swipe, [{ x: 100, y: 40 }, { x: 100, y: 90 }])

    expect(onDismiss).not.toHaveBeenCalled()
  })

  it('ignores an upward drag', () => {
    const onDismiss = vi.fn()
    const swipe = useSwipeDismiss(onDismiss)

    drag(swipe, [{ x: 100, y: 200 }, { x: 100, y: 40 }])

    expect(onDismiss).not.toHaveBeenCalled()
  })

  // A drag that wanders sideways is a horizontal gesture, and finishing it downward should not
  // close anything.
  it('abandons a drag that goes sideways', () => {
    const onDismiss = vi.fn()
    const swipe = useSwipeDismiss(onDismiss)

    drag(swipe, [{ x: 100, y: 40 }, { x: 200, y: 60 }, { x: 200, y: 200 }])

    expect(onDismiss).not.toHaveBeenCalled()
  })

  // Mouse has a close button it can see, and a click-and-drag on a header is how text gets selected.
  it('leaves the mouse alone', () => {
    const onDismiss = vi.fn()
    const swipe = useSwipeDismiss(onDismiss)

    drag(swipe, [{ x: 100, y: 40 }, { x: 100, y: 300 }], 'mouse')

    expect(onDismiss).not.toHaveBeenCalled()
  })

  it('follows the finger, so a caller can move the sheet with it', () => {
    const swipe = useSwipeDismiss(vi.fn())

    swipe.handlers.pointerdown(pointer({ clientY: 40 }))
    swipe.handlers.pointermove(pointer({ clientY: 95 }))

    expect(swipe.offset.value).toBe(55)

    swipe.handlers.pointerup()

    expect(swipe.offset.value).toBe(0)
  })
})
