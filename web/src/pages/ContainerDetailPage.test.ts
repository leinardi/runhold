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
import { flushPromises } from '@vue/test-utils'
import ContainerDetailPage from './ContainerDetailPage.vue'
import ContainerActionDialog from '@/components/confirm/ContainerActionDialog.vue'
import DropdownMenuItem from '@/components/ui/dropdown-menu/DropdownMenuItem.vue'
import { makeContainer, makeService } from '@/test/fixtures'
import { makeQueryClient, mountWithQuery, type QueryMountOptions } from '@/test/mountQuery'
import { baseStubs, dropdownStubs } from '@/test/stubs'
import { useShortcutContext, __resetShortcutContext } from '@/composables/useShortcutContext'
import ActionBtn from '@/components/detail/ActionBtn.vue'
import SiblingList from '@/components/detail/SiblingList.vue'
import StatusBadge from '@/components/StatusBadge.vue'
import EmptyState from '@/components/EmptyState.vue'
import { ApiError } from '@/api/errors'
import { containerStatus } from '@/lib/containerStatus'
import { composeWorkloadId, standaloneWorkloadId } from '@/lib/workloadId'
import { expectActionDisabled, expectActionEnabled } from '@/test/actions'
import { containerKeys, type Container } from '@/api/containers'
import { agentReadKeys } from '@/api/agentReads'

const sessionMocks = vi.hoisted(() => ({ isAdmin: { value: false } }))
const { route: routeMocks, router: routerMocks } = await vi.hoisted(async () => {
  const { routerHandles } = await import('@/test/mocks')
  return routerHandles()
})

vi.mock('@/composables/useSession', () => ({
  useSession: () => ({ isAdmin: sessionMocks.isAdmin }),
}))

vi.mock('vue-router', () => ({
  useRoute: () => ({ params: { containerId: 'ctr-1' }, query: routeMocks.query }),
  useRouter: () => routerMocks,
}))

// The return itself is listReturn's, tested over a real router there; here only which list the page
// asks to return to.
const listReturnMocks = vi.hoisted(() => ({ returnToList: vi.fn(() => Promise.resolve()) }))

vi.mock('@/router/listReturn', () => listReturnMocks)

vi.mock('@/composables/useToast', async () => {
  const { toastSpies } = await import('@/test/mocks')
  return { useToast: () => toastSpies() }
})

vi.mock('@/api/client', () => ({
  errorMessage: (_err: unknown, fallback: string) => fallback,
}))

vi.mock('@/api/mutations', () => ({
  restartContainer: vi.fn(),
  stopContainer: vi.fn(),
  deleteContainer: vi.fn(),
}))

// Hoisted because the vi.mock factories below resolve with these before the module body runs.
const { containerFixture, onlineAgentFixture } = await vi.hoisted(async () => {
  const { makeAgent, makeContainer } = await import('@/test/fixtures')
  return {
    containerFixture: makeContainer({
      name: 'api.1.abcdef123456',
      imageRef: 'registry.example/api:latest',
      nodeId: 'node-1',
      serviceId: null,
      startedAt: '2026-01-01T00:00:00Z',
    }),
    onlineAgentFixture: [makeAgent({ lastSeenAt: '2026-01-01T00:00:00Z' })],
  }
})

vi.mock('@/api/containers', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/api/containers')>()),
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

vi.mock('@/api/tasks', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/api/tasks')>()),
  listTasks: vi.fn().mockResolvedValue({ items: [], total: 0 }),
}))

vi.mock('@/api/audit', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/api/audit')>()),
  listAuditEvents: vi.fn().mockResolvedValue({ events: [], total: 0 }),
}))

vi.mock('@/api/agents', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/api/agents')>()),
  listAgents: vi.fn().mockResolvedValue(onlineAgentFixture),
}))

vi.mock('@/api/nodes', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/api/nodes')>()),
  listNodes: vi.fn().mockResolvedValue([]),
}))

