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
import ContainerDetailPage from './ContainerDetailPage.vue'
import ConfirmDangerDialog from '@/components/ConfirmDangerDialog.vue'
import DropdownMenuItem from '@/components/ui/dropdown-menu/DropdownMenuItem.vue'
import { makeTestI18n } from '@/test/i18n'
import { expectActionDisabled, expectActionEnabled } from '@/test/actions'
import type { Container } from '@/api/containers'
import type { Agent } from '@/api/agents'

const sessionMocks = vi.hoisted(() => ({ isAdmin: { value: false } }))
const routeMocks = vi.hoisted(() => ({ query: {} as Record<string, string> }))
const routerMocks = vi.hoisted(() => ({ push: vi.fn(), replace: vi.fn() }))

vi.mock('@/composables/useSession', () => ({
  useSession: () => ({ isAdmin: sessionMocks.isAdmin }),
}))

vi.mock('vue-router', () => ({
  useRoute: () => ({ params: { containerId: 'ctr-1' }, query: routeMocks.query }),
  useRouter: () => routerMocks,
}))

// fallow-ignore-next-line code-duplication
vi.mock('@/composables/useToast', () => ({
  useToast: () => ({ error: vi.fn(), success: vi.fn() }),
}))

vi.mock('@/api/client', () => ({
  errorMessage: (_err: unknown, fallback: string) => fallback,
}))

vi.mock('@/api/mutations', () => ({
  restartContainer: vi.fn(),
  stopContainer: vi.fn(),
  deleteContainer: vi.fn(),
}))

const containerFixture = vi.hoisted(() => ({
  containerId: 'ctr-1',
  name: 'api.1.abcdef123456',
  imageRef: 'registry.example/api:latest',
  agentId: 'agent-1',
  nodeId: 'node-1',
  status: 'running',
  serviceId: null,
  startedAt: '2026-01-01T00:00:00Z',
  restartCount: 0,
} as unknown as Container))

const onlineAgentFixture = vi.hoisted(() => ([{
  agentId: 'agent-1',
  hostname: 'node-1',
  status: 'online',
  lastSeenAt: '2026-01-01T00:00:00Z',
} as unknown as Agent]))

vi.mock('@/api/containers', () => ({
  containerKeys: {
    detail: (id: string) => ['containers', 'detail', id],
    list: (params?: unknown) => ['containers', 'list', params ?? {}],
  },
  getContainer: vi.fn().mockResolvedValue(containerFixture),
  inspectContainer: vi.fn().mockResolvedValue({}),
  listContainers: vi.fn().mockResolvedValue({ items: [], total: 0 }),
}))

vi.mock('@/api/tasks', () => ({
  taskKeys: { list: (params?: unknown) => ['tasks', 'list', params ?? {}] },
  listTasks: vi.fn().mockResolvedValue({ items: [], total: 0 }),
}))

vi.mock('@/api/audit', () => ({
  auditKeys: { list: (params?: unknown) => ['audit', 'list', params ?? {}] },
  listAuditEvents: vi.fn().mockResolvedValue({ events: [], total: 0 }),
}))

vi.mock('@/api/agents', () => ({
  agentKeys: { list: () => ['agents', 'list'] },
  listAgents: vi.fn().mockResolvedValue(onlineAgentFixture),
}))

vi.mock('@/api/nodes', () => ({
  nodeKeys: { list: () => ['nodes', 'list'] },
  listNodes: vi.fn().mockResolvedValue([]),
}))

vi.mock('@/api/services', () => ({
  serviceKeys: { detail: (id: string) => ['services', 'detail', id] },
  getService: vi.fn().mockResolvedValue(null),
}))

const passThrough = { template: '<div><slot /></div>' }

const globalStubs = {
  RuntimeDrawer: true,
  ConfirmDangerDialog: true,
  LogsSupport: true,
  SiblingList: true,
  // Pass-through so DropdownMenuItem (a leaf stub, inspected via findAllComponents/props below)
  // actually mounts — an opaque `true` stub on DropdownMenu wouldn't render its slot at all.
  DropdownMenu: passThrough,
  DropdownMenuTrigger: passThrough,
  DropdownMenuContent: passThrough,
  DropdownMenuItem: true,
  DropdownMenuSeparator: true,
}

function mountPage() {
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return mount(ContainerDetailPage, {
    global: {
      stubs: globalStubs,
      plugins: [makeTestI18n(), [VueQueryPlugin, { queryClient }]],
    },
  })
}

describe('ContainerDetailPage terminal action gating', () => {
  beforeEach(() => {
    routeMocks.query = {}
    routerMocks.push.mockClear()
    routerMocks.replace.mockClear()
  })

  it('disables the Terminal action for a viewer', async () => {
    sessionMocks.isAdmin.value = false
    const wrapper = mountPage()
    await flushPromises()

    expectActionDisabled(wrapper, 'Terminal', 'Admin role required for terminal access')
  })

  it('enables the Terminal action for an admin on a running container with an online agent', async () => {
    sessionMocks.isAdmin.value = true
    const wrapper = mountPage()
    await flushPromises()

    expectActionEnabled(wrapper, 'Terminal')
  })

  it('disables the Terminal action for an admin when the container is not running', async () => {
    sessionMocks.isAdmin.value = true
    const { getContainer } = await import('@/api/containers')
    vi.mocked(getContainer).mockResolvedValueOnce({ ...containerFixture, status: 'exited' })

    const wrapper = mountPage()
    await flushPromises()

    expectActionDisabled(wrapper, 'Terminal', 'Container is not running')
  })
})

