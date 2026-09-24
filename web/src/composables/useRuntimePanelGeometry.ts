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

import { computed, onScopeDispose, ref, toValue, watch, type MaybeRefOrGetter } from 'vue'
import { useIsCompact } from '@/composables/useMediaQuery'

// The panel's geometry rules, from docs/features/ui/panels-and-overlays.md § Resize and § Automatic
// full screen. Behaviour rather than styling, so they live here as numbers rather than as tokens.

/** The height a panel opens at, and the one a reset returns to, in px. */
export const PANEL_HEIGHT_DEFAULT = 380
/** The smallest panel still worth showing, in px. */
export const PANEL_HEIGHT_MIN = 200
/** The page above the panel never gets less than this, in px. */
export const PANEL_PAGE_MIN = 240
/** One keyboard resize step on the handle, in px. */
export const PANEL_HEIGHT_STEP = 24
/** Below this much workspace there is no usable split, so the panel goes full screen, in px. */
export const PANEL_SPLIT_MIN = PANEL_HEIGHT_MIN + PANEL_PAGE_MIN

// Remembered for the session, per the spec: reopening the panel reuses the last height.
const HEIGHT_KEY = 'runhold.runtimePanel.height'

function readHeight(): number {
  try {
    const stored = Number(window.sessionStorage.getItem(HEIGHT_KEY))

    return Number.isFinite(stored) && stored > 0 ? stored : PANEL_HEIGHT_DEFAULT
  } catch {
    // Storage can be disabled; the panel still works, it just forgets.
    return PANEL_HEIGHT_DEFAULT
  }
}

function writeHeight(value: number) {
  try {
    window.sessionStorage.setItem(HEIGHT_KEY, String(value))
  } catch {
    // Same as above: forgetting is the whole cost.
  }
}

/** Why the panel is full screen without having been asked to be. */
type ForcedFullReason = 'phone' | 'short'

/**
 * The panel's height and its full-screen constraint, measured against the workspace it shares with
 * the page. The workspace is observed rather than read once: a window resize, a banner appearing or
 * the sidebar reflowing re-clamps the panel immediately.
 */
export function useRuntimePanelGeometry(workspace: MaybeRefOrGetter<HTMLElement | null>) {
  const isCompact = useIsCompact()

  const height = ref(readHeight())
  const workspaceHeight = ref(typeof window === 'undefined' ? PANEL_SPLIT_MIN : window.innerHeight)
  const dragging = ref(false)

  const forcedReason = computed<ForcedFullReason | null>(() => {
    if (isCompact.value) return 'phone'
    if (workspaceHeight.value < PANEL_SPLIT_MIN) return 'short'

    return null
  })
  const forcedFull = computed(() => forcedReason.value !== null)

  const maxHeight = computed(() => Math.max(PANEL_HEIGHT_MIN, Math.round(workspaceHeight.value - PANEL_PAGE_MIN)))

  function clamp(value: number): number {
    return Math.round(Math.min(maxHeight.value, Math.max(PANEL_HEIGHT_MIN, value)))
  }

  const applied = computed(() => clamp(height.value))

  function setHeight(value: number) {
    height.value = clamp(value)
    writeHeight(height.value)
  }

  function reset() {
    setHeight(PANEL_HEIGHT_DEFAULT)
  }

  let observer: ResizeObserver | null = null

  function measure(el: HTMLElement) {
    workspaceHeight.value = el.getBoundingClientRect().height
  }

  watch(() => toValue(workspace), (el) => {
    observer?.disconnect()
    observer = null
    if (!el) return

    measure(el)
    if (typeof ResizeObserver === 'undefined') return

    observer = new ResizeObserver(() => measure(el))
    observer.observe(el)
  }, { immediate: true })

  let endDrag: (() => void) | null = null

  // Dragging the top edge up grows the panel. The listeners are on the window rather than the
  // handle, so a pointer that outruns the 11px edge keeps resizing.
  function startDrag(event: PointerEvent) {
    event.preventDefault()
    endDrag?.()

    const startY = event.clientY
    const startHeight = applied.value
    dragging.value = true

    const move = (moveEvent: PointerEvent) => {
      height.value = clamp(startHeight + (startY - moveEvent.clientY))
    }
    const up = () => endDrag?.()

    endDrag = () => {
      window.removeEventListener('pointermove', move)
      window.removeEventListener('pointerup', up)
      window.removeEventListener('pointercancel', up)
      dragging.value = false
      endDrag = null
      writeHeight(height.value)
    }

    window.addEventListener('pointermove', move)
    window.addEventListener('pointerup', up)
    window.addEventListener('pointercancel', up)
  }

  function onHandleKey(event: KeyboardEvent) {
    if (event.key === 'ArrowUp') setHeight(applied.value + PANEL_HEIGHT_STEP)
    else if (event.key === 'ArrowDown') setHeight(applied.value - PANEL_HEIGHT_STEP)
    else if (event.key === 'Home' || event.key === 'Enter') reset()
    else return

    event.preventDefault()
  }

  onScopeDispose(() => {
    observer?.disconnect()
    endDrag?.()
  })

  return { applied, maxHeight, forcedFull, forcedReason, dragging, startDrag, onHandleKey, reset }
}
