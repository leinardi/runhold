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
vi.mock('@/api/agents', () => ({
  agentKeys: { list: () => ['agents', 'list'] },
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
    expect(result!.unhealthyAgents.value).toHaveLength(0)
    expect(result!.unhealthyAgentCount.value).toBe(0)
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

  it('unhealthyAgents combines offline and degraded (offline first)', () => {
    const { unhealthyAgents, unhealthyAgentCount } = mountComposable([
      makeAgent({ status: 'offline', agentId: 'off-1' }),
      makeAgent({ status: 'degraded', agentId: 'deg-1' }),
      makeAgent({ status: 'online', agentId: 'ok-1' }),
    ])
    expect(unhealthyAgentCount.value).toBe(2)
    const ids = unhealthyAgents.value.map((a) => a.agentId)
    expect(ids).toContain('off-1')
    expect(ids).toContain('deg-1')
    expect(ids).not.toContain('ok-1')
  })

  it('returns zero counts when all agents are online', () => {
    const { offlineAgentCount, degradedAgentCount, unhealthyAgentCount } = mountComposable([
      makeAgent({ agentId: 'a1', status: 'online' }),
      makeAgent({ status: 'online', agentId: 'a2' }),
    ])
    expect(offlineAgentCount.value).toBe(0)
    expect(degradedAgentCount.value).toBe(0)
    expect(unhealthyAgentCount.value).toBe(0)
  })
})
