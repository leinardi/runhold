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

import { afterEach, describe, expect, it, vi } from 'vitest'
import { createApp, defineComponent, effectScope, ref, type EffectScope } from 'vue'
import type { Router } from 'vue-router'
import { routerAt, urlOf } from '@/test/router'
import { useResourceFilters, type ResourceFilterOptions } from './useResourceFilters'

type Facets = Record<string, string | boolean>

const scopes: EffectScope[] = []
let router: Router

afterEach(() => {
  for (const scope of scopes.splice(0)) scope.stop()
})

// Each call stands for one list page: its own scope, run in an app the router is installed in.
async function filtersAt<F extends Facets>(url: string, options: ResourceFilterOptions<F>) {
  router = await routerAt(url)
  const app = createApp(defineComponent({ render: () => null }))
  app.use(router)
  const scope = effectScope()
  scopes.push(scope)

  return app.runWithContext(() => scope.run(() => useResourceFilters(options)))!
}

async function settled() {
  for (let i = 0; i < 10; i++) await Promise.resolve()
}

describe('useResourceFilters', () => {
  it('starts cleared unless the URL narrows it, and says so', async () => {
    const cleared = await filtersAt('/containers', { facets: { status: 'all', node: '' } })
    expect(cleared.hasFilters.value).toBe(false)

    const seeded = await filtersAt('/containers?node=n1', { facets: { status: 'all', node: '' } })
    expect(seeded.facets.node.value).toBe('n1')
    expect(seeded.hasFilters.value).toBe(true)
  })

  it('reads a facet under its query key, through its parser', async () => {
    const filters = await filtersAt('/workloads?filter=attention&type=bogus', {
      facets: { chip: 'all', type: '' },
      queryKeys: { chip: 'filter' },
      parsers: {
        chip: (raw) => (raw === 'attention' ? 'needsAttention' : undefined),
        type: (raw) => (raw === 'swarm' ? raw : undefined),
      },
    })

    expect(filters.facets.chip.value).toBe('needsAttention')
    // A value the parser rejects leaves the facet cleared.
    expect(filters.facets.type.value).toBe('')

    await settled()
    expect(urlOf(router)).toBe('/workloads?filter=needsAttention')
  })

  it('seeds the search box from q, or from the key the page names', async () => {
    const plain = await filtersAt('/resources/networks?q=redis', { facets: {} })
    expect(plain.searchQuery.value).toBe('redis')

    const named = await filtersAt('/activity?search=bob', { facets: {}, searchKey: 'search' })
    expect(named.searchQuery.value).toBe('bob')
  })

  it('keeps a boolean facet as key=1, absent while off', async () => {
    const filters = await filtersAt('/resources/volumes?safe=1', { facets: { safe: false, failed: false } })
    expect(filters.facets.safe.value).toBe(true)
    expect(filters.facets.failed.value).toBe(false)

    filters.facets.safe.value = false
    filters.facets.failed.value = true
    await settled()

    expect(urlOf(router)).toBe('/resources/volumes?failed=1')
  })

  it('turns a boolean facet off when its parser rejects it', async () => {
    const filters = await filtersAt('/resources/images?safe=1&failed=1', {
      facets: { safe: false, failed: false },
      parsers: { safe: () => undefined },
    })

    expect(filters.facets.safe.value).toBe(false)
    expect(filters.facets.failed.value).toBe(true)
    await settled()
    expect(urlOf(router)).toBe('/resources/images?failed=1')
  })

  it('counts search, facets and page-owned narrowing, and trims only when asked', async () => {
    const extra = ref(false)
    const filters = await filtersAt('/resources/volumes', { facets: { safe: false }, extraActive: () => extra.value })

    filters.searchQuery.value = ' '
    expect(filters.hasFilters.value).toBe(true)
    const trimmed = await filtersAt('/resources/volumes', { facets: { safe: false }, trimSearch: true })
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

  it('restores every cleared value, including ones the URL set, then runs onClear', async () => {
    const onClear = vi.fn()
    const filters = await filtersAt('/workloads?chip=failing&sort=name', { facets: { chip: 'all', type: '' }, onClear })
    filters.searchQuery.value = 'api'
    filters.facets.type.value = 'swarm'

    filters.clearFilters()
    await settled()

    expect(filters.searchQuery.value).toBe('')
    expect(filters.facets.chip.value).toBe('all')
    expect(filters.facets.type.value).toBe('')
    expect(onClear).toHaveBeenCalledOnce()
    // A key the filters do not own — the sort — survives the clear.
    expect(urlOf(router)).toBe('/workloads?sort=name')
  })
})