vi.mock('@/api/services', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/api/services')>()),
  getService: vi.fn().mockResolvedValue(null),
}))

const globalStubs = {
  ...baseStubs,
  SiblingList: true,
  // Pass-through so DropdownMenuItem (a leaf stub, inspected via findAllComponents/props below)
  // actually mounts — an opaque `true` stub on DropdownMenu wouldn't render its slot at all.
  ...dropdownStubs,
}

// attach: shortcut registrations are located by where they sit in the document, so a page that is
// never inserted into one answers no keys. Only the keyboard tests need it.
function mountPage(seedCache?: QueryMountOptions['seedCache'], attach = false) {
  return mountWithQuery(ContainerDetailPage, { stubs: globalStubs, seedCache, attach })
}

// Reads the value rendered next to a KV label in the Runtime status section.
function kvValue(wrapper: ReturnType<typeof mountPage>, label: string): string {
  const keys = wrapper.findAll('.kv .k')
  const values = wrapper.findAll('.kv .v')
  const idx = keys.findIndex(k => k.text() === label)
  expect(idx, `no KV row labelled ${label}`).toBeGreaterThanOrEqual(0)
  return values[idx].text()
}

// QA-61: the detail page reads a container's state the way its card does, so a start that failed
// is failed on both, a clean exit is complete on both, and neither says starting for a created one.
describe('ContainerDetailPage status badge', () => {
  beforeEach(() => {
    routeMocks.query = {}
  })

  it.each([
    ['a start that failed', { status: 'created', exitCode: 127, error: 'exec: not found' }, 'failed'],
    ['a created container', { status: 'created', exitCode: null, error: null }, 'pending'],
    ['a clean exit', { status: 'exited', exitCode: 0 }, 'complete'],
    ['an OOM kill', { status: 'exited', exitCode: 137, oomKilled: true }, 'failed'],
    ['a deliberate stop', { status: 'exited', exitCode: 143, oomKilled: false }, 'stopped'],
  ] as const)('reads %s as the card does', async (_label, overrides, want) => {
    const container = { ...containerFixture, ...overrides } as Container
    const { getContainer } = await import('@/api/containers')
    vi.mocked(getContainer).mockResolvedValue(container)

    const wrapper = mountPage()
    await flushPromises()
    vi.mocked(getContainer).mockResolvedValue(containerFixture)

    const badges = wrapper.findAllComponents(StatusBadge).map(badge => badge.props('status'))
    expect(containerStatus(container)).toBe(want)
    expect(badges.length).toBeGreaterThanOrEqual(2)
    expect(badges.every(status => status === want), `badges: ${badges.join(', ')}`).toBe(true)
  })
})

