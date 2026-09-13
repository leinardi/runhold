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
import { effectScope, nextTick, ref } from 'vue'
import { usePickerPopover } from './usePickerPopover'

function setup(escape = false) {
  const open = ref(false)
  const inside = document.createElement('div')
  const field = document.createElement('input')
  const outside = document.createElement('button')
  document.body.append(inside, field, outside)
  const dismiss = vi.fn(() => {
    open.value = false
  })
  const scope = effectScope()
  const popover = scope.run(() => usePickerPopover({
    open,
    inside: () => [inside, null],
    dismiss,
    escape,
    focusTarget: () => field,
  }))!
  return { open, inside, field, outside, dismiss, scope, popover }
}

afterEach(() => {
  document.body.innerHTML = ''
})

describe('usePickerPopover', () => {
  it('dismisses on a press outside only while open', async () => {
    const { open, inside, outside, dismiss, scope } = setup()

    outside.dispatchEvent(new MouseEvent('mousedown', { bubbles: true }))
    expect(dismiss).not.toHaveBeenCalled()

    open.value = true
    await nextTick()
    inside.dispatchEvent(new MouseEvent('mousedown', { bubbles: true }))
    expect(dismiss).not.toHaveBeenCalled()
    outside.dispatchEvent(new MouseEvent('mousedown', { bubbles: true }))
    expect(dismiss).toHaveBeenCalledOnce()
    scope.stop()
  })

  it('dismisses on Escape only when asked to', async () => {
    const without = setup()
    without.open.value = true
    await nextTick()
    document.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape' }))
    expect(without.dismiss).not.toHaveBeenCalled()
    without.scope.stop()

    const withEscape = setup(true)
    withEscape.open.value = true
    await nextTick()
    const event = new KeyboardEvent('keydown', { key: 'Escape', cancelable: true })
    document.dispatchEvent(event)
    expect(withEscape.dismiss).toHaveBeenCalledOnce()
    expect(event.defaultPrevented).toBe(true)
    withEscape.scope.stop()
  })

  it('returns focus now or after the next render', async () => {
    const { field, popover, scope } = setup()

    popover.returnFocus()
    expect(document.activeElement).toBe(field)

    field.blur()
    popover.returnFocus(true)
    expect(document.activeElement).not.toBe(field)
    await nextTick()
    expect(document.activeElement).toBe(field)
    scope.stop()
  })
})
