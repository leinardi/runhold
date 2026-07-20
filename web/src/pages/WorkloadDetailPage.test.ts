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
import WorkloadDetailPage from './WorkloadDetailPage.vue'
import ConfirmDangerDialog from '@/components/ConfirmDangerDialog.vue'
import DropdownMenuItem from '@/components/ui/dropdown-menu/DropdownMenuItem.vue'
import { makeTestI18n } from '@/test/i18n'
import { expectActionDisabled, expectActionEnabled } from '@/test/actions'
import type { Service } from '@/api/services'

const sessionMocks = vi.hoisted(() => ({ isAdmin: { value: false } }))
const routeMocks = vi.hoisted(() => ({ query: {} as Record<string, string> }))
const routerMocks = vi.hoisted(() => ({ push: vi.fn(), replace: vi.fn() }))

vi.mock('@/composables/useSession', () => ({
  useSession: () => ({ isAdmin: sessionMocks.isAdmin }),
}))

vi.mock('vue-router', () => ({
  useRoute: () => ({ params: { workloadId: 'svc-1' }, query: routeMocks.query }),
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

const passThrough = { template: '<div><slot /></div>' }

const globalStubs = {
  RuntimeDrawer: true,
  ConfirmDangerDialog: true,
  LogsSupport: true,
  ForensicsPanel: true,
  RefreshHistoryTable: true,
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
  return mount(WorkloadDetailPage, {
    global: {
      stubs: globalStubs,
      plugins: [makeTestI18n(), [VueQueryPlugin, { queryClient }]],
    },
  })
}

describe('WorkloadDetailPage terminal action gating', () => {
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

  it('enables the Terminal action for an admin with no offline agents', async () => {
    sessionMocks.isAdmin.value = true
    const wrapper = mountPage()
    await flushPromises()

    expectActionEnabled(wrapper, 'Terminal')
  })
})

describe('WorkloadDetailPage command palette deep links', () => {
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

  it('opens the remove confirmation for an admin visiting ?confirm=remove — the same dialog the bar\'s Remove opens', async () => {
    sessionMocks.isAdmin.value = true
    routeMocks.query = { confirm: 'remove' }
    const wrapper = mountPage()
    await flushPromises()

    const dialogs = wrapper.findAllComponents(ConfirmDangerDialog)
    expect(dialogs[dialogs.length - 1]!.props('open')).toBe(true)
  })

  it('never executes restart directly from a deep link — it only opens the confirmation', async () => {
    sessionMocks.isAdmin.value = true
    routeMocks.query = { confirm: 'restart' }
    const { restartService } = await import('@/api/mutations')
    mountPage()
    await flushPromises()

    expect(restartService).not.toHaveBeenCalled()
  })

  it('ignores an unrecognized ?confirm= value without opening any dialog', async () => {
    sessionMocks.isAdmin.value = true
    routeMocks.query = { confirm: 'bogus' }
    const wrapper = mountPage()
    await flushPromises()

    for (const dialog of wrapper.findAllComponents(ConfirmDangerDialog)) {
      expect(dialog.props('open')).toBe(false)
    }
  })

  // restart/remove/refresh-digest all dispatch to admin-only endpoints — a pasted/bookmarked
  // link must not open a confirmation a viewer's Confirm click would just 403 on.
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

  it('does not open the remove confirmation for a viewer, even with ?confirm=remove', async () => {
    sessionMocks.isAdmin.value = false
    routeMocks.query = { confirm: 'remove' }
    const wrapper = mountPage()
    await flushPromises()

    for (const dialog of wrapper.findAllComponents(ConfirmDangerDialog)) {
      expect(dialog.props('open')).toBe(false)
    }
  })
})

// Restart/remove dispatch to admin-only endpoints (server.go's adminRouter group) — the bar
// must never show a viewer an enabled button whose click would just 403.
describe('WorkloadDetailPage restart/remove admin gating', () => {
  beforeEach(() => {
    routeMocks.query = {}
  })

  it('disables the Restart action bar button for a viewer', async () => {
    sessionMocks.isAdmin.value = false
    const wrapper = mountPage()
    await flushPromises()

    expectActionDisabled(wrapper, 'Restart', 'Admin role required')
  })

  it('enables the Restart action bar button for an admin with no offline agents', async () => {
    sessionMocks.isAdmin.value = true
    const wrapper = mountPage()
    await flushPromises()

    expectActionEnabled(wrapper, 'Restart')
  })

  it('disables the Remove menu item for a viewer', async () => {
    sessionMocks.isAdmin.value = false
    const wrapper = mountPage()
    await flushPromises()

    const items = wrapper.findAllComponents(DropdownMenuItem)
    expect(items[items.length - 1]!.props('disabled')).toBe(true)
  })

  it('enables the Remove menu item for an admin', async () => {
    sessionMocks.isAdmin.value = true
    const wrapper = mountPage()
    await flushPromises()

    const items = wrapper.findAllComponents(DropdownMenuItem)
    expect(items[items.length - 1]!.props('disabled')).toBe(false)
  })
})
