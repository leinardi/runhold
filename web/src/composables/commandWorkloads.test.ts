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

import { describe, expect, it, vi, beforeEach } from 'vitest'
import { defineComponent, ref, type Ref } from 'vue'
import { mount } from '@vue/test-utils'
import { useCommandWorkloads } from './commandWorkloads'
import { makeWorkload } from '@/test/fixtures'
import { matchCommands } from '@/lib/commandMatch'

// The two workload lists share the workloads root key, so the mock answers by the type parameter.
const dataByType = vi.hoisted(() => ({} as Record<string, unknown>))
const enabledByType = vi.hoisted(() => ({} as Record<string, unknown>))

vi.mock('@tanstack/vue-query', () => ({
  useQuery: (opts: { queryKey: readonly unknown[]; enabled: unknown }) => {
    const type = (opts.queryKey[2] as { type: string }).type
    enabledByType[type] = opts.enabled
    return { data: ref(dataByType[type]) }
  },
}))

const t = (key: string, params?: Record<string, unknown>) => `${key}:${JSON.stringify(params ?? {})}`

function mountWorkloads(active: Ref<boolean>) {
  let result!: ReturnType<typeof useCommandWorkloads>
  mount(defineComponent({ setup() { result = useCommandWorkloads(active, t); return () => null } }))

  return result
}

const media = makeWorkload({ id: 'cmp_media_web', type: 'compose', name: 'web', project: 'media', imageRef: 'nginx:1.27', updateState: 'update-available', refreshBlockedReason: null })
const tools = makeWorkload({ id: 'cmp_tools_db', type: 'compose', name: 'db', project: 'tools', imageRef: 'postgres:16', updateState: 'up-to-date' })
const scratch = makeWorkload({ id: 'ctr_scratch', type: 'standalone', name: 'scratch', project: null, imageRef: 'alpine:3' })

// QA-106: the palette's Workloads group lists Compose and standalone workloads, not only Swarm.
describe('useCommandWorkloads', () => {
  beforeEach(() => {
    dataByType.compose = { items: [media, tools] }
    dataByType.standalone = { items: [scratch] }
  })

  it('fetches both kinds only while the palette is open', () => {
    const active = ref(false)
    mountWorkloads(active)

    expect(enabledByType.compose).toBe(active)
    expect(enabledByType.standalone).toBe(active)
  })

  it('lists Compose and standalone workloads, routed by their own ids', () => {
    const { workloadCandidates } = mountWorkloads(ref(true))

    expect(workloadCandidates.value.map((c) => [c.group, c.label, c.route])).toEqual([
      ['workloads', 'web', '/workloads/cmp_media_web'],
      ['workloads', 'db', '/workloads/cmp_tools_db'],
      ['workloads', 'scratch', '/workloads/ctr_scratch'],
    ])
    expect(workloadCandidates.value[0].hint).toBe('media · nginx:1.27')
  })

  it('finds a Compose service by its project', () => {
    const { workloadCandidates } = mountWorkloads(ref(true))

    const found = matchCommands(workloadCandidates.value, 'media web', 10).map((c) => c.id)
    expect(found).toEqual(['workload-cmp_media_web'])
  })

  it('offers a Compose workload with an update as a refresh opportunity that opens its confirm', () => {
    const { composeRefreshCandidates } = mountWorkloads(ref(true))

    const items = composeRefreshCandidates(undefined)
    expect(items).toHaveLength(1)
    expect(items[0]).toMatchObject({
      group: 'maintenance',
      danger: true,
      route: '/workloads/cmp_media_web?confirm=refresh-digest',
      hint: 'nginx:1.27',
    })
    expect(items[0].label).toContain('media/web')
  })

  it('blocks the opportunity with the server\'s reason, then the offline one', () => {
    dataByType.compose = { items: [{ ...media, refreshBlockedReason: 'Pinned by policy' }] }
    const { composeRefreshCandidates } = mountWorkloads(ref(true))

    expect(composeRefreshCandidates('All agents offline')[0]).toMatchObject({ blockedReason: 'Pinned by policy' })
    expect(composeRefreshCandidates('All agents offline')[0].route).toBeUndefined()
  })
})
