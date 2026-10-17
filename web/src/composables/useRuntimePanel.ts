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

import { computed, ref, shallowRef } from 'vue'
import type { RuntimePanelTarget } from '@/lib/runtimePanelTarget'
import { isAuthRequired } from './useConnectionState'

// The one runtime panel (docs/features/ui/panels-and-overlays.md § Runtime Panel). It docks at the
// bottom of the workspace, so there is exactly one of it, mounted once by the shell; every Logs,
// Terminal, Inspect and Show consumers button anywhere says what to show and this store holds it.
// A card or a page no longer mounts a drawer of its own.

// Marks the panel's own section, so a control inside it is never recorded as where focus returns.
export const RUNTIME_PANEL_ATTR = 'data-runtime-panel'

const target = shallowRef<RuntimePanelTarget | null>(null)

// Bumped on every open, the same target twice included. The host keys the panel body on it, so a
// new open is a fresh mount: its log stream, terminal session and inspect state start clean rather
// than being patched across from whatever was showing.
const seq = ref(0)

// Where focus goes back to on close — the control that opened the panel.
let returnTarget: HTMLElement | null = null

// Where focus goes when that control has gone: the page's main region, registered by the shell.
let fallback: () => HTMLElement | null = () => null

/** The panel's current target, or null when it is closed. */
export const runtimePanelTarget = computed(() => target.value)

/** The open counter the host keys the panel body on. */
export const runtimePanelSeq = computed(() => seq.value)

export const isRuntimePanelOpen = computed(() => target.value !== null)

// A return target must outlive the panel and still mean something once it has closed. A control
// inside the panel is about to vanish with it, and the command palette and confirm dialogs close
// themselves — pointing focus back at any of them would drop it on nothing.
function qualifies(el: Element | null | undefined): el is HTMLElement {
  if (!(el instanceof HTMLElement) || el === document.body) return false

  return el.closest(`[${RUNTIME_PANEL_ATTR}], [role="dialog"], [role="alertdialog"]`) === null
}

// A menu item goes with its menu, so the control that stands for it is the trigger the menu is
// labelled by — the ⋯ button that is still there once the menu has closed.
function menuTrigger(el: Element | null): Element | null {
  const labelledBy = el?.closest('[role="menu"]')?.getAttribute('aria-labelledby')

  return labelledBy ? document.getElementById(labelledBy) : el
}

/**
 * Shows target in the runtime panel, replacing whatever it showed. opener is the control that asked
 * for it; the focused element stands in when it is not given. A replacement keeps the return target
 * it already had unless the new opener is itself one, so reopening from inside the panel, or from
 * the palette, never sends focus somewhere that is about to disappear.
 */
export function openRuntimePanel(next: RuntimePanelTarget, opener?: HTMLElement | null): void {
  // Every opener — buttons, shortcuts, the palette, deep links — comes through here, and none of
  // them may start a terminal or a log stream for an identity the controller no longer knows.
  if (isAuthRequired.value) return

  const candidate = menuTrigger(opener ?? document.activeElement)

  if (qualifies(candidate)) returnTarget = candidate
  else if (target.value === null) returnTarget = null

  target.value = next
  seq.value += 1
}

/** Closes the panel and gives focus back to what opened it, or to the page when that is gone. */
export function closeRuntimePanel(): void {
  if (target.value === null) return

  const back = returnTarget?.isConnected ? returnTarget : fallback()
  returnTarget = null

  back?.focus({ preventScroll: true })
  target.value = null
}

/**
 * For an overlay's close-auto-focus: when closing it because one of its items opened the panel, it
 * must not pull focus back to its trigger — the panel has just taken focus, and that is where the
 * operator is working now. Any other close returns focus as usual.
 */
export function keepRuntimePanelFocus(event: Event): void {
  if (document.activeElement?.closest(`[${RUNTIME_PANEL_ATTR}]`)) event.preventDefault()
}

/** Registers where focus lands when the control that opened the panel no longer exists. */
export function registerRuntimePanelFallback(getElement: () => HTMLElement | null): void {
  fallback = getElement
}

// Test-only reset: the store is module state shared by every caller.
export function __resetRuntimePanel(): void {
  target.value = null
  seq.value = 0
  returnTarget = null
  fallback = () => null
}
