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

import { computed, nextTick, type Ref } from 'vue'
import { useEventListener } from '@vueuse/core'

export interface PickerPopoverOptions {
  open: Ref<boolean>
  /** The elements a press may land in without dismissing the popover: its trigger and its panel. */
  inside: () => (Node | null | undefined)[]
  /** What a press outside (and Escape, when enabled) does — close, or cancel a pending draft. */
  dismiss: () => void
  /** Dismiss on Escape too, caught before the page's own shortcuts see the key. */
  escape?: boolean
  /** Where focus goes back to once the picker is done with it. */
  focusTarget: () => HTMLElement | null | undefined
}

/**
 * The popover mechanics the pickers share: while open, a press outside the picker or (optionally)
 * Escape dismisses it, and returnFocus hands focus back to the field or trigger it opened from.
 * Listeners are attached only while the popover is open.
 */
export function usePickerPopover(options: PickerPopoverOptions) {
  function onOutside(event: MouseEvent) {
    if (!options.open.value) return
    const target = event.target as Node
    if (options.inside().some((element) => element?.contains(target))) return
    options.dismiss()
  }

  function onKeydown(event: KeyboardEvent) {
    if (event.key !== 'Escape') return
    event.preventDefault()
    options.dismiss()
  }

  const documentTarget = computed(() => options.open.value ? document : null)
  useEventListener(documentTarget, 'mousedown', onOutside)
  if (options.escape) useEventListener(documentTarget, 'keydown', onKeydown, { capture: true })

  /** Focuses the field or trigger again; deferred waits for the popover to leave the DOM first. */
  function returnFocus(deferred = false) {
    if (deferred) {
      void nextTick(() => options.focusTarget()?.focus())
      return
    }
    options.focusTarget()?.focus()
  }

  return { returnFocus }
}
