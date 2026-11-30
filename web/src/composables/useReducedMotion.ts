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

// The Reduce motion choice lives here, not in the Settings page: the page read the operating
// system's preference afresh every time it mounted, so returning to Settings cleared a choice
// made there (QA-137). A choice is stored and applied at start-up, as theme and density are;
// with none stored the operating system's preference applies, and follows it as it changes.
const STORAGE_KEY = 'runhold.reduceMotion'
const reducedMotion = ref(false)
let followingSystem = false

function storedChoice(): boolean | null {
  const stored = localStorage.getItem(STORAGE_KEY)
  if (stored === 'true') return true
  if (stored === 'false') return false

  return null
}

function apply(value: boolean) {
  reducedMotion.value = value
  if (value) document.documentElement.setAttribute('data-reduce-motion', 'true')
  else document.documentElement.removeAttribute('data-reduce-motion')
}

export function useReducedMotion() {
  function initReducedMotion() {
    const system = window.matchMedia('(prefers-reduced-motion: reduce)')
    apply(storedChoice() ?? system.matches)
    if (followingSystem) return
    followingSystem = true
    system.addEventListener('change', (event) => {
      if (storedChoice() === null) apply(event.matches)
    })
  }

  function toggleReducedMotion() {
    localStorage.setItem(STORAGE_KEY, String(!reducedMotion.value))
    apply(!reducedMotion.value)
  }

  return { reducedMotion, initReducedMotion, toggleReducedMotion }
}
