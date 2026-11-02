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

import { computed, nextTick, ref, toValue, watch, type MaybeRefOrGetter } from 'vue'
import { useShortcutContext, type ShortcutOpenLabel } from './useShortcutContext'
import { useRowShortcuts, type RowActions } from './useRowShortcuts'

// The list half of the shortcut contract (docs/features/ui/keyboard-shortcuts.md): j/k move between
// rows, Enter opens the focused one. Shared by every list page rather than repeated in each, because
// the part that is easy to get subtly different — where focus actually goes — is the part an
// operator feels.
//
// Focus is moved for real, onto the row element itself, rather than tracked as a page-local
// highlight. That buys three things no bookkeeping would: the row's own `:focus-visible` ring on
// --ring appears, screen readers announce the row, and the row's existing Enter/Space handler keeps
// working — the global Enter handler stands aside for a focused control, which is exactly what a
// row is.

export const SHORTCUT_ROW_ATTR = 'data-shortcut-row'

interface ListRowFocusOptions<TTarget, TCtx> {
  // Row ids in display order, as a getter: filters and refetches change what is on screen, and j/k
  // must move through the current list rather than the one that was there at mount.
  rows: MaybeRefOrGetter<readonly string[]>
  // Set by a list whose rows were not focusable before — a table of <tr> — so the list is one tab
  // stop rather than one per row.
  //
  // Off by default, and deliberately so for the card lists: their rows are already focusable
  // controls, and collapsing them to a single stop would take Tab access to cards 2..N away from a
  // keyboard-only operator, who has nothing but j/k to get it back and no way to discover that
  // without the ? overlay. A list of buttons is not a composite widget, and the roving pattern is
  // only honest where the rows were never independently reachable.
  singleTabStop?: boolean
  // What Enter does, when anything does. Omitted by a list whose rows are themselves buttons — a
  // card carries role="button" and owns Enter, and a second handler here would be a second
  // destination that can disagree with the card's own. Returning false declines a particular row,
  // for a list where only some rows open anything.
  open?: (id: string) => boolean | void
  // How the `?` overlay describes Enter here; see ShortcutListNav.
  openLabel?: MaybeRefOrGetter<ShortcutOpenLabel | null>
  // The letter actions (L/T/I/R/X) of the focused row, for a list whose rows are entities with an
  // action bar of their own. Omitted by a list whose rows have none.
  actions?: RowActions<TTarget, TCtx>
}

// Located by walking the rows rather than by building a selector for the id: these ids are image
// references, Compose workload ids and volume names — strings full of `/`, `:` and `.` that a
// selector would have to escape, and the one escaping helper for that (CSS.escape) is not present
// everywhere this runs.
function rowElement(id: string): HTMLElement | null {
  const rows = document.querySelectorAll<HTMLElement>(`[${SHORTCUT_ROW_ATTR}]`)

  for (const row of rows) {
    if (row.getAttribute(SHORTCUT_ROW_ATTR) === id) return row
  }

  return null
}

export function useListRowFocus<TTarget = never, TCtx = never>(options: ListRowFocusOptions<TTarget, TCtx>) {
  const focusedId = ref<string | null>(null)
  const { registerListNav } = useShortcutContext()

  registerListNav({ rows: options.rows, focusedId, open: options.open, openLabel: options.openLabel })
  if (options.actions) useRowShortcuts(options.actions, focusedId)

  const rowIds = computed(() => toValue(options.rows))

  // A focused row that leaves the list — filtered out, refetched away, a tab switched — takes the
  // whole list out of the tab order with it if nothing clears this: rowTabIndex would answer -1 for
  // every rendered row while matching none of them. Esc cannot rescue that either, since the
  // operator is usually typing in the filter that caused it and shortcuts do not fire there.
  watch(rowIds, (ids) => {
    if (focusedId.value !== null && !ids.includes(focusedId.value)) focusedId.value = null
  })

  watch(focusedId, async (id) => {
    if (id === null) {
      // Esc gives up the row. Focus goes back to the document so the next Tab starts from the top of
      // the page rather than from a row the operator has just left.
      const active = document.activeElement as HTMLElement | null
      if (active?.hasAttribute(SHORTCUT_ROW_ATTR)) active.blur()

      return
    }

    // After the render that applies the new roving tabindex: focusing an element that is still
    // tabindex="-1" works, but doing it in the same tick as the attribute change is the kind of
    // ordering that only holds by accident.
    await nextTick()

    rowElement(id)?.focus()
  })

  // Roving tabindex. Once a row is focused it is the tab stop and its neighbours step out of the tab
  // order, so Tab leaves the list from where the operator is rather than resuming at the top; Esc
  // gives the row up and restores whatever the list had before.
  //
  // What "before" means depends on the list. A table of rows that were never focusable keeps a
  // single stop (singleTabStop); a list of cards keeps every card reachable, which is what it was
  // and what a keyboard-only operator relies on.
  function rowTabIndex(id: string): number {
    if (focusedId.value !== null) return focusedId.value === id ? 0 : -1
    if (!options.singleTabStop) return 0

    return rowIds.value[0] === id ? 0 : -1
  }

  return { focusedId, rowTabIndex }
}