// The Identity and Node context cards carry controls where the design system does
// (ContainerDetail.jsx): the IDs copy themselves, and the node is a way to its page, from the card
// and from the header chip alike.
describe('ContainerDetailPage context cards', () => {
  beforeEach(() => {
    routeMocks.query = {}
    routerMocks.push.mockClear()
  })

  it('names the container and makes both IDs copyable', async () => {
    const wrapper = mountPage()
    await flushPromises()

    expect(kvValue(wrapper, 'Name')).toBe(containerFixture.name)
    const idButtons = wrapper.findAll('.kv button.idline')
    expect(idButtons.map(b => b.text())).toEqual([
      containerFixture.containerId.slice(0, 12),
      containerFixture.containerId.length > 24
        ? `${containerFixture.containerId.slice(0, 24)}…`
        : containerFixture.containerId,
    ])
  })

  // QA-113: the tab names the container once it loads.
  it('titles the tab with the container name', async () => {
    const { createRouter, createMemoryHistory } = await vi.importActual<typeof import('vue-router')>('vue-router')
    const { routes } = await import('@/router/routes')
    const { installDocumentTitle, __resetDocumentTitle } = await import('@/router/documentTitle')
    const router = createRouter({ history: createMemoryHistory(), routes: routes.map((r) => ({ ...r, component: { template: '<div/>' } }) as typeof r) })
    installDocumentTitle(router)
    await router.push('/containers/c1')

    const wrapper = mountPage()
    await flushPromises()

    expect(document.title).toBe(`${containerFixture.name} · Containers — Runhold`)
    wrapper.unmount()
    __resetDocumentTitle()
  })

  it('opens the node from the Node context card and from the header chip', async () => {
    const wrapper = mountPage()
    await flushPromises()

    const nodeLink = wrapper.findAll('.kv .link-btn').find(b => b.text() === 'node-1')
    expect(nodeLink, 'the Node context card must link to the node').toBeTruthy()
    await nodeLink!.trigger('click')
    await wrapper.find('button.node-chip').trigger('click')

    expect(routerMocks.push).toHaveBeenCalledTimes(2)
    expect(routerMocks.push).toHaveBeenNthCalledWith(1, { name: 'node-detail', params: { nodeId: 'node-1' } })
    expect(routerMocks.push).toHaveBeenNthCalledWith(2, { name: 'node-detail', params: { nodeId: 'node-1' } })
  })
})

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

    expectActionDisabled(wrapper, 'Terminal', 'Admin role required')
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

    const dialog = wrapper.findComponent(ContainerActionDialog)
    expect(dialog.props('open')).toBe(true)
    expect(dialog.props('action')).toBe('restart')
    expect(routerMocks.replace).toHaveBeenCalledWith({ query: {} })
  })

  it('opens the stop confirmation for an admin visiting ?confirm=stop on a running container', async () => {
    sessionMocks.isAdmin.value = true
    routeMocks.query = { confirm: 'stop' }
    const wrapper = mountPage()
    await flushPromises()

    const dialog = wrapper.findComponent(ContainerActionDialog)
    expect(dialog.props('open')).toBe(true)
    expect(dialog.props('action')).toBe('stop')
  })

  it('does not open the restart confirmation when the container agent is offline', async () => {
    sessionMocks.isAdmin.value = true
    routeMocks.query = { confirm: 'restart' }
    const { listAgents } = await import('@/api/agents')
    vi.mocked(listAgents).mockResolvedValueOnce([{ ...onlineAgentFixture[0]!, status: 'offline' }])

    const wrapper = mountPage()
    await flushPromises()

    for (const dialog of wrapper.findAllComponents(ContainerActionDialog)) {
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

    for (const dialog of wrapper.findAllComponents(ContainerActionDialog)) {
      expect(dialog.props('open')).toBe(false)
    }
    expect(routerMocks.replace).not.toHaveBeenCalled()
  })

  it('does not open the stop confirmation for a viewer, even with ?confirm=stop', async () => {
    sessionMocks.isAdmin.value = false
    routeMocks.query = { confirm: 'stop' }
    const wrapper = mountPage()
    await flushPromises()

    for (const dialog of wrapper.findAllComponents(ContainerActionDialog)) {
      expect(dialog.props('open')).toBe(false)
    }
  })
})

