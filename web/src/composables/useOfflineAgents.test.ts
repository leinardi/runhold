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

/* eslint-disable vue/one-component-per-file */
import { describe, it, expect, vi, beforeEach } from 'vitest'
import { defineComponent, ref } from 'vue'
import { mount } from '@vue/test-utils'
import { useOfflineAgents } from '@/composables/useOfflineAgents'
import type { Agent } from '@/api/agents'
import { makeAgent } from '@/test/fixtures'

const { mockUseQuery } = vi.hoisted(() => ({ mockUseQuery: vi.fn() }))

vi.mock('@tanstack/vue-query', () => ({ useQuery: mockUseQuery }))
vi.mock('@/api/agents', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/api/agents')>()),
  listAgents: vi.fn(),
}))

function mountComposable(agents: Agent[]) {
  mockUseQuery.mockReturnValue({ data: ref(agents) })
  let result: ReturnType<typeof useOfflineAgents>
  mount(defineComponent({
    setup() { result = useOfflineAgents() },
    template: '<div/>',
  }))
  return result!
}

describe('useOfflineAgents', () => {
  beforeEach(() => vi.clearAllMocks())

  it('returns empty lists when data is undefined', () => {
    mockUseQuery.mockReturnValue({ data: ref(undefined) })
    let result: ReturnType<typeof useOfflineAgents>
    mount(defineComponent({
      setup() { result = useOfflineAgents() },
      template: '<div/>',
    }))
    expect(result!.offlineAgents.value).toHaveLength(0)
    expect(result!.degradedAgents.value).toHaveLength(0)
  })

  it('filters offline agents correctly', () => {
    const { offlineAgents, offlineAgentCount } = mountComposable([
      makeAgent({ agentId: 'a1', status: 'online' }),
      makeAgent({ status: 'offline', agentId: 'a2' }),
      makeAgent({ status: 'degraded', agentId: 'a3' }),
    ])
    expect(offlineAgents.value).toHaveLength(1)
    expect(offlineAgents.value[0].agentId).toBe('a2')
    expect(offlineAgentCount.value).toBe(1)
  })

  it('filters degraded agents correctly', () => {
    const { degradedAgents, degradedAgentCount } = mountComposable([
      makeAgent({ agentId: 'a1', status: 'online' }),
      makeAgent({ status: 'offline', agentId: 'a2' }),
      makeAgent({ status: 'degraded', agentId: 'a3' }),
      makeAgent({ status: 'degraded', agentId: 'a4' }),
    ])
    expect(degradedAgents.value).toHaveLength(2)
    expect(degradedAgents.value.map((a) => a.agentId)).toEqual(['a3', 'a4'])
    expect(degradedAgentCount.value).toBe(2)
  })

  // A revoked agent keeps the offline status its teardown wrote, but nobody is waiting for it: an
  // admin withdrew its credential on purpose. Counting it here would raise the shell-wide outage
  // banner for every retired host, permanently — the alarm the controller suppresses its offline
  // event to avoid.
  it('leaves a revoked agent out of both lists, whatever status it kept', () => {
    const { offlineAgents, offlineAgentCount, degradedAgents, degradedAgentCount } = mountComposable([
      makeAgent({ agentId: 'a1', status: 'online' }),
      makeAgent({ agentId: 'a2', status: 'offline', revokedAt: '2026-09-18T09:00:00Z' }),
      makeAgent({ agentId: 'a3', status: 'degraded', revokedAt: '2026-09-18T09:00:00Z' }),
      makeAgent({ agentId: 'a4', status: 'offline' }),
    ])

    expect(offlineAgents.value.map((agent) => agent.agentId)).toEqual(['a4'])
    expect(offlineAgentCount.value).toBe(1)
    expect(degradedAgents.value).toHaveLength(0)
    expect(degradedAgentCount.value).toBe(0)
  })

  it('returns zero counts when all agents are online', () => {
    const { offlineAgentCount, degradedAgentCount } = mountComposable([
      makeAgent({ agentId: 'a1', status: 'online' }),
      makeAgent({ status: 'online', agentId: 'a2' }),
    ])
    expect(offlineAgentCount.value).toBe(0)
    expect(degradedAgentCount.value).toBe(0)
  })
})
