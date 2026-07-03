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
import WorkloadDetailPage from './WorkloadDetailPage.vue'
import ActionBtn from '@/components/detail/ActionBtn.vue'
import { makeTestI18n } from '@/test/i18n'
import type { Service } from '@/api/services'

const sessionMocks = vi.hoisted(() => ({ isAdmin: { value: false } }))

vi.mock('@/composables/useSession', () => ({
  useSession: () => ({ isAdmin: sessionMocks.isAdmin }),
}))

vi.mock('vue-router', () => ({
  useRoute: () => ({ params: { workloadId: 'svc-1' } }),
  useRouter: () => ({ push: vi.fn() }),
}))

vi.mock('@/composables/useToast', () => ({
  useToast: () => ({ error: vi.fn(), success: vi.fn() }),
}))

vi.mock('@/api/client', () => ({
  errorMessage: (_err: unknown, fallback: string) => fallback,
}))

vi.mock('@/api/mutations', () => ({
  restartService: vi.fn(),
  deleteService: vi.fn(),
  refreshDigest: vi.fn(),
}))

const serviceFixture = vi.hoisted(() => ({
  serviceId: 'svc-1',
  name: 'my-service',
  imageRef: 'registry.example/api:latest',
  mode: 'replicated',
  replicasRunning: 1,
  replicasDesired: 1,
  updateState: 'current',
} as unknown as Service))

vi.mock('@/api/services', () => ({
  serviceKeys: {
    detail: (id: string) => ['services', 'detail', id],
    refreshHistory: (id: string) => ['services', 'refresh-history', id],
  },
  getService: vi.fn().mockResolvedValue(serviceFixture),
  inspectService: vi.fn().mockResolvedValue({}),
  listServiceRefreshHistory: vi.fn().mockResolvedValue({ items: [], total: 0 }),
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
  listAgents: vi.fn().mockResolvedValue([]),
}))

vi.mock('@/api/nodes', () => ({
  nodeKeys: { list: () => ['nodes', 'list'] },
  listNodes: vi.fn().mockResolvedValue([]),
}))

const globalStubs = {
  RuntimeDrawer: true,
  ConfirmDangerDialog: true,
  LogsSupport: true,
  ForensicsPanel: true,
  RefreshHistoryTable: true,
  DropdownMenu: true,
  DropdownMenuTrigger: true,
  DropdownMenuContent: true,
  DropdownMenuItem: true,
  DropdownMenuSeparator: true,
}

function mountPage() {
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return mount(WorkloadDetailPage, {
    global: {
      stubs: globalStubs,
      plugins: [makeTestI18n(), [VueQueryPlugin, { queryClient }]],
    },
  })
}

function terminalBtn(wrapper: ReturnType<typeof mount>) {
  return wrapper.findAllComponents(ActionBtn).find((c) => c.props('label') === 'Terminal')!
}

describe('WorkloadDetailPage terminal action gating', () => {
  it('disables the Terminal action for a viewer', async () => {
    sessionMocks.isAdmin.value = false
    const wrapper = mountPage()
    await flushPromises()

    const btn = terminalBtn(wrapper)
    expect(btn.props('disabled')).toBe(true)
    expect(btn.props('reason')).toBe('Admin role required for terminal access')
  })

  it('enables the Terminal action for an admin with no offline agents', async () => {
    sessionMocks.isAdmin.value = true
    const wrapper = mountPage()
    await flushPromises()

    const btn = terminalBtn(wrapper)
    expect(btn.props('disabled')).toBe(false)
  })
})
