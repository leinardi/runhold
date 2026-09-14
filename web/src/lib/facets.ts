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

// Facet option lists for the filter bar's role-3 menus (docs/design_system/preview/filter-bar.html).
//
// Counts are computed against the rows the OTHER active filters already left, so a menu never
// offers a value that would return an empty list from where the operator is standing — and a value
// with no rows is dropped entirely rather than offered as a dead end.
//
// This is for client-side lists only. A server-filtered, paginated list (Workloads) must not build
// its facets here: the only rows the browser holds are the current page, and a count taken from one
// page would describe the page rather than the cluster.

export type FacetOption = {
  value: string
  label: string
  // Absent where no honest count exists: a facet over a server-filtered, paginated list can only
  // count the loaded page, and a number that looks like the cluster but describes one page is
  // worse than no number. facetOptions() always sets it, because it sees every row it filters.
  count?: number
}

// facetOptions derives the option list for one facet from the rows it may filter.
// `get` reads the facet value off a row; rows with no value (null, undefined, '') are skipped,
// since "has no project" is a distinct choice a caller adds explicitly rather than a facet value.
export function facetOptions<T>(
  rows: readonly T[],
  get: (row: T) => string | null | undefined,
  label?: (value: string) => string,
): FacetOption[] {
  const counts = new Map<string, number>()

  for (const row of rows) {
    const value = get(row)
    if (value == null || value === '') continue
    counts.set(value, (counts.get(value) ?? 0) + 1)
  }

  return [...counts.entries()]
    .sort(([a], [b]) => a.localeCompare(b))
    .map(([value, count]) => ({ value, label: label ? label(value) : value, count }))
}

// countedOptions turns a server-counted facet into menu options, for lists filtered server-side
// where the browser cannot count for itself. The chosen value stays in the menu even when the other
// filters leave it no rows: dropping it would leave the chip reading "All …" over a narrowed list.
export function countedOptions(
  counts: readonly { value: string; count: number }[] | undefined,
  selected: string,
  label?: (value: string) => string,
): FacetOption[] {
  const options: FacetOption[] = (counts ?? []).map(({ value, count }) => ({
    value,
    label: label ? label(value) : value,
    count,
  }))

  if (selected !== '' && !options.some((option) => option.value === selected)) {
    // No count while nothing has loaded yet: a 0 there would be a guess, not a result.
    const chosen: FacetOption = { value: selected, label: label ? label(selected) : selected }
    if (counts) chosen.count = 0
    options.push(chosen)
    options.sort((a, b) => a.value.localeCompare(b.value))
  }

  return options
}