describe('ContainerDetailPage command palette deep links', () => {
  beforeEach(() => {
    routeMocks.query = {}
    routerMocks.push.mockClear()
    routerMocks.replace.mockClear()
  })

  it('opens the restart confirmation for an admin visiting ?confirm=restart and strips the query param', async () => {
    sessionMocks.isAdmin.value = true
    routeMocks.query = { confirm: 'restart' }
    const wrapper = mountPage()
    await flushPromises()

    const dialogs = wrapper.findAllComponents(ConfirmDangerDialog)
    expect(dialogs[0]!.props('open')).toBe(true)
    expect(routerMocks.replace).toHaveBeenCalledWith({ query: {} })
  })

  it('opens the stop confirmation for an admin visiting ?confirm=stop on a running container', async () => {
    sessionMocks.isAdmin.value = true
    routeMocks.query = { confirm: 'stop' }
    const wrapper = mountPage()
    await flushPromises()

    const dialogs = wrapper.findAllComponents(ConfirmDangerDialog)
    expect(dialogs[1]!.props('open')).toBe(true)
  })

  it('does not open the restart confirmation when the container agent is offline', async () => {
    sessionMocks.isAdmin.value = true
    routeMocks.query = { confirm: 'restart' }
    const { listAgents } = await import('@/api/agents')
    vi.mocked(listAgents).mockResolvedValueOnce([{ ...onlineAgentFixture[0]!, status: 'offline' }])

    const wrapper = mountPage()
    await flushPromises()

    for (const dialog of wrapper.findAllComponents(ConfirmDangerDialog)) {
      expect(dialog.props('open')).toBe(false)
    }
  })

  it('never executes restart directly from a deep link — it only opens the confirmation', async () => {
    sessionMocks.isAdmin.value = true
    routeMocks.query = { confirm: 'restart' }
    const { restartContainer } = await import('@/api/mutations')
    mountPage()
    await flushPromises()

    expect(restartContainer).not.toHaveBeenCalled()
  })

  // restart/stop/remove all dispatch to admin-only endpoints — a pasted/bookmarked link must
  // not open a confirmation a viewer's Confirm click would just 403 on.
  it('does not open the restart confirmation for a viewer, even with ?confirm=restart', async () => {
    sessionMocks.isAdmin.value = false
    routeMocks.query = { confirm: 'restart' }
    const wrapper = mountPage()
    await flushPromises()

    for (const dialog of wrapper.findAllComponents(ConfirmDangerDialog)) {
      expect(dialog.props('open')).toBe(false)
    }
    expect(routerMocks.replace).not.toHaveBeenCalled()
  })

  it('does not open the stop confirmation for a viewer, even with ?confirm=stop', async () => {
    sessionMocks.isAdmin.value = false
    routeMocks.query = { confirm: 'stop' }
    const wrapper = mountPage()
    await flushPromises()

    for (const dialog of wrapper.findAllComponents(ConfirmDangerDialog)) {
      expect(dialog.props('open')).toBe(false)
    }
  })
})

// Restart/stop/remove dispatch to admin-only endpoints (server.go's adminRouter group) — the
// bar must never show a viewer an enabled button whose click would just 403.
describe('ContainerDetailPage restart/stop/remove admin gating', () => {
  beforeEach(() => {
    routeMocks.query = {}
  })

  it('disables Restart and Stop for a viewer on a running container with an online agent', async () => {
    sessionMocks.isAdmin.value = false
    const wrapper = mountPage()
    await flushPromises()

    expectActionDisabled(wrapper, 'Restart', 'Admin role required')
    expectActionDisabled(wrapper, 'Stop', 'Admin role required')
  })

  it('enables Restart and Stop for an admin on a running container with an online agent', async () => {
    sessionMocks.isAdmin.value = true
    const wrapper = mountPage()
    await flushPromises()

    expectActionEnabled(wrapper, 'Restart')
    expectActionEnabled(wrapper, 'Stop')
  })

  it('disables the Remove menu item for a viewer', async () => {
    sessionMocks.isAdmin.value = false
    const wrapper = mountPage()
    await flushPromises()

    const items = wrapper.findAllComponents(DropdownMenuItem)
    expect(items[items.length - 1]!.props('disabled')).toBe(true)
  })

  it('enables the Remove menu item for an admin on an unprotected container', async () => {
    sessionMocks.isAdmin.value = true
    const wrapper = mountPage()
    await flushPromises()

    const items = wrapper.findAllComponents(DropdownMenuItem)
    expect(items[items.length - 1]!.props('disabled')).toBe(false)
  })
})
