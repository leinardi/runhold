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

import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { useLongPress } from './useLongPress'

function pointer(init: Partial<PointerEvent> & { pointerType?: string }): PointerEvent {
  return { pointerType: 'touch', clientX: 0, clientY: 0, ...init } as PointerEvent
}

// viewports.md, Touch Targets and Gestures: "Long-press on a status badge opens its explanation
// tooltip (mobile substitute for hover)".
describe('useLongPress', () => {
  beforeEach(() => {
    vi.useFakeTimers()
  })

  afterEach(() => {
    vi.useRealTimers()
  })

  it('fires once the press has been held', () => {
    const onLongPress = vi.fn()
    const press = useLongPress(onLongPress)

    press.handlers.pointerdown(pointer({}))
    vi.advanceTimersByTime(200)
    expect(onLongPress).not.toHaveBeenCalled()

    vi.advanceTimersByTime(400)
    expect(onLongPress).toHaveBeenCalledOnce()
  })

  it('does not fire for a tap', () => {
    const onLongPress = vi.fn()
    const press = useLongPress(onLongPress)

    press.handlers.pointerdown(pointer({}))
    press.handlers.pointerup()
    vi.advanceTimersByTime(1000)

    expect(onLongPress).not.toHaveBeenCalled()
  })

  // A press that travels is a scroll, and a tooltip opening mid-scroll is a tooltip nobody asked
  // for over content that has moved.
  it('does not fire when the press turns into a scroll', () => {
    const onLongPress = vi.fn()
    const press = useLongPress(onLongPress)

    press.handlers.pointerdown(pointer({ clientY: 100 }))
    press.handlers.pointermove(pointer({ clientY: 140 }))
    vi.advanceTimersByTime(1000)

    expect(onLongPress).not.toHaveBeenCalled()
  })

  it('tolerates the small movement a finger makes while held still', () => {
    const onLongPress = vi.fn()
    const press = useLongPress(onLongPress)

    press.handlers.pointerdown(pointer({ clientX: 100, clientY: 100 }))
    press.handlers.pointermove(pointer({ clientX: 104, clientY: 103 }))
    vi.advanceTimersByTime(1000)

    expect(onLongPress).toHaveBeenCalledOnce()
  })

  // Mouse has hover, which is the affordance this stands in for.
  it('leaves the mouse alone', () => {
    const onLongPress = vi.fn()
    const press = useLongPress(onLongPress)

    press.handlers.pointerdown(pointer({ pointerType: 'mouse' }))
    vi.advanceTimersByTime(1000)

    expect(onLongPress).not.toHaveBeenCalled()
  })

  it('does not fire after the press is cancelled', () => {
    const onLongPress = vi.fn()
    const press = useLongPress(onLongPress)

    press.handlers.pointerdown(pointer({}))
    press.handlers.pointercancel()
    vi.advanceTimersByTime(1000)

    expect(onLongPress).not.toHaveBeenCalled()
  })
})
