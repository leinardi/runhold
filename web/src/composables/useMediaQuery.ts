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

import { onScopeDispose, ref, type Ref } from 'vue'

// The one breakpoint docs/features/ui/viewports.md calls mobile. Named rather than repeated so a
// component asking "am I on a phone" and the stylesheet answering the same question cannot drift.
export const COMPACT_QUERY = '(max-width: 768px)'

function useMediaQuery(query: string): Ref<boolean> {
  // A browser that cannot answer is treated as the wide layout: the desktop bar is the one that
  // works at any width, so a wrong guess there costs nothing but a fixed bar nobody asked for.
  if (typeof window === 'undefined' || typeof window.matchMedia !== 'function') return ref(false)

  const list = window.matchMedia(query)
  const matches = ref(list.matches)

  const onChange = (event: MediaQueryListEvent) => { matches.value = event.matches }

  list.addEventListener('change', onChange)
  onScopeDispose(() => list.removeEventListener('change', onChange))

  return matches
}

// Whether the viewport is the one viewports.md describes as mobile — where the detail action bar
// becomes a fixed bottom bar and filters collapse into a sheet.
//
// A media *query* rather than a CSS-only rule because these are not two arrangements of the same
// markup: the mobile bar exposes one action and puts the rest behind a menu, which is a different
// tree, not a different layout. Rendering both and hiding one would double every button in the
// accessibility tree and mount every tooltip twice.
export function useIsCompact(): Ref<boolean> {
  return useMediaQuery(COMPACT_QUERY)
}
