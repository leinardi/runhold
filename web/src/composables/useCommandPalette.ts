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
import { isAuthRequired } from './useConnectionState'

const isOpen = ref(false)

// The palette's actions and searches all need a signed-in console, so it stays shut while the
// console needs a sign-in. Every way in — the shortcut, the top-bar search — goes through open or
// toggle.
export function useCommandPalette() {
  function open() {
    if (!isAuthRequired.value) isOpen.value = true
  }
  function close() { isOpen.value = false }
  function toggle() {
    if (isOpen.value) close()
    else open()
  }

  return { isOpen, open, close, toggle }
}
