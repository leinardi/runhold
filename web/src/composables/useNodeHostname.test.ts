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
import { ref } from 'vue'
import { useNodeHostname } from './useNodeHostname'

const data = vi.hoisted(() => ({
  nodes: [] as Record<string, unknown>[],
  agents: [] as Record<string, unknown>[],
}))

vi.mock('@tanstack/vue-query', () => ({
  useQuery: ({ queryKey }: { queryKey: readonly unknown[] }) => ({
    data: ref(queryKey[0] === 'agents' ? data.agents : data.nodes),
  }),
}))

vi.mock('@/api/nodes', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/api/nodes')>()),
  listNodes: vi.fn(),
}))

vi.mock('@/api/agents', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/api/agents')>()),
  listAgents: vi.fn(),
}))

// data-model.md: display_name is what an operator calls a host, hostname is what the machine calls
// itself. Preferring the first is the whole point of having it; falling back to the second is what
// keeps an unnamed agent from showing as a blank.
describe('useNodeHostname', () => {
  beforeEach(() => {
    data.nodes = [{ nodeId: 'node-1', hostname: 'castor' }]
    data.agents = []
  })

  it('prefers the name an operator gave the agent on this node', () => {
    data.agents = [{ agentId: 'agent-1', nodeId: 'node-1', hostname: 'castor', displayName: 'db-primary' }]

    const { hostname } = useNodeHostname('node-1')

    expect(hostname.value).toBe('db-primary')
  })

  it('falls back to the node hostname when the agent has no name of its own', () => {
    data.agents = [{ agentId: 'agent-1', nodeId: 'node-1', hostname: 'castor', displayName: '' }]

    const { hostname } = useNodeHostname('node-1')

    expect(hostname.value).toBe('castor')
  })

  it('falls back to the node hostname when no agent is bound to the node', () => {
    const { hostname } = useNodeHostname('node-1')

    expect(hostname.value).toBe('castor')
  })

  // An id for a node the console has never seen still has to render as something an operator can
  // match against `docker node ls`.
  it('shortens an unknown id rather than rendering nothing', () => {
    const { hostname } = useNodeHostname('node-unknown-and-rather-long')

    expect(hostname.value).toBe('node-unknown')
  })

  it('uses the caller fallback when there is no node id at all', () => {
    const { hostname } = useNodeHostname(null, 'unscheduled')

    expect(hostname.value).toBe('unscheduled')
  })
})
