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

import { onBeforeUnmount, ref, watch, type Ref } from 'vue'

// Long enough to skip the keystrokes of a word being typed, short enough to feel like the list is
// answering the box.
const SEARCH_DEBOUNCE_MS = 250

/**
 * useDebouncedSearch follows a search box for a server-side search, so typing a word sends one
 * request rather than one per keystroke. It starts at the box's current value, so a search the URL
 * restored does not fetch the unsearched list first, and an emptied box applies at once: clearing is
 * not typing, and the list should not keep answering a search nobody is making.
 */
export function useDebouncedSearch(search: Ref<string>): Ref<string> {
  const debounced = ref(search.value.trim())
  let timer: ReturnType<typeof setTimeout> | undefined

  watch(search, (value) => {
    clearTimeout(timer)

    const next = value.trim()
    if (next === '') {
      debounced.value = ''

      return
    }

    timer = setTimeout(() => {
      debounced.value = next
    }, SEARCH_DEBOUNCE_MS)
  })

  onBeforeUnmount(() => clearTimeout(timer))

  return debounced
}