// One dialog serves the three confirmations, so its confirm must reach the action that is open —
// and a remove must carry the override the operator ticked.
describe('ContainerDetailPage confirm routing', () => {
  beforeEach(() => {
    sessionMocks.isAdmin.value = true
  })

  // The band's Restart is the R shortcut's: it opens the confirmation and dispatches nothing until
  // the operator confirms.
  it('confirms the band restart before restarting the container', async () => {
    routeMocks.query = {}
    const { restartContainer } = await import('@/api/mutations')
    vi.mocked(restartContainer).mockClear()
    vi.mocked(restartContainer).mockResolvedValueOnce({ operationId: 'op-1', status: 'accepted' })
    const wrapper = mountPage()
    await flushPromises()

    wrapper.findComponent({ name: 'ContainerDetailHeader' }).vm.$emit('restart')
    await flushPromises()

    const dialog = wrapper.findComponent(ContainerActionDialog)
    expect(dialog.props('open')).toBe(true)
    expect(dialog.props('action')).toBe('restart')
    expect(vi.mocked(restartContainer)).not.toHaveBeenCalled()

    dialog.vm.$emit('confirm', false)
    await flushPromises()

    expect(vi.mocked(restartContainer)).toHaveBeenCalledWith(containerFixture.containerId)
  })

  it('stops the container when the stop confirmation is confirmed', async () => {
    routeMocks.query = { confirm: 'stop' }
    const { stopContainer, deleteContainer } = await import('@/api/mutations')
    vi.mocked(stopContainer).mockClear()
    vi.mocked(deleteContainer).mockClear()
    vi.mocked(stopContainer).mockResolvedValueOnce({ operationId: 'op-1', status: 'accepted' })
    const wrapper = mountPage()
    await flushPromises()

    wrapper.findComponent(ContainerActionDialog).vm.$emit('confirm', false)
    await flushPromises()

    expect(vi.mocked(stopContainer)).toHaveBeenCalledWith(containerFixture.containerId)
    expect(vi.mocked(deleteContainer)).not.toHaveBeenCalled()
  })

  it('removes with the override when the remove confirmation is confirmed overridden', async () => {
    routeMocks.query = { confirm: 'remove' }
    const { deleteContainer } = await import('@/api/mutations')
    vi.mocked(deleteContainer).mockClear()
    vi.mocked(deleteContainer).mockResolvedValueOnce({ operationId: 'op-1', status: 'accepted' })
    listReturnMocks.returnToList.mockClear()
    const wrapper = mountPage()
    await flushPromises()

    const dialog = wrapper.findComponent(ContainerActionDialog)
    expect(dialog.props('action')).toBe('remove')
    dialog.vm.$emit('confirm', true)
    await flushPromises()

    expect(vi.mocked(deleteContainer)).toHaveBeenCalledWith(containerFixture.containerId, true)
    expect(listReturnMocks.returnToList).toHaveBeenCalledWith(routerMocks, 'containers', '/containers')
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

  // QA-197: docker stop stops a paused container. QA-161: a stopped one's Stop says why, as Terminal
  // beside it does.
  it.each([
    ['paused', { status: 'paused' }, null],
    ['stopped', { status: 'exited', exitCode: 143 }, 'Already stopped'],
    ['created', { status: 'created', exitCode: null, error: null }, 'Container is not running'],
  ] as const)('gates Stop on a %s container', async (_label, overrides, reason) => {
    sessionMocks.isAdmin.value = true
    const { getContainer } = await import('@/api/containers')
    vi.mocked(getContainer).mockResolvedValue({ ...containerFixture, ...overrides } as Container)

    const wrapper = mountPage()
    await flushPromises()
    vi.mocked(getContainer).mockResolvedValue(containerFixture)

    if (reason) expectActionDisabled(wrapper, 'Stop', reason)
    else expectActionEnabled(wrapper, 'Stop')
  })

  // QA-199: a running or paused container's exit code is the engine's placeholder 0.
  it.each([
    ['running', { status: 'running', exitCode: 0 }, false],
    ['paused', { status: 'paused', exitCode: 0 }, false],
    ['stopped', { status: 'exited', exitCode: 143 }, true],
  ] as const)('reads the exit code row of a %s container', async (_label, overrides, shown) => {
    const { getContainer } = await import('@/api/containers')
    vi.mocked(getContainer).mockResolvedValue({ ...containerFixture, ...overrides } as Container)

    const wrapper = mountPage()
    await flushPromises()
    vi.mocked(getContainer).mockResolvedValue(containerFixture)

    expect(wrapper.findAll('.kv .k').some(k => k.text() === 'Exit code')).toBe(shown)
  })

  // QA-88: Remove says why, as Restart and Stop do, and inline, since the disabled item's
  // pointer-events-none would hide a title.
  it('disables the Remove menu item for a viewer, saying why inline', async () => {
    sessionMocks.isAdmin.value = false
    // A leaf stub that renders its slot, so the item's inline reason is there to read.
    const wrapper = mountWithQuery(ContainerDetailPage, {
      stubs: { ...globalStubs, DropdownMenuItem: { props: ['disabled'], template: '<div><slot /></div>' } },
    })
    await flushPromises()

    const items = wrapper.findAllComponents(DropdownMenuItem)
    expect(items[items.length - 1]!.props('disabled')).toBe(true)
    expect(items[items.length - 1]!.find('.ovf-hint').text()).toBe('Admin role required')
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
    expect(wrapper.find('.spec-note').exists()).toBe(false)
  })

  // A rootless engine without systemd may report the whole engine for every container, and the
  // Engine API cannot say whether it does: the figures stay, with a note naming why they may not be
  // this container's own.
  it('keeps an unconfirmed reading and names why it may cover the whole engine', async () => {
    const { getContainerStats } = await import('@/api/containers')
    vi.mocked(getContainerStats).mockResolvedValueOnce({
      ...liveSample,
      accountingWarning: 'cgroup_driver_none',
    })

    const wrapper = mountPage()
    await flushPromises()

    expect(kvValue(wrapper, 'CPU')).toBe('12.5%')
    expect(wrapper.find('.spec-note').text()).toContain('may cover the whole engine')
    expect(wrapper.find('.spec-note').text()).toContain('rootless without systemd')
  })

  // Disabling the query does not evict its cache, so a container that stops mid-visit still has
  // its last live sample sitting in the query cache. Rendering it would show a stopped container
  // burning CPU — the readings must follow the container's state, not the cache's contents.
  it('drops a cached sample once the container is no longer running', async () => {
    const { getContainer } = await import('@/api/containers')
    vi.mocked(getContainer).mockResolvedValueOnce({ ...containerFixture, status: 'exited' })

    const wrapper = mountPage(queryClient => {
      queryClient.setQueryData(agentReadKeys.statsContainer('ctr-1'), liveSample)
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
  const composeContainer: Container = {
    ...containerFixture,
    containerId: 'ctr-compose',
    name: 'media-web-1',
    composeProject: 'media',
    composeService: 'web',
  }

  beforeEach(() => {
    routeMocks.query = {}
    routerMocks.push.mockClear()
  })

  // The link lives with the ownership facts, for every owner; only Swarm's signal carries one too,
  // as its nudge toward the service-level action.
  it('links a Compose container to its parent workload from the Ownership card', async () => {
    const { getContainer } = await import('@/api/containers')
    vi.mocked(getContainer).mockResolvedValue(composeContainer)

    const wrapper = mountPage()
    await flushPromises()

    expect(kvValue(wrapper, 'Parent workload')).toBe('web')
    expect(wrapper.findAllComponents(ActionBtn).some((b) => b.props('label').includes('web'))).toBe(false)

    await wrapper.findAll('.kv .link-btn').find(b => b.text() === 'web')!.trigger('click')

    expect(routerMocks.push).toHaveBeenCalledWith({
      name: 'workload-detail',
      params: { workloadId: composeWorkloadId('agent-1', 'media', 'web') },
    })

    vi.mocked(getContainer).mockResolvedValue(containerFixture)
  })

  it('keeps an Open <workload> action on the Swarm signal', async () => {
    const { getContainer } = await import('@/api/containers')
    const { getService } = await import('@/api/services')
    vi.mocked(getContainer).mockResolvedValue({ ...containerFixture, serviceId: 'svc-1' })
    vi.mocked(getService).mockResolvedValue(makeService({ serviceId: 'svc-1', name: 'api' }))

    const wrapper = mountPage()
    await flushPromises()

    const open = wrapper.findAllComponents(ActionBtn).find((b) => b.props('label') === 'Open api')
    expect(open, 'the Swarm signal must offer the service-level way out').toBeTruthy()

    vi.mocked(getContainer).mockResolvedValue(containerFixture)
    vi.mocked(getService).mockResolvedValue(null as never)
  })

  // A standalone container is a workload of its own in the projection, whose page carries its
  // update state and policy.
  it('links a standalone container to its own workload', async () => {
    const wrapper = mountPage()
    await flushPromises()

    expect(kvValue(wrapper, 'Parent workload')).toBe(containerFixture.name)
    expect(wrapper.find('.crumb-parent').text()).toBe(containerFixture.name)

    await wrapper.find('.crumb-parent').trigger('click')

    expect(routerMocks.push).toHaveBeenCalledWith({
      name: 'workload-detail',
      params: { workloadId: standaloneWorkloadId('agent-1', containerFixture.containerId) },
    })
  })

  it('breadcrumbs a Compose container to its parent workload, prefixed with the project', async () => {
    const { getContainer } = await import('@/api/containers')
    vi.mocked(getContainer).mockResolvedValue(composeContainer)

    const wrapper = mountPage()
    await flushPromises()

    const crumb = wrapper.find('.crumb-parent')
    expect(crumb.exists(), 'a Compose container must have a way back in its breadcrumb').toBe(true)
    expect(crumb.text().replace(/\s+/g, ' ')).toBe('media / web')

    await crumb.trigger('click')

    expect(routerMocks.push).toHaveBeenCalledWith({
      name: 'workload-detail',
      params: { workloadId: composeWorkloadId('agent-1', 'media', 'web') },
    })

    vi.mocked(getContainer).mockResolvedValue(containerFixture)
  })

  // `docker compose run` labels its container with the service it borrowed, but the workloads
  // projection leaves one-offs out: a link would open a workload the container is not part of, or a
  // missing one when the project was never brought up.
  it('gives a Compose one-off no parent workload', async () => {
    const { getContainer } = await import('@/api/containers')
    vi.mocked(getContainer).mockResolvedValue({
      ...composeContainer,
      labels: { 'com.docker.compose.oneoff': 'True' },
    })

    const wrapper = mountPage()
    await flushPromises()

    expect(wrapper.find('.crumb-parent').exists()).toBe(false)
    expect(wrapper.findAllComponents(ActionBtn).some((b) => b.props('label') === 'web')).toBe(false)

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
        { containerId: 'ctr-unrelated-1', name: 'unrelated-1', status: 'running' },
        { containerId: 'ctr-unrelated-2', name: 'unrelated-2', status: 'running' },
      ],
      total: 2,
    }

    const { getContainer, listContainers } = await import('@/api/containers')
    vi.mocked(getContainer).mockResolvedValue(makeContainer({
      ...containerFixture, serviceId: 'svc-1',
    }))
    vi.mocked(listContainers).mockResolvedValue({
      items: [{ containerId: 'ctr-1', name: 'api.1.abcdef123456', status: 'running' }],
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

  // A standalone container is the only instance of its own workload: the list names it, as it
  // names a Compose or Swarm container among its peers, rather than reading empty.
  it('lists a standalone container as its own only instance', async () => {
    const wrapper = mountPage()
    await flushPromises()

    const rendered = wrapper.findComponent(SiblingList).props('siblings') as Array<{ id: string; isCurrent: boolean }>

    expect(rendered.map((s) => [s.id, s.isCurrent])).toEqual([['ctr-1', true]])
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
    mountPage(undefined, true)
    await flushPromises()

    const { activeContext } = useShortcutContext()

    expect(activeContext().entityType).toBe('container')
    expect([...activeContext().actionKeys].sort()).toEqual(['I', 'L', 'R', 'T', 'X'])
  })

  it('opens the remove confirmation on X rather than removing', async () => {
    sessionMocks.isAdmin.value = true
    const wrapper = mountPage(undefined, true)
    await flushPromises()

    expect(useShortcutContext().runAction('X')).toBe(true)
    await flushPromises()

    const dialogs = wrapper.findAllComponents(ContainerActionDialog)
    expect(dialogs.some((dialog) => dialog.props('open') === true)).toBe(true)

    const { deleteContainer } = await import('@/api/mutations')
    expect(vi.mocked(deleteContainer)).not.toHaveBeenCalled()
  })

  // Terminal, restart and remove are admin-only; logs and inspect are not.
  it('binds only the read-only letters for a viewer', async () => {
    sessionMocks.isAdmin.value = false
    mountPage(undefined, true)
    await flushPromises()

    const { activeContext, runAction } = useShortcutContext()

    expect([...activeContext().actionKeys].sort()).toEqual(['I', 'L'])
    expect(runAction('X')).toBe(false)
    expect(runAction('T')).toBe(false)
  })
})

// Back returns to the containers list as the operator left it — search, filters and sort included.
describe('ContainerDetailPage back', () => {
  it('returns to the containers list as it was left', async () => {
    listReturnMocks.returnToList.mockClear()
    const wrapper = mountPage()
    await flushPromises()

    wrapper.findComponent({ name: 'ContainerDetailHeader' }).vm.$emit('back')

    expect(listReturnMocks.returnToList).toHaveBeenCalledWith(routerMocks, 'containers', '/containers')
  })
})

// QA-66: a container the API cannot return gets its own empty state, not a back link over a blank
// page. "Not found" only on a 404; any other failure says nothing about whether it still exists.
describe('ContainerDetailPage missing container', () => {
  beforeEach(() => {
    routeMocks.query = {}
  })

  it.each([
    [404, 'Container not found', "Couldn't load this container"],
    [500, "Couldn't load this container", 'Container not found'],
  ])('reads a %i as its own empty state', async (status, heading, notHeading) => {
    const { getContainer } = await import('@/api/containers')
    vi.mocked(getContainer).mockRejectedValueOnce(new ApiError(status, status === 404 ? 'not_found' : 'internal_error', 'nope'))

    const wrapper = mountPage()
    await flushPromises()

    const empty = wrapper.findComponent(EmptyState)
    expect(empty.exists()).toBe(true)
    expect(empty.props('heading')).toBe(heading)
    expect(empty.props('ctaTo')).toBe('/containers')
    expect(wrapper.text()).not.toContain(notHeading)
  })
  // A 404 on a refetch replaces a page already shown: the cache still holds the last container, and
  // the header must not keep offering Restart, Stop and Remove on one that is gone.
  it('replaces a loaded page when a refetch answers 404', async () => {
    const queryClient = makeQueryClient()
    const { getContainer } = await import('@/api/containers')
    const wrapper = mountWithQuery(ContainerDetailPage, { stubs: globalStubs, queryClient })
    await flushPromises()
    expect(wrapper.findAllComponents(ActionBtn).length).toBeGreaterThan(0)

    vi.mocked(getContainer).mockRejectedValueOnce(new ApiError(404, 'not_found', 'gone'))
    await queryClient.invalidateQueries({ queryKey: containerKeys.all })
    await flushPromises()

    expect(wrapper.findComponent(EmptyState).props('heading')).toBe('Container not found')
    expect(wrapper.findAllComponents(ActionBtn)).toHaveLength(0)
    expect(wrapper.text()).not.toContain(containerFixture.name)
  })

  it('keeps a loaded page when a refetch fails for another reason', async () => {
    const queryClient = makeQueryClient()
    const { getContainer } = await import('@/api/containers')
    const wrapper = mountWithQuery(ContainerDetailPage, { stubs: globalStubs, queryClient })
    await flushPromises()

    vi.mocked(getContainer).mockRejectedValueOnce(new ApiError(500, 'internal_error', 'hiccup'))
    await queryClient.invalidateQueries({ queryKey: containerKeys.all })
    await flushPromises()

    expect(wrapper.findComponent(EmptyState).exists()).toBe(false)
    expect(wrapper.text()).toContain(containerFixture.name)
  })
})
