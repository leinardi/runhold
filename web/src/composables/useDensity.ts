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

type Density = 'comfortable' | 'compact'

const STORAGE_KEY = 'runhold.density'
const density = ref<Density>('comfortable')

export function useDensity() {
  function setDensity(d: Density) {
    density.value = d
    localStorage.setItem(STORAGE_KEY, d)
    document.documentElement.dataset.density = d
  }

  function initDensity() {
    const stored = localStorage.getItem(STORAGE_KEY)
    density.value = stored === 'comfortable' || stored === 'compact' ? stored : 'comfortable'
    document.documentElement.dataset.density = density.value
  }

  return { density, setDensity, initDensity }
}
