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
import { useShortcutContext, __resetShortcutContext } from '@/composables/useShortcutContext'
import ActionBtn from '@/components/detail/ActionBtn.vue'
import SiblingList from '@/components/detail/SiblingList.vue'
import { composeWorkloadId } from '@/lib/workloadId'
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
    all: ['containers'],
    detail: (id: string) => ['containers', 'detail', id],
    list: (params?: unknown) => ['containers', 'list', params ?? {}],
    stats: (id: string) => ['containers', 'stats', id],
  },
  getContainer: vi.fn().mockResolvedValue(containerFixture),
  inspectContainer: vi.fn().mockResolvedValue({}),
  listContainers: vi.fn().mockResolvedValue({ items: [], total: 0 }),
  getContainerStats: vi.fn().mockResolvedValue({
    containerId: 'ctr-1',
    cpuPercent: null,
    memoryBytes: null,
    memoryLimitBytes: null,
    sampledAt: '2026-01-01T00:00:00Z',
  }),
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

// attach: shortcut registrations are located by where they sit in the document, so a page that is
// never inserted into one answers no keys. Only the keyboard tests need it.
function mountPage(seedCache?: (queryClient: QueryClient) => void, attach = false) {
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  seedCache?.(queryClient)
  return mount(ContainerDetailPage, {
    attachTo: attach ? document.body : undefined,
    global: {
      stubs: globalStubs,
      plugins: [makeTestI18n(), [VueQueryPlugin, { queryClient }]],
    },
  })
}

