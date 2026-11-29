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

import { onMounted, onUnmounted } from 'vue'
import { useRouter } from 'vue-router'
import { useSidebar } from './useSidebar'
import { useCommandPalette } from './useCommandPalette'
import { isTypingTarget } from '@/lib/shortcuts'
import { useShortcutContext, type ShortcutActionKey } from './useShortcutContext'

const G_CHORD_TIMEOUT = 1000

const CHORD_ROUTES: Record<string, string> = {
  d: '/',
  w: '/workloads',
  c: '/containers',
  n: '/nodes',
  r: '/resources/networks',
  m: '/maintenance',
  a: '/activity',
  // For every role, like the sidebar entry: a viewer's Settings opens on Appearance, its one section.
  s: '/settings',
}

// The letter actions, upper-case as keyboard-shortcuts.md writes them. Matched case-insensitively:
// an operator holding shift is asking for the same thing as one who is not, and requiring the shift
// state to match would make the documented `L` the only spelling that works.
const ACTION_KEYS = new Set<string>(['l', 't', 'i', 'r', 'd', 'x'])

// Elements for which Enter is an activation key the browser already owns. Enter must not be taken
// from them: preventDefault() on keydown cancels a button's activation, so an operator who tabbed
// to a filter chip or a dialog's Confirm would find it dead and the focused row's detail opening
// instead.
const ENTER_OWNERS =
  'button, a[href], summary, [role="button"], [role="menuitem"], [role="option"], [role="tab"], [role="switch"], [role="checkbox"]'

function focusOwnsEnter(): boolean {
  const el = document.activeElement
  if (!el || el === document.body) return false

  return el.closest(ENTER_OWNERS) !== null
}

export function useKeyboardNav() {
  const router = useRouter()
  const { toggle } = useSidebar()
  const { open: openPalette } = useCommandPalette()
  const shortcuts = useShortcutContext()

  let gPressed = false
  let gTimer: ReturnType<typeof setTimeout> | null = null

  function resolveChord(key: string, e: KeyboardEvent) {
    gPressed = false
    if (gTimer) clearTimeout(gTimer)
    const route = CHORD_ROUTES[key]
    // A dialog opened between the two keys owns the second one.
    if (route && !shortcuts.isDialogOpen()) {
      e.preventDefault()
      void router.push(route)
    }
  }

  function armChord() {
    gPressed = true
    gTimer = setTimeout(() => { gPressed = false }, G_CHORD_TIMEOUT)
  }

  // `/` focuses the search field of the surface in view; with none registered it opens the command
  // palette, which is the console's other search surface (ui_kits/console/App.jsx does exactly this).
  // Either way the key opens something to type in, rather than being inert on pages without a filter.
  //
  // The palette fallback stops at an open dialog. "No search here" and "inert because something owns
  // the keyboard" both come back as a failed focus, and taking the second for the first would stack
  // the palette on top of a confirmation the operator is in the middle of answering.
  function focusSearch(e: KeyboardEvent) {
    if (shortcuts.focusSearch()) { e.preventDefault(); return }
    if (shortcuts.isDialogOpen()) return

    e.preventDefault()
    openPalette()
  }

  // Returns whether the key was contextual and was consumed; the caller preventDefault()s only
  // then, so a page that registers nothing behaves exactly as it did before.
  function handleContextual(key: string): boolean {
    if (key === 'j') return shortcuts.moveFocus(1)
    if (key === 'k') return shortcuts.moveFocus(-1)
    // Enter opens the focused row only when nothing else claims it — see focusOwnsEnter.
    if (key === 'Enter') return focusOwnsEnter() ? false : shortcuts.openFocused()
    // Esc gives up the focused row, and only that. Closing a panel, drawer or dialog is left to
    // the panel, drawer or dialog, each of which already dismisses itself on Escape — and while one
    // is open the shortcut context reports nothing to clear, so a single keypress can never both
    // close the dialog and lose the operator's place in the list behind it.
    if (key === 'Escape') return shortcuts.clearFocus()
    if (key === 'f') return shortcuts.toggleFullScreen()
    if (ACTION_KEYS.has(key)) return shortcuts.runAction(key.toUpperCase() as ShortcutActionKey)
    return false
  }

  // While a dialog is open, keys reach only that dialog (keyboard-shortcuts.md): the global keys
  // would otherwise stack the palette on a confirmation, fold the sidebar or move the page behind a
  // modal. Ctrl/Cmd+K still keeps the browser's own binding away, as it does with no dialog.
  // fallow-ignore-next-line complexity
  function onKeyDown(e: KeyboardEvent) {
    if ((e.metaKey || e.ctrlKey) && e.key === 'k') {
      e.preventDefault()
      if (!shortcuts.isDialogOpen()) openPalette()
      return
    }
    if (isTypingTarget()) return
    if (e.metaKey || e.ctrlKey || e.altKey) return
    const key = e.key
    if (key === '\\') { if (!shortcuts.isDialogOpen()) toggle(); return }
    if (gPressed) { resolveChord(key, e); return }
    if (key === '/') { focusSearch(e); return }
    // The chord wins over the contextual `d`: `g d` is a two-key sequence whose second key is only
    // ever a destination, and it has already returned above.
    if (key === 'g') { if (!shortcuts.isDialogOpen()) armChord(); return }
    const lower = key.length === 1 ? key.toLowerCase() : key
    if (handleContextual(lower)) e.preventDefault()
  }

  onMounted(() => window.addEventListener('keydown', onKeyDown))
  onUnmounted(() => {
    window.removeEventListener('keydown', onKeyDown)
    if (gTimer) clearTimeout(gTimer)
  })
}
