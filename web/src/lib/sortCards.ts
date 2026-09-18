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

// Presentation order for the card grids (ui_kits/console/common.jsx sortCards).
//
// Sort is not a filter: it never changes which cards are shown, so it sits outside the filter bar's
// dirty/clear contract — Clear filters must not silently reorder the grid. Every grid defaults to
// "attention first", bucketed by health tier rather than finely ranked, so a card only moves when it
// crosses a tier; a fine-grained ranking would reshuffle the grid under the pointer on every poll.
// Name breaks ties inside a tier, so positions stay predictable.

export type SortKey = string | number | null | undefined

export interface SortSpec<T> {
  // Coarse bucket, ascending: tier 0 sorts first.
  tier?: (row: T) => number
  // Fine key inside a tier. null or undefined means "unknown" and always sorts last, whatever dir.
  key?: (row: T) => SortKey
  // 1 ascending (default), -1 descending.
  dir?: 1 | -1
}

export function cmpName(a: unknown, b: unknown): number {
  return String(a ?? '').localeCompare(String(b ?? ''), undefined, { numeric: true, sensitivity: 'base' })
}

// fallow-ignore-next-line complexity
function cmpKey(va: SortKey, vb: SortKey, dir: 1 | -1): number {
  const aUnknown = va === null || va === undefined
  const bUnknown = vb === null || vb === undefined
  if (aUnknown || bUnknown) return aUnknown === bUnknown ? 0 : aUnknown ? 1 : -1

  const c = typeof va === 'number' && typeof vb === 'number' ? va - vb : cmpName(va, vb)

  return dir * c
}

// Applies a spec with name as the stable final tiebreak, so equal keys never reorder between
// renders. Returns a new array; the input is left untouched.
export function sortCards<T>(rows: readonly T[], spec: SortSpec<T> | undefined, name: (row: T) => string): T[] {
  if (!spec) return [...rows]

  return [...rows].sort((a, b) => {
    if (spec.tier) {
      const t = spec.tier(a) - spec.tier(b)
      if (t) return t
    }
    if (spec.key) {
      const c = cmpKey(spec.key(a), spec.key(b), spec.dir ?? 1)
      if (c) return c
    }

    return cmpName(name(a), name(b))
  })
}