// Reads the value rendered next to a KV label in the Runtime status section.
function kvValue(wrapper: ReturnType<typeof mountPage>, label: string): string {
  const keys = wrapper.findAll('.kv .k')
  const values = wrapper.findAll('.kv .v')
  const idx = keys.findIndex(k => k.text() === label)
  expect(idx, `no KV row labelled ${label}`).toBeGreaterThanOrEqual(0)
  return values[idx].text()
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

describe('ContainerDetailPage on-demand CPU/Mem', () => {
  const liveSample = {
    containerId: 'ctr-1',
    cpuPercent: 12.5,
    memoryBytes: 500_000_000,
    memoryLimitBytes: 2_000_000_000,
    sampledAt: '2026-01-01T00:00:00Z',
  }

  it('renders the sampled CPU and memory for a running container', async () => {
    const { getContainerStats } = await import('@/api/containers')
    vi.mocked(getContainerStats).mockResolvedValueOnce(liveSample)

    const wrapper = mountPage()
    await flushPromises()

    expect(kvValue(wrapper, 'CPU')).toBe('12.5%')
    expect(kvValue(wrapper, 'Memory')).toBe('500.0 MB / 2.0 GB')
  })

  // Disabling the query does not evict its cache, so a container that stops mid-visit still has
  // its last live sample sitting in the query cache. Rendering it would show a stopped container
  // burning CPU — the readings must follow the container's state, not the cache's contents.
  it('drops a cached sample once the container is no longer running', async () => {
    const { getContainer } = await import('@/api/containers')
    vi.mocked(getContainer).mockResolvedValueOnce({ ...containerFixture, status: 'exited' })

    const wrapper = mountPage(queryClient => {
      queryClient.setQueryData(['containers', 'stats', 'ctr-1'], liveSample)
    })
    await flushPromises()

    expect(kvValue(wrapper, 'CPU')).toBe('—')
    expect(kvValue(wrapper, 'Memory')).toBe('—')
  })
})


// Container Detail is the instance view of a workload, and the spec requires the link back
// whenever ownership can be derived. Only Swarm containers had one: a Compose container's
// ownership signal named its project and offered no way to reach it.
describe('ContainerDetailPage parent workload link', () => {
  const composeContainer = {
    ...containerFixture,
    containerId: 'ctr-compose',
    name: 'media-web-1',
    serviceId: null,
    agentId: 'agent-1',
    composeProject: 'media',
    composeService: 'web',
  } as unknown as Container

  beforeEach(() => {
    routeMocks.query = {}
    routerMocks.push.mockClear()
  })

  it('links a Compose container to its parent workload by encoded identity', async () => {
    const { getContainer } = await import('@/api/containers')
    vi.mocked(getContainer).mockResolvedValue(composeContainer)

    const wrapper = mountPage()
    await flushPromises()

    const link = wrapper.findAllComponents(ActionBtn).find((b) => b.props('label') === 'web')
    expect(link, 'the ownership signal must offer a way to the parent workload').toBeTruthy()

    await link!.find('button').trigger('click')

    expect(routerMocks.push).toHaveBeenCalledWith({
      name: 'workload-detail',
      params: { workloadId: composeWorkloadId('agent-1', 'media', 'web') },
    })

    vi.mocked(getContainer).mockResolvedValue(containerFixture)
  })

  // The sibling list is the other half of the same relationship: from one instance to the rest of
  // the workload's. A Compose container's siblings are its project's, not the whole node's.
  it('asks for Compose siblings by the whole project identity', async () => {
    const { getContainer, listContainers } = await import('@/api/containers')
    vi.mocked(getContainer).mockResolvedValue(composeContainer)
    vi.mocked(listContainers).mockClear()

    mountPage()
    await flushPromises()

    expect(listContainers).toHaveBeenCalledWith(
      { agentId: 'agent-1', composeProject: 'media', composeService: 'web' },
      expect.anything(),
    )

    vi.mocked(getContainer).mockResolvedValue(containerFixture)
  })

  // A disabled query does not fetch, but it still reads whatever is cached under its key. The
  // Compose sibling query was keyed on the unfiltered container list, which the dashboard and the
  // containers page fill, so a non-Compose container's sibling strip listed the whole cluster.
  // Both caches are seeded here, so the guard holds whichever way the wiring regresses.
  it('takes siblings from the owning workload, not from another query\'s cache', async () => {
    const unrelated = {
      items: [
        { containerId: 'ctr-unrelated-1', name: 'unrelated-1' },
        { containerId: 'ctr-unrelated-2', name: 'unrelated-2' },
      ],
      total: 2,
    }

    const { getContainer, listContainers } = await import('@/api/containers')
    vi.mocked(getContainer).mockResolvedValue({
      ...containerFixture, serviceId: 'svc-1',
    } as unknown as Container)
    vi.mocked(listContainers).mockResolvedValue({
      items: [{ containerId: 'ctr-1', name: 'api.1.abcdef123456' }],
      total: 1,
    } as never)

    const wrapper = mountPage((queryClient) => {
      queryClient.setQueryData(['containers', 'list', {}], unrelated)
      queryClient.setQueryData(['containers', 'siblings', 'compose', null], unrelated)
    })
    await flushPromises()

    vi.mocked(getContainer).mockResolvedValue(containerFixture)
    vi.mocked(listContainers).mockResolvedValue({ items: [], total: 0 } as never)

    const rendered = wrapper.findComponent(SiblingList).props('siblings') as Array<{ id: string }>

    expect(rendered.map((s) => s.id)).toEqual(['ctr-1'])
  })

  it('offers no parent link when ownership cannot be derived', async () => {
    const wrapper = mountPage()
    await flushPromises()

    const labels = wrapper.findAllComponents(ActionBtn).map((b) => b.props('label'))
    expect(labels).not.toContain('web')
  })
})

// keyboard-shortcuts.md's Row and Detail Actions on the container surface. What is registered is
// what can be performed: an action a viewer or an offline agent blocks is left out rather than
// offered and refused.
describe('ContainerDetailPage keyboard actions', () => {
  beforeEach(() => {
    __resetShortcutContext()
  })

  it('binds the letters an admin can perform on a running container', async () => {
    sessionMocks.isAdmin.value = true
    const wrapper = mountPage(undefined, true)
    await flushPromises()

    const { activeContext } = useShortcutContext()

    expect(activeContext().entityType).toBe('container')
    expect([...activeContext().actionKeys].sort()).toEqual(['I', 'L', 'R', 'T', 'X'])

    wrapper.unmount()
  })

  it('opens the remove confirmation on X rather than removing', async () => {
    sessionMocks.isAdmin.value = true
    const wrapper = mountPage(undefined, true)
    await flushPromises()

    expect(useShortcutContext().runAction('X')).toBe(true)
    await flushPromises()

    const dialogs = wrapper.findAllComponents(ConfirmDangerDialog)
    expect(dialogs.some((dialog) => dialog.props('open') === true)).toBe(true)

    const { deleteContainer } = await import('@/api/mutations')
    expect(vi.mocked(deleteContainer)).not.toHaveBeenCalled()

    wrapper.unmount()
  })

  // Terminal, restart and remove are admin-only; logs and inspect are not.
  it('binds only the read-only letters for a viewer', async () => {
    sessionMocks.isAdmin.value = false
    const wrapper = mountPage(undefined, true)
    await flushPromises()

    const { activeContext, runAction } = useShortcutContext()

    expect([...activeContext().actionKeys].sort()).toEqual(['I', 'L'])
    expect(runAction('X')).toBe(false)
    expect(runAction('T')).toBe(false)

    wrapper.unmount()
  })
})
