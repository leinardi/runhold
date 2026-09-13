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

import { describe, expect, it, vi } from 'vitest'
import { nextTick, reactive, ref } from 'vue'
import { useResourceFilters } from './useResourceFilters'

const route = reactive({ query: {} as Record<string, unknown> })

vi.mock('vue-router', () => ({ useRoute: () => route }))

describe('useResourceFilters', () => {
  it('starts cleared unless a facet is seeded, and says so', () => {
    const cleared = useResourceFilters({ facets: { status: 'all', node: '' } })
    expect(cleared.hasFilters.value).toBe(false)

    const seeded = useResourceFilters({ facets: { status: 'all', node: '' }, initial: { node: 'n1' } })
    expect(seeded.facets.node.value).toBe('n1')
    expect(seeded.hasFilters.value).toBe(true)
  })

  it('counts search, facets and page-owned narrowing, and trims only when asked', () => {
    const extra = ref(false)
    const filters = useResourceFilters({ facets: { safe: false }, extraActive: () => extra.value })

    filters.searchQuery.value = ' '
    expect(filters.hasFilters.value).toBe(true)
    const trimmed = useResourceFilters({ facets: { safe: false }, trimSearch: true })
    trimmed.searchQuery.value = ' '
    expect(trimmed.hasFilters.value).toBe(false)

    filters.searchQuery.value = ''
    filters.facets.safe.value = true
    expect(filters.hasFilters.value).toBe(true)
    filters.facets.safe.value = false
    expect(filters.hasFilters.value).toBe(false)
    extra.value = true
    expect(filters.hasFilters.value).toBe(true)
  })

  it('restores every cleared value, including seeded ones, then runs onClear', () => {
    const onClear = vi.fn()
    const filters = useResourceFilters({ facets: { chip: 'all', type: '' }, initial: { chip: 'failing' }, onClear })
    filters.searchQuery.value = 'api'
    filters.facets.type.value = 'swarm'

    filters.clearFilters()

    expect(filters.searchQuery.value).toBe('')
    expect(filters.facets.chip.value).toBe('all')
    expect(filters.facets.type.value).toBe('')
    expect(onClear).toHaveBeenCalledOnce()
  })

  it('seeds search from the route key, and follows it only with followRoute', async () => {
    route.query = { q: 'first' }
    const seeded = useResourceFilters({ facets: {}, searchRouteKey: 'q' })
    const following = useResourceFilters({ facets: {}, searchRouteKey: 'q', followRoute: true })
    expect(seeded.searchQuery.value).toBe('first')

    route.query = { q: 'second' }
    await nextTick()

    expect(seeded.searchQuery.value).toBe('first')
    expect(following.searchQuery.value).toBe('second')

    seeded.syncSearchFromRoute()
    expect(seeded.searchQuery.value).toBe('second')
  })
})
