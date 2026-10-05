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

import { computed, type ComputedRef, type Ref } from 'vue'
import { useQueryFlag, useQueryParam, useQueryReset } from '@/composables/useQueryParam'

type FacetValue = string | boolean

// A facet cleared to false is a boolean toggle, not a facet that can only ever be false.
type Widen<T> = T extends boolean ? boolean : T

type FacetRefs<F extends Record<string, FacetValue>> = { [K in keyof F]: Ref<Widen<F[K]>> }

export interface ResourceFilterOptions<F extends Record<string, FacetValue>> {
  /** Each facet's cleared value — what clearFilters restores and what hasFilters compares against. */
  facets: F
  /** The URL query key a facet is kept under, where it is not the facet's own name. */
  queryKeys?: { [K in keyof F]?: string }
  /**
   * Canonicalises a string facet's URL value, or vets a boolean one; undefined rejects it and the
   * facet stays cleared.
   */
  parsers?: { [K in keyof F]?: (raw: string) => string | undefined }
  /** The URL query key the search box is kept under; q unless the page says otherwise. */
  searchKey?: string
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
}

// The search box is written once typing pauses: a typed word is one history write, not one per
// letter, which keeps a long search inside the browser's history-write rate limit.
const SEARCH_IDLE_MS = 400

/**
 * The search-plus-facets state every list page keeps: the search box, one value per facet, whether
 * anything narrows the list, and the reset behind "Clear filters". Each lives in the URL
 * (useQueryParam), so Back, reload and a shared link restore the view. Chrome stays in FilterBar.
 */
export function useResourceFilters<F extends Record<string, FacetValue>>(
  options: ResourceFilterOptions<F>,
): ResourceFilters<F> {
  const searchQuery = useQueryParam(options.searchKey ?? 'q', '', { idleMs: SEARCH_IDLE_MS })
  const reset = useQueryReset()
  const keys = Object.keys(options.facets) as (keyof F & string)[]
  const facets = {} as FacetRefs<F>
  for (const key of keys) {
    const cleared = options.facets[key]
    const queryKey = options.queryKeys?.[key] ?? key
    facets[key] = (typeof cleared === 'boolean'
      ? useQueryFlag(queryKey, options.parsers?.[key])
      : useQueryParam(queryKey, cleared as string, { parse: options.parsers?.[key] })) as FacetRefs<F>[typeof key]
  }

  const hasFilters = computed(() => {
    const search = options.trimSearch ? searchQuery.value.trim() : searchQuery.value
    return search !== ''
      || keys.some((key) => facets[key].value !== options.facets[key])
      || (options.extraActive?.() ?? false)
  })

  // One URL write for the whole reset, the page's own onClear state included.
  function clearFilters() {
    reset(() => {
      searchQuery.value = ''
      for (const key of keys) facets[key].value = options.facets[key] as Widen<F[typeof key]>
      options.onClear?.()
    })
  }

  return { searchQuery, facets, hasFilters, clearFilters }
}
