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

import { describe, it, expect, vi } from 'vitest'
import { mount, flushPromises } from '@vue/test-utils'
import { QueryClient, VueQueryPlugin } from '@tanstack/vue-query'
import WorkloadsPage from './WorkloadsPage.vue'
import WorkloadCard from '@/components/WorkloadCard.vue'
import { makeTestI18n } from '@/test/i18n'
import type { Service } from '@/api/services'

const routeMocks = vi.hoisted(() => ({ query: {} as Record<string, string> }))

vi.mock('vue-router', () => ({
  useRoute: () => ({ query: routeMocks.query }),
}))

const servicesFixture = vi.hoisted(() => [] as unknown as Service[])
const nodesFixture = vi.hoisted(() => [] as unknown[])
const agentsFixture = vi.hoisted(() => [] as unknown[])
const tasksFixture = vi.hoisted(() => [] as unknown[])

vi.mock('@/api/services', () => ({
  serviceKeys: { list: (params?: unknown) => ['services', 'list', params ?? {}] },
  listServices: vi.fn().mockImplementation(() => Promise.resolve({ items: servicesFixture, total: servicesFixture.length })),
}))

vi.mock('@/api/nodes', () => ({
  nodeKeys: { list: () => ['nodes', 'list'] },
  listNodes: vi.fn().mockImplementation(() => Promise.resolve(nodesFixture)),
}))

vi.mock('@/api/agents', () => ({
  agentKeys: { list: () => ['agents', 'list'] },
  listAgents: vi.fn().mockImplementation(() => Promise.resolve(agentsFixture)),
}))

vi.mock('@/api/tasks', () => ({
  taskKeys: { list: (params?: unknown) => ['tasks', 'list', params ?? {}] },
  listTasks: vi.fn().mockImplementation(() => Promise.resolve({ items: tasksFixture, total: tasksFixture.length })),
}))

function mountPage() {
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return mount(WorkloadsPage, {
    global: {
      stubs: {
        WorkloadCard: true,
        SkeletonCard: true,
        EmptyState: true,
        SearchInput: true,
        FilterChip: true,
      },
      plugins: [makeTestI18n(), [VueQueryPlugin, { queryClient }]],
    },
  })
}

function cardStaleProp(wrapper: ReturnType<typeof mount>, serviceId: string): unknown {
  const card = wrapper.findAllComponents(WorkloadCard).find((c) => c.props('service').serviceId === serviceId)
  return card?.props('stale')
}

describe('WorkloadsPage staleness gating', () => {
  it('marks a service stale from the backend agent-offline flag even with no offline-node join', async () => {
    servicesFixture.splice(0, servicesFixture.length, {
      serviceId: 'svc-flagged',
      name: 'flagged',
      imageRef: 'nginx:1.27',
      mode: 'replicated',
      flags: ['agent-offline'],
    } as unknown as Service)
    nodesFixture.splice(0, nodesFixture.length)
    agentsFixture.splice(0, agentsFixture.length)
    tasksFixture.splice(0, tasksFixture.length)

    const wrapper = mountPage()
    await flushPromises()

    expect(cardStaleProp(wrapper, 'svc-flagged')).toBe(true)
  })

  it('does not mark a service stale from a historical (non-running) task on an offline node', async () => {
    servicesFixture.splice(0, servicesFixture.length, {
      serviceId: 'svc-rescheduled',
      name: 'rescheduled',
      imageRef: 'nginx:1.27',
      mode: 'replicated',
      flags: [],
    } as unknown as Service)
    nodesFixture.splice(0, nodesFixture.length)
    agentsFixture.splice(0, agentsFixture.length, { nodeId: 'node-offline', status: 'offline' })
    tasksFixture.splice(0, tasksFixture.length,
      { taskId: 'task-old', serviceId: 'svc-rescheduled', nodeId: 'node-offline', desiredState: 'shutdown' },
      { taskId: 'task-current', serviceId: 'svc-rescheduled', nodeId: 'node-online', desiredState: 'running' },
    )

    const wrapper = mountPage()
    await flushPromises()

    expect(cardStaleProp(wrapper, 'svc-rescheduled')).toBe(false)
  })

  it('marks a service stale when its currently-desired task node is offline', async () => {
    servicesFixture.splice(0, servicesFixture.length, {
      serviceId: 'svc-live-offline',
      name: 'live-offline',
      imageRef: 'nginx:1.27',
      mode: 'replicated',
      flags: [],
    } as unknown as Service)
    nodesFixture.splice(0, nodesFixture.length)
    agentsFixture.splice(0, agentsFixture.length, { nodeId: 'node-offline', status: 'offline' })
    tasksFixture.splice(0, tasksFixture.length,
      { taskId: 'task-current', serviceId: 'svc-live-offline', nodeId: 'node-offline', desiredState: 'running' },
    )

    const wrapper = mountPage()
    await flushPromises()

    expect(cardStaleProp(wrapper, 'svc-live-offline')).toBe(true)
  })
})

describe('WorkloadsPage attention filter', () => {
  it('includes active rollbacks but excludes completed rollbacks', async () => {
    routeMocks.query = { filter: 'attention' }
    servicesFixture.splice(0, servicesFixture.length,
      {
        serviceId: 'svc-completed',
        name: 'completed',
        imageRef: 'nginx:1.27',
        mode: 'replicated',
        replicasDesired: 2,
        replicasRunning: 2,
        flags: ['rollback-detected'],
        forensics: { rollbackPhase: 'completed' },
      } as unknown as Service,
      {
        serviceId: 'svc-paused',
        name: 'paused',
        imageRef: 'nginx:1.27',
        mode: 'replicated',
        replicasDesired: 2,
        replicasRunning: 2,
        flags: ['rollback-detected'],
        forensics: { rollbackPhase: 'paused' },
      } as unknown as Service,
    )
    nodesFixture.splice(0, nodesFixture.length)
    agentsFixture.splice(0, agentsFixture.length)
    tasksFixture.splice(0, tasksFixture.length)

    const wrapper = mountPage()
    await flushPromises()

    const cards = wrapper.findAllComponents(WorkloadCard)
    expect(cards).toHaveLength(1)
    expect(cards[0].props('service').serviceId).toBe('svc-paused')
  })
})
