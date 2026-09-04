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
import { mount, flushPromises } from '@vue/test-utils'
import { QueryClient, VueQueryPlugin } from '@tanstack/vue-query'
import NodeDetailPage from './NodeDetailPage.vue'
import { makeTestI18n } from '@/test/i18n'
import type { Node } from '@/api/nodes'

const routeMocks = vi.hoisted(() => ({ query: {} as Record<string, string> }))
const routerMocks = vi.hoisted(() => ({ push: vi.fn(), replace: vi.fn() }))
const sessionMocks = vi.hoisted(() => ({ isAdmin: { value: false } }))

vi.mock('vue-router', () => ({
  useRoute: () => ({ params: { nodeId: 'node-1' }, query: routeMocks.query }),
  useRouter: () => routerMocks,
}))

vi.mock('@/composables/useSession', () => ({
  useSession: () => ({ isAdmin: sessionMocks.isAdmin }),
}))

// fallow-ignore-next-line code-duplication
vi.mock('@/composables/useToast', () => ({
  useToast: () => ({ error: vi.fn(), success: vi.fn() }),
}))

vi.mock('@/api/errors', () => ({
  errorMessage: (_err: unknown, fallback: string) => fallback,
}))

const problemFixtures = vi.hoisted(() => ({ items: [] as unknown[] }))

const nodeFixture = vi.hoisted(() => ({
  nodeId: 'node-1',
  hostname: 'castor',
  role: 'worker',
  availability: 'active',
  status: 'ready',
  engineVersion: '27.0.0',
  agentStatus: 'online',
  lastSeenAt: '2026-01-01T00:00:00Z',
} as unknown as Node))

vi.mock('@/api/nodes', () => ({
  nodeKeys: { detail: (id: string) => ['nodes', 'detail', id] },
  getNode: vi.fn().mockResolvedValue(nodeFixture),
  inspectNode: vi.fn().mockResolvedValue({}),
}))

vi.mock('@/api/tasks', () => ({
  taskKeys: { list: (params?: unknown) => ['tasks', 'list', params ?? {}] },
  listTasks: vi.fn().mockResolvedValue({ items: [], total: 0 }),
}))

vi.mock('@/api/audit', () => ({
  auditKeys: { list: (params?: unknown) => ['audit', 'list', params ?? {}] },
  listAuditEvents: vi.fn().mockResolvedValue({ events: [], total: 0 }),
}))

vi.mock('@/api/services', () => ({
  serviceKeys: { list: () => ['services', 'list'] },
  listServices: vi.fn().mockResolvedValue({ items: [], total: 0 }),
}))

vi.mock('@/api/images', () => ({
  imageKeys: { list: () => ['images', 'list'] },
  listImages: vi.fn().mockResolvedValue({ items: [], total: 0 }),
}))

vi.mock('@/api/mutations', () => ({
  prunePlanForNode: vi.fn().mockResolvedValue({ result: 'ok', prune: {}, prunePolicy: {} }),
}))

vi.mock('@/api/maintenance', () => ({
  maintenanceKeys: { nodePrunePlan: (id: string) => ['maintenance', 'node-prune-plan', id] },
}))

vi.mock('@/api/problems', () => ({
  problemKeys: { all: ['problems'], list: () => ['problems', 'list'] },
  listProblems: vi.fn().mockImplementation(() => Promise.resolve({
    items: problemFixtures.items,
    total: problemFixtures.items.length,
  })),
}))

const globalStubs = {
  InspectDrawer: true,
  RunOutcome: true,
  PrunePlanCategories: true,
}

function mountPage() {
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return mount(NodeDetailPage, {
    global: {
      stubs: globalStubs,
      plugins: [makeTestI18n(), [VueQueryPlugin, { queryClient }]],
    },
  })
}

describe('NodeDetailPage command palette deep link', () => {
  beforeEach(() => {
    routeMocks.query = {}
    routerMocks.push.mockClear()
    routerMocks.replace.mockClear()
    sessionMocks.isAdmin.value = false
    vi.clearAllMocks()
  })

  it('consumes ?preview=prune for an admin and strips the query param once the node has loaded', async () => {
    sessionMocks.isAdmin.value = true
    routeMocks.query = { preview: 'prune' }
    mountPage()
    await flushPromises()

    expect(routerMocks.replace).toHaveBeenCalledWith({ query: {} })
  })

  it('does not error when the node agent is offline', async () => {
    sessionMocks.isAdmin.value = true
    routeMocks.query = { preview: 'prune' }
    const { getNode } = await import('@/api/nodes')
    vi.mocked(getNode).mockResolvedValueOnce({ ...nodeFixture, agentStatus: 'offline' })

    const wrapper = mountPage()
    await flushPromises()

    expect(wrapper.text()).toContain('castor')
  })

  // Node-scoped prune preview dispatches to an admin-only endpoint — a pasted/bookmarked link
  // must not consume itself (and thus not trigger anything) for a viewer.
  it('does not consume ?preview=prune for a viewer', async () => {
    sessionMocks.isAdmin.value = false
    routeMocks.query = { preview: 'prune' }
    mountPage()
    await flushPromises()

    expect(routerMocks.replace).not.toHaveBeenCalled()
  })
})

