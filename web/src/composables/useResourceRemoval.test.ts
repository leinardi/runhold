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

import { describe, it, expect, vi, beforeEach } from 'vitest'
import { defineComponent } from 'vue'
import { flushPromises } from '@vue/test-utils'
import { makeQueryClient, mountWithQuery } from '@/test/mountQuery'
import { agentReadKeys } from '@/api/agentReads'
import { useResourceRemoval, type RemovalTarget } from './useResourceRemoval'

vi.mock('@/api/mutations', () => ({
  deleteNetwork: vi.fn().mockResolvedValue(undefined),
  deleteVolume: vi.fn().mockResolvedValue(undefined),
  deleteConfig: vi.fn().mockResolvedValue(undefined),
  deleteSecret: vi.fn().mockResolvedValue(undefined),
}))

vi.mock('@/composables/useToast', () => ({
  useToast: () => ({ success: vi.fn(), error: vi.fn() }),
}))

function removal(overrides: Partial<RemovalTarget>): RemovalTarget {
  return {
    kind: 'network',
    id: 'net-1',
    name: 'net-1',
    scope: 'cluster',
    usedBy: [],
    safeToRemove: 'yes',
    blockedReason: null,
    protectedByLabel: false,
    ...overrides,
  } as RemovalTarget
}

function mountRemoval() {
  const queryClient = makeQueryClient()
  let api: ReturnType<typeof useResourceRemoval> | undefined

  mountWithQuery(defineComponent({
    setup() {
      api = useResourceRemoval()
      return {}
    },
    template: '<div/>',
  }), { queryClient })

  return { queryClient, removal: api! }
}

describe('useResourceRemoval inspect eviction', () => {
  beforeEach(() => vi.clearAllMocks())

  // The inspect is keyed outside the list roots a removal invalidates, so nothing else would clear
  // it: an object recreated with the same identity inside the stale window would be shown the
  // removed one's document.
  it.each([
    ['network', removal({ kind: 'network', id: 'net-1' }), agentReadKeys.inspectNetwork('net-1')],
    ['config', removal({ kind: 'config', id: 'cfg-1' }), agentReadKeys.inspectConfig('cfg-1')],
    ['secret', removal({ kind: 'secret', id: 'sec-1' }), agentReadKeys.inspectSecret('sec-1')],
    [
      'volume',
      removal({ kind: 'volume', id: 'data', agentId: 'agent-1', scope: 'node' }),
      agentReadKeys.inspectVolume('agent-1', 'data'),
    ],
  ] as const)('evicts the removed %s inspect', async (_kind, target, key) => {
    const { queryClient, removal: api } = mountRemoval()
    queryClient.setQueryData(key, { Name: 'removed' })

    api.open(target)
    await api.confirm(false)
    await flushPromises()

    expect(queryClient.getQueryState(key)).toBeUndefined()
  })

  // A bare volume name names different data on different nodes; only the removed node's goes.
  it('keeps the same volume name on another node', async () => {
    const { queryClient, removal: api } = mountRemoval()
    const other = agentReadKeys.inspectVolume('agent-2', 'data')
    queryClient.setQueryData(other, { Name: 'data' })

    api.open(removal({ kind: 'volume', id: 'data', agentId: 'agent-1', scope: 'node' }))
    await api.confirm(false)
    await flushPromises()

    expect(queryClient.getQueryData(other)).toEqual({ Name: 'data' })
  })
})
