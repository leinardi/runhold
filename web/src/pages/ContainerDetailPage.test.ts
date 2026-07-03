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
import { mount, flushPromises } from '@vue/test-utils'
import { QueryClient, VueQueryPlugin } from '@tanstack/vue-query'
import ContainerDetailPage from './ContainerDetailPage.vue'
import ActionBtn from '@/components/detail/ActionBtn.vue'
import { makeTestI18n } from '@/test/i18n'
import type { Container } from '@/api/containers'
import type { Agent } from '@/api/agents'

const sessionMocks = vi.hoisted(() => ({ isAdmin: { value: false } }))

vi.mock('@/composables/useSession', () => ({
  useSession: () => ({ isAdmin: sessionMocks.isAdmin }),
}))

vi.mock('vue-router', () => ({
  useRoute: () => ({ params: { containerId: 'ctr-1' } }),
  useRouter: () => ({ push: vi.fn() }),
}))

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

const globalStubs = {
  RuntimeDrawer: true,
  ConfirmDangerDialog: true,
  LogsSupport: true,
  SiblingList: true,
  DropdownMenu: true,
  DropdownMenuTrigger: true,
  DropdownMenuContent: true,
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

function terminalBtn(wrapper: ReturnType<typeof mount>) {
  return wrapper.findAllComponents(ActionBtn).find((c) => c.props('label') === 'Terminal')!
}

describe('ContainerDetailPage terminal action gating', () => {
  it('disables the Terminal action for a viewer', async () => {
    sessionMocks.isAdmin.value = false
    const wrapper = mountPage()
    await flushPromises()

    const btn = terminalBtn(wrapper)
    expect(btn.props('disabled')).toBe(true)
    expect(btn.props('reason')).toBe('Admin role required for terminal access')
  })

  it('enables the Terminal action for an admin on a running container with an online agent', async () => {
    sessionMocks.isAdmin.value = true
    const wrapper = mountPage()
    await flushPromises()

    const btn = terminalBtn(wrapper)
    expect(btn.props('disabled')).toBe(false)
  })

  it('disables the Terminal action for an admin when the container is not running', async () => {
    sessionMocks.isAdmin.value = true
    const { getContainer } = await import('@/api/containers')
    vi.mocked(getContainer).mockResolvedValueOnce({ ...containerFixture, status: 'exited' })

    const wrapper = mountPage()
    await flushPromises()

    const btn = terminalBtn(wrapper)
    expect(btn.props('disabled')).toBe(true)
    expect(btn.props('reason')).toBe('Container is not running')
  })
})