// Prune preview auto-loads (showPrune defaults to true) as soon as the node card is visible —
// unlike every other mutating/admin-only surface on this page, it isn't behind an explicit
// click. It must never dispatch POST /nodes/{id}/prune/plan for a non-admin just from opening
// the page.
describe('NodeDetailPage prune preview admin gate', () => {
  beforeEach(() => {
    sessionMocks.isAdmin.value = false
    vi.clearAllMocks()
  })

  it('does not call prunePlanForNode for a viewer, even though the card is open by default', async () => {
    const { prunePlanForNode } = await import('@/api/mutations')
    mountPage()
    await flushPromises()

    expect(prunePlanForNode).not.toHaveBeenCalled()
  })

  it('shows an admin-only note instead of the dry-run content for a viewer', async () => {
    const wrapper = mountPage()
    await flushPromises()

    expect(wrapper.text()).toContain('Prune preview requires the admin role.')
  })

  it('calls prunePlanForNode for an admin on an online node', async () => {
    sessionMocks.isAdmin.value = true
    const { prunePlanForNode } = await import('@/api/mutations')
    mountPage()
    await flushPromises()

    expect(prunePlanForNode).toHaveBeenCalledWith('node-1')
  })
})

// The reading comes from this node's own agent, and the verdict on it comes from the problems
// projection — never from this page comparing a percentage against a threshold it guessed.
describe('NodeDetailPage disk telemetry', () => {
  const telemetry = {
    diskUsedPercent: 91.2,
    diskTotalBytes: 120_000_000_000,
    reclaimableBytes: 8_200_000_000,
    collectedAt: '2026-06-03T14:30:00Z',
  }

  beforeEach(() => {
    problemFixtures.items = []
    sessionMocks.isAdmin.value = false
    vi.clearAllMocks()
  })

  it('shows the reclaimable figure and what it is a share of', async () => {
    const { getNode } = await import('@/api/nodes')
    vi.mocked(getNode).mockResolvedValue({ ...nodeFixture, telemetry } as unknown as Node)

    const wrapper = mountPage()
    await flushPromises()

    expect(wrapper.text()).toContain('8.2 GB')
    expect(wrapper.text()).toContain('91% of 120.0 GB used')
  })

  it('says no reading has arrived rather than showing a zero', async () => {
    const { getNode } = await import('@/api/nodes')
    vi.mocked(getNode).mockResolvedValue(nodeFixture)

    const wrapper = mountPage()
    await flushPromises()

    expect(wrapper.text()).toContain('no reading reported yet')
    expect(wrapper.find('.disktag').exists()).toBe(false)
  })

  it('badges the head with the verdict the projection reported for this node', async () => {
    const { getNode } = await import('@/api/nodes')
    vi.mocked(getNode).mockResolvedValue({ ...nodeFixture, telemetry } as unknown as Node)
    problemFixtures.items = [{
      id: 'node_disk_pressure:node:node-1',
      kind: 'node_disk_pressure',
      severity: 'warn',
      title: 'castor',
      detail: 'disk 91% used',
      targetType: 'node',
      targetId: 'node-1',
      nodeId: 'node-1',
    }]

    const wrapper = mountPage()
    await flushPromises()

    const tag = wrapper.get('.disktag')
    expect(tag.text()).toContain('Disk pressure')
    expect(tag.classes()).toContain('warn')
  })

  // An offline agent's last reading stopped being true when its heartbeat did.
  it('marks an offline agent\'s reading stale instead of reporting it', async () => {
    const { getNode } = await import('@/api/nodes')
    vi.mocked(getNode).mockResolvedValue({ ...nodeFixture, telemetry, agentStatus: 'offline' } as unknown as Node)

    const wrapper = mountPage()
    await flushPromises()

    expect(wrapper.text()).toContain('unknown · stale')
    expect(wrapper.text()).not.toContain('91% of 120.0 GB used')
  })
})

// A degraded agent's socket is up and its host readings keep arriving; only its Docker daemon is
// unreachable. Actions stay disabled, but the reading is current — and the projection reports
// pressure for that node, so hiding it here would make this page contradict the dashboard.
describe('NodeDetailPage disk telemetry on a degraded agent', () => {
  beforeEach(() => {
    problemFixtures.items = []
    sessionMocks.isAdmin.value = false
    vi.clearAllMocks()
  })

  it('keeps showing the reading and the verdict while the agent is degraded', async () => {
    const { getNode } = await import('@/api/nodes')
    vi.mocked(getNode).mockResolvedValue({
      ...nodeFixture,
      agentStatus: 'degraded',
      telemetry: {
        diskUsedPercent: 91.2,
        diskTotalBytes: 120_000_000_000,
        reclaimableBytes: 8_200_000_000,
        collectedAt: '2026-06-03T14:30:00Z',
      },
    } as unknown as Node)
    problemFixtures.items = [{
      id: 'node_disk_pressure:node:node-1',
      kind: 'node_disk_pressure',
      severity: 'warn',
      title: 'castor',
      detail: 'disk 91% used',
      targetType: 'node',
      targetId: 'node-1',
      nodeId: 'node-1',
    }]

    const wrapper = mountPage()
    await flushPromises()

    expect(wrapper.text()).toContain('91% of 120.0 GB used')
    expect(wrapper.get('.disktag').text()).toContain('Disk pressure')
  })
})
