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

import { computed, ref, watch, type ComputedRef, type Ref } from 'vue'
import { useRoute } from 'vue-router'

type FacetValue = string | boolean

// A facet cleared to false is a boolean toggle, not a facet that can only ever be false.
type Widen<T> = T extends boolean ? boolean : T

type FacetRefs<F extends Record<string, FacetValue>> = { [K in keyof F]: Ref<Widen<F[K]>> }

export interface ResourceFilterOptions<F extends Record<string, FacetValue>> {
  /** Each facet's cleared value — what clearFilters restores and what hasFilters compares against. */
  facets: F
  /** Starting values for facets that open narrowed, e.g. seeded from a deep link. */
  initial?: { [K in keyof F]?: Widen<F[K]> }
  /**
   * Route query key the search box is seeded from. With followRoute the box also follows that key
   * while the page stays mounted, so a second deep link to the same page re-scopes it.
   */
  searchRouteKey?: string
  followRoute?: boolean
  /** Ignore surrounding whitespace when deciding whether the search narrows the list. */
  trimSearch?: boolean
  /** A narrowing the page owns outside these facets, such as a filter derived from the route. */
  extraActive?: () => boolean
  /** Runs after search and facets are reset, for state the page keeps beside them. */
  onClear?: () => void
}

export interface ResourceFilters<F extends Record<string, FacetValue>> {
  searchQuery: Ref<string>
  facets: FacetRefs<F>
  hasFilters: ComputedRef<boolean>
  clearFilters: () => void
  /** Re-reads the search box from the route key, for a page that resets on its own navigation. */
  syncSearchFromRoute: () => void
}

/**
 * The search-plus-facets state every list page keeps: the search box, one value per facet, whether
 * anything narrows the list, and the reset behind "Clear filters". Chrome stays in FilterBar.
 */
export function useResourceFilters<F extends Record<string, FacetValue>>(
  options: ResourceFilterOptions<F>,
): ResourceFilters<F> {
  const route = options.searchRouteKey ? useRoute() : undefined

  function searchFromRoute(): string {
    const raw = route?.query?.[options.searchRouteKey as string]
    return typeof raw === 'string' ? raw : ''
  }

  const searchQuery = ref(searchFromRoute())
  const keys = Object.keys(options.facets) as (keyof F)[]
  const facets = {} as FacetRefs<F>
  for (const key of keys) {
    facets[key] = ref(options.initial?.[key] ?? options.facets[key]) as FacetRefs<F>[typeof key]
  }

  if (route && options.followRoute) {
    watch(
      () => route.query?.[options.searchRouteKey as string],
      () => {
        searchQuery.value = searchFromRoute()
      },
    )
  }

  const hasFilters = computed(() => {
    const search = options.trimSearch ? searchQuery.value.trim() : searchQuery.value
    return search !== ''
      || keys.some((key) => facets[key].value !== options.facets[key])
      || (options.extraActive?.() ?? false)
  })

  function clearFilters() {
    searchQuery.value = ''
    for (const key of keys) facets[key].value = options.facets[key] as Widen<F[typeof key]>
    options.onClear?.()
  }

  return {
    searchQuery,
    facets,
    hasFilters,
    clearFilters,
    syncSearchFromRoute: () => {
      searchQuery.value = searchFromRoute()
    },
  }
}
