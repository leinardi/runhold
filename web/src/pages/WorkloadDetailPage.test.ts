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

import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { flushPromises, type VueWrapper } from '@vue/test-utils'
import WorkloadDetailPage from './WorkloadDetailPage.vue'
import ConfirmDialog from '@/components/confirm/ConfirmDialog.vue'
import ServiceRemoveDialog from '@/components/confirm/ServiceRemoveDialog.vue'
import { RotateCw } from '@lucide/vue'
import DigestRefreshDialog from '@/components/DigestRefreshDialog.vue'
import DropdownMenuItem from '@/components/ui/dropdown-menu/DropdownMenuItem.vue'
import ContainerWorkloadDetail from '@/components/detail/ContainerWorkloadDetail.vue'
import EmptyState from '@/components/EmptyState.vue'
import { ApiError } from '@/api/errors'
import { workloadKeys } from '@/api/workloads'
import InstanceActionDialog from '@/components/detail/InstanceActionDialog.vue'
import WorkloadDetailHeader from '@/components/detail/WorkloadDetailHeader.vue'
import { composeWorkloadId, standaloneWorkloadId } from '@/lib/workloadId'
import { formatDateTime } from '@/composables/useTimeFormat'
import { makeQueryClient, mountWithQuery } from '@/test/mountQuery'
import { baseStubs, dropdownStubs } from '@/test/stubs'
import { useShortcutContext, __resetShortcutContext } from '@/composables/useShortcutContext'
import { actionButton, expectActionDisabled, expectActionEnabled } from '@/test/actions'
import type { Service } from '@/api/services'
import type { RuntimePanelTarget } from '@/lib/runtimePanelTarget'

const sessionMocks = vi.hoisted(() => ({ isAdmin: { value: false } }))
const panelMocks = vi.hoisted(() => ({ openRuntimePanel: vi.fn() }))

vi.mock('@/composables/useRuntimePanel', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/composables/useRuntimePanel')>()),
  openRuntimePanel: panelMocks.openRuntimePanel,
}))
const { route: routeMocks, router: routerMocks } = await vi.hoisted(async () => {
  const { routerHandles } = await import('@/test/mocks')
  const handles = routerHandles()
  handles.route.params = { workloadId: 'svc-1' }
  return handles
})

vi.mock('@/composables/useSession', () => ({
  useSession: () => ({ isAdmin: sessionMocks.isAdmin }),
}))

vi.mock('vue-router', () => ({
  useRoute: () => ({ params: routeMocks.params, query: routeMocks.query }),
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
  restartService: vi.fn(),
  deleteService: vi.fn(),
  refreshDigest: vi.fn(),
  refreshWorkloadDigest: vi.fn(),
}))

const serviceFixture = await vi.hoisted(async () => {
  const { makeService } = await import('@/test/fixtures')
  return makeService({
    name: 'my-service',
    imageRef: 'registry.example/api:latest',
    imageDigest: 'sha256:running',
    remoteDigest: 'sha256:remote',
    replicasRunning: 1,
    replicasDesired: 1,
    updateState: 'current',
  })
})

vi.mock('@/api/services', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/api/services')>()),
  getService: vi.fn().mockResolvedValue(serviceFixture),
  inspectService: vi.fn().mockResolvedValue({}),
  listServiceRefreshHistory: vi.fn().mockResolvedValue({ items: [], total: 0 }),
  listServiceTimeline: vi.fn().mockResolvedValue({ items: [], total: 0 }),
  getServiceStats: vi.fn().mockResolvedValue({
    serviceId: 'svc-1',
    cpuPercent: null,
    memoryBytes: null,
    memoryLimitBytes: null,
    containers: 0,
    sampled: 0,
    unconfirmed: 0,
    sampledAt: '2026-01-01T00:00:00Z',
  }),
}))

// The projection answers for all three workload kinds, and the page reads its header, signals and
// per-type sections from it. The Swarm fixture above supplies what only a service carries.
const workloadFixture = await vi.hoisted(async () => {
  const { makeWorkload } = await import('@/test/fixtures')
  return makeWorkload({
    name: 'my-service',
    project: null,
    replicasRunning: 1,
    replicasDesired: 1,
    imageRef: 'registry.example/api:latest',
    imageDigest: 'sha256:running',
    updateState: 'current',
    updateDecision: 'informational',
    updateReason: null,
    rolloutState: null,
    refreshBlockedReason: null,
    createdAt: null,
  })
})

vi.mock('@/api/workloads', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/api/workloads')>()),
  getWorkload: vi.fn().mockImplementation(() => Promise.resolve(workloadFixture)),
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
  listAgents: vi.fn().mockResolvedValue([]),
}))

vi.mock('@/api/containers', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/api/containers')>()),
  listContainers: vi.fn().mockResolvedValue({ items: [], total: 0 }),
  getContainer: vi.fn().mockResolvedValue(null),
  inspectContainer: vi.fn().mockResolvedValue({}),
}))

vi.mock('@/api/nodes', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/api/nodes')>()),
  listNodes: vi.fn().mockResolvedValue([]),
}))

vi.mock('@/api/swarmResources', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/api/swarmResources')>()),
  listNetworks: vi.fn().mockResolvedValue({ items: [{ networkId: 'net-frontend-id', name: 'shop_frontend' }], total: 1 }),
}))

const globalStubs = {
  ...baseStubs,
  DigestRefreshDialog: true,
  ForensicsPanel: true,
  RefreshHistoryTable: true,
  // Pass-through so DropdownMenuItem (a leaf stub, inspected via findAllComponents/props below)
  // actually mounts — an opaque `true` stub on DropdownMenu wouldn't render its slot at all.
  ...dropdownStubs,
}

// attach: shortcut registrations are located by where they sit in the document, so a page that is
// never inserted into one answers no keys. Only the keyboard tests need it.
function mountPage(attach = false) {
  return mountWithQuery(WorkloadDetailPage, { stubs: globalStubs, attach })
}

// The page's own restart confirmation. The Compose refresh dialog composes a ConfirmDialog too, so
// the restart one is picked by its title rather than by position.
function restartDialog(wrapper: VueWrapper) {
  return wrapper.findAllComponents(ConfirmDialog).find((d) => String(d.props('title')).startsWith('Restart'))!
}

function removeDialog(wrapper: VueWrapper) {
  return wrapper.findComponent(ServiceRemoveDialog)
}

function confirmOpenStates(wrapper: VueWrapper): unknown[] {
  return [restartDialog(wrapper).props('open'), removeDialog(wrapper).props('open')]
}

describe('WorkloadDetailPage terminal action gating', () => {
  beforeEach(() => {
    routeMocks.query = {}
    routeMocks.params = { workloadId: 'svc-1' }
    routerMocks.push.mockClear()
    routerMocks.replace.mockClear()
  })

  // listTasks/listNodes are module-scoped mocks; tests below override them with a persistent
  // mockResolvedValue (TanStack Query issues more than one call per mount here), so restore the
  // shared defaults afterwards to avoid leaking fixtures into later tests/describe blocks.
  afterEach(async () => {
    const { listTasks } = await import('@/api/tasks')
    vi.mocked(listTasks).mockResolvedValue({ items: [], total: 0 })
    const { listNodes } = await import('@/api/nodes')
    vi.mocked(listNodes).mockResolvedValue([])
    const { getService } = await import('@/api/services')
    vi.mocked(getService).mockResolvedValue(serviceFixture)
  })

  // The backend's own agent-offline flag (service.flags) must gate actions even when the
  // client-side tasks/nodes derivation would otherwise say "not blocked" — e.g. while those
  // queries are still pending, or after they've errored and TanStack Query is left holding `[]`.
  it('disables the Terminal action when service.flags reports agent-offline, regardless of tasks/nodes', async () => {
    sessionMocks.isAdmin.value = true
    const { getService } = await import('@/api/services')
    vi.mocked(getService).mockResolvedValue({ ...serviceFixture, flags: ['agent-offline'] })

    const wrapper = mountPage()
    await flushPromises()

    expectActionDisabled(wrapper, 'Terminal', 'Agent offline — terminal unavailable')
  })

  // Each button says what an offline agent takes from it, in the kit's words.
  it('names what an offline agent takes from each action', async () => {
    sessionMocks.isAdmin.value = true
    const { getService } = await import('@/api/services')
    vi.mocked(getService).mockResolvedValue({ ...serviceFixture, flags: ['agent-offline'] })

    const wrapper = mountPage()
    await flushPromises()

    expectActionDisabled(wrapper, 'Logs', 'Agent offline — log stream unavailable')
    expectActionDisabled(wrapper, 'Restart', 'Agent offline — runtime actions disabled')
  })

  it('disables the Terminal action for a viewer', async () => {
    sessionMocks.isAdmin.value = false
    const wrapper = mountPage()
    await flushPromises()

    // The same sentence the instance rows print for the same block — the bar button and a row
    // button are one container on a sole-instance workload, so they must not word it differently.
    expectActionDisabled(wrapper, 'Terminal', 'Admin role required')
  })

  it('enables the Terminal action for an admin with no offline agents', async () => {
    sessionMocks.isAdmin.value = true
    const wrapper = mountPage()
    await flushPromises()

    expectActionEnabled(wrapper, 'Terminal')
  })

  // A failed, pending or scaled-to-zero service runs nothing a shell could attach to; the bar says
  // so in the words the card and the palette use.
  it('disables the Terminal action when the service has no running task', async () => {
    sessionMocks.isAdmin.value = true
    const { getWorkload } = await import('@/api/workloads')
    vi.mocked(getWorkload).mockImplementation(() => Promise.resolve({ ...workloadFixture, replicasRunning: 0 }))

    const wrapper = mountPage()
    await flushPromises()

    expectActionDisabled(wrapper, 'Terminal', 'No running task to attach to')
    vi.mocked(getWorkload).mockImplementation(() => Promise.resolve(workloadFixture))
  })

  // Retention keeps shutdown/replaced tasks in the list for 7 days. A task's old node going
  // offline after the service was rescheduled elsewhere must not block actions — only the
  // node(s) the service is currently desired to run on should count.
  it('enables the Terminal action when only a historical (non-running) task sits on an offline node', async () => {
    sessionMocks.isAdmin.value = true
    const { listTasks } = await import('@/api/tasks')
    vi.mocked(listTasks).mockResolvedValue({
      items: [
        { taskId: 'task-old', nodeId: 'node-offline', desiredState: 'shutdown', currentState: 'shutdown' },
        { taskId: 'task-current', nodeId: 'node-online', desiredState: 'running', currentState: 'running' },
      ],
      total: 2,
    } as never)
    const { listNodes } = await import('@/api/nodes')
    vi.mocked(listNodes).mockResolvedValue([
      { nodeId: 'node-offline', hostname: 'node-offline', agentStatus: 'offline' },
      { nodeId: 'node-online', hostname: 'node-online', agentStatus: 'online' },
    ] as never)

    const wrapper = mountPage()
    await flushPromises()

    expectActionEnabled(wrapper, 'Terminal')
  })

  it('disables the Terminal action when the currently desired task node is offline', async () => {
    sessionMocks.isAdmin.value = true
    const { listTasks } = await import('@/api/tasks')
    vi.mocked(listTasks).mockResolvedValue({
      items: [
        { taskId: 'task-current', nodeId: 'node-offline', desiredState: 'running', currentState: 'running' },
      ],
      total: 1,
    } as never)
    const { listNodes } = await import('@/api/nodes')
    vi.mocked(listNodes).mockResolvedValue([
      { nodeId: 'node-offline', hostname: 'node-offline', agentStatus: 'offline' },
    ] as never)

    const wrapper = mountPage()
    await flushPromises()

    expectActionDisabled(wrapper, 'Terminal', 'Agent offline — terminal unavailable')
  })

  // service.flags is authoritative when it loaded, but says nothing about reachability if it
  // hasn't caught up to a very recent agent-offline event yet. A genuine failure of the
  // tasks/nodes queries (not just still loading) must not silently fall back to "no offline nodes
  // found" — that's indistinguishable from actually being reachable.
  it('disables the Terminal action when the tasks query fails, even though service.flags does not report agent-offline', async () => {
    sessionMocks.isAdmin.value = true
    const { listTasks } = await import('@/api/tasks')
    vi.mocked(listTasks).mockRejectedValue(new Error('network error'))

    const wrapper = mountPage()
    await flushPromises()

    expectActionDisabled(wrapper, 'Terminal', 'Node reachability unknown — action unavailable')
  })

  // When service.flags already confirms agent-offline, an unrelated tasks/nodes query failure
  // must not downgrade that confirmed state to merely "unknown" — the backend already told us
  // definitively, so the more specific, more actionable message must win.
  it('reports confirmed agent-offline (not reachability-unknown) when both signals fire together', async () => {
    sessionMocks.isAdmin.value = true
    const { getService } = await import('@/api/services')
    vi.mocked(getService).mockResolvedValue({ ...serviceFixture, flags: ['agent-offline'] })
    const { listTasks } = await import('@/api/tasks')
    vi.mocked(listTasks).mockRejectedValue(new Error('network error'))

    const wrapper = mountPage()
    await flushPromises()

    expectActionDisabled(wrapper, 'Terminal', 'Agent offline — terminal unavailable')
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

    expect(restartDialog(wrapper).props('open')).toBe(true)
    expect(routerMocks.replace).toHaveBeenCalledWith({ query: {} })
  })

  it('opens the remove confirmation for an admin visiting ?confirm=remove — the same dialog the bar\'s Remove opens', async () => {
    sessionMocks.isAdmin.value = true
    routeMocks.query = { confirm: 'remove' }
    const wrapper = mountPage()
    await flushPromises()

    expect(removeDialog(wrapper).props('open')).toBe(true)
  })

  // The projection and the service are two queries and they race. A watcher that fired on the
  // projection alone would find no service, open nothing, and still have the ?confirm= param
  // stripped underneath it — so the link would be silently lost and a reload could not repeat it.
  it('waits for the service before acting on a Swarm deep link', async () => {
    sessionMocks.isAdmin.value = true
    routeMocks.query = { confirm: 'restart' }

    const { getService } = await import('@/api/services')

    let releaseService: (svc: Service) => void = () => {}
    vi.mocked(getService).mockImplementationOnce(
      () => new Promise<Service>((resolve) => {
        releaseService = resolve
      }),
    )

    const wrapper = mountPage()
    await flushPromises()

    // The projection has resolved and the service has not: nothing may open, and nothing may be
    // consumed either.
    for (const open of confirmOpenStates(wrapper)) {
      expect(open).toBe(false)
    }

    expect(routerMocks.replace).not.toHaveBeenCalled()

    releaseService(serviceFixture)
    await flushPromises()

    expect(restartDialog(wrapper).props('open')).toBe(true)
    expect(routerMocks.replace).toHaveBeenCalledWith({ query: {} })
  })

  it('never executes restart directly from a deep link — it only opens the confirmation', async () => {
    sessionMocks.isAdmin.value = true
    routeMocks.query = { confirm: 'restart' }
    const { restartService } = await import('@/api/mutations')
    mountPage()
    await flushPromises()

    expect(restartService).not.toHaveBeenCalled()
  })

  it('opens refresh confirmation for a reachable update opportunity', async () => {
    sessionMocks.isAdmin.value = true
    routeMocks.query = { confirm: 'refresh-digest' }
    const { getService } = await import('@/api/services')
    vi.mocked(getService).mockResolvedValueOnce({ ...serviceFixture, updateState: 'update-available' })

    const wrapper = mountPage()
    await flushPromises()

    const dialog = wrapper.findAllComponents(DigestRefreshDialog)[0]!
    expect(dialog.props('open')).toBe(true)
    expect(dialog.props('service')).toMatchObject({
      imageDigest: 'sha256:running',
      remoteDigest: 'sha256:remote',
    })
  })

  it('does not open refresh confirmation for an unreachable workload', async () => {
    sessionMocks.isAdmin.value = true
    routeMocks.query = { confirm: 'refresh-digest' }
    const { getService } = await import('@/api/services')
    vi.mocked(getService).mockResolvedValueOnce({
      ...serviceFixture,
      updateState: 'update-available',
      flags: ['agent-offline'],
    })

    const wrapper = mountPage()
    await flushPromises()

    expect(wrapper.findAllComponents(DigestRefreshDialog)[0]!.props('open')).toBe(false)
  })

  it('ignores an unrecognized ?confirm= value without opening any dialog', async () => {
    sessionMocks.isAdmin.value = true
    routeMocks.query = { confirm: 'bogus' }
    const wrapper = mountPage()
    await flushPromises()

    for (const open of confirmOpenStates(wrapper)) {
      expect(open).toBe(false)
    }
    for (const dialog of wrapper.findAllComponents(DigestRefreshDialog)) {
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

    for (const open of confirmOpenStates(wrapper)) {
      expect(open).toBe(false)
    }
    expect(routerMocks.replace).not.toHaveBeenCalled()
  })

  it('does not open the remove confirmation for a viewer, even with ?confirm=remove', async () => {
    sessionMocks.isAdmin.value = false
    routeMocks.query = { confirm: 'remove' }
    const wrapper = mountPage()
    await flushPromises()

    for (const open of confirmOpenStates(wrapper)) {
      expect(open).toBe(false)
    }
  })
})

// Restart/remove dispatch to admin-only endpoints (server.go's adminRouter group) — the bar
// must never show a viewer an enabled button whose click would just 403.
// The override is offered by the same predicate as the card overflow (lib/forceRefresh.ts): only
// semver-pinned and monitor Swarm workloads, never where forcing provably does nothing. What blocks
// it is the shared reason helper, fed by this page's normalized reachability.
describe('WorkloadDetailPage force refresh override', () => {
  beforeEach(() => {
    routeMocks.query = {}
    routeMocks.params = { workloadId: 'svc-1' }
    sessionMocks.isAdmin.value = true
  })

  afterEach(async () => {
    const { getWorkload } = await import('@/api/workloads')
    vi.mocked(getWorkload).mockImplementation(() => Promise.resolve(workloadFixture))
    const { listTasks } = await import('@/api/tasks')
    vi.mocked(listTasks).mockResolvedValue({ items: [], total: 0 })
    const { listNodes } = await import('@/api/nodes')
    vi.mocked(listNodes).mockResolvedValue([])
  })

  async function mountWith(overrides: Record<string, unknown>) {
    const { getWorkload } = await import('@/api/workloads')
    vi.mocked(getWorkload).mockImplementation(() => Promise.resolve({ ...workloadFixture, ...overrides } as never))
    // The leaf stub renders its label, so the override is found by what it says rather than by
    // its position in a menu whose length is what these cases vary.
    const wrapper = mountWithQuery(WorkloadDetailPage, {
      stubs: { ...globalStubs, DropdownMenuItem: { props: ['disabled'], template: '<div><slot /></div>' } },
    })
    await flushPromises()

    return wrapper
  }

  function forceRefreshItem(wrapper: Awaited<ReturnType<typeof mountWith>>) {
    return wrapper.findAllComponents(DropdownMenuItem).find((item) => item.text().includes('Force refresh'))
  }

  it('offers it, enabled, on a reachable semver-pinned workload', async () => {
    const item = forceRefreshItem(await mountWith({ updateState: 'semver-pinned' }))

    expect(item).toBeDefined()
    expect(item!.props('disabled')).toBe(false)
  })

  it('hides it on a digest-pinned workload', async () => {
    expect(forceRefreshItem(await mountWith({ updateState: 'pinned' }))).toBeUndefined()
  })

  it('hides it while the instances run different images', async () => {
    expect(forceRefreshItem(await mountWith({ updateState: 'monitor', imageState: 'mixed' }))).toBeUndefined()
  })

  // A degraded agent is connected but cannot reach Docker, so it cannot run the refresh either.
  it('blocks it with the agent-offline reason when the desired task node is degraded', async () => {
    const { listTasks } = await import('@/api/tasks')
    vi.mocked(listTasks).mockResolvedValue({
      items: [{ taskId: 't1', nodeId: 'node-a', desiredState: 'running', currentState: 'running' }],
      total: 1,
    } as never)
    const { listNodes } = await import('@/api/nodes')
    vi.mocked(listNodes).mockResolvedValue([{ nodeId: 'node-a', hostname: 'node-a', agentStatus: 'degraded' }] as never)

    const item = forceRefreshItem(await mountWith({ updateState: 'monitor' }))!

    expect(item.props('disabled')).toBe(true)
    expect(item.find('.ovf-hint').text()).toBe('Agent offline — action unavailable')
  })

  it('keeps the reachability-unknown reason when the tasks query fails', async () => {
    const { listTasks } = await import('@/api/tasks')
    vi.mocked(listTasks).mockRejectedValue(new Error('network error'))

    const item = forceRefreshItem(await mountWith({ updateState: 'monitor' }))!

    expect(item.props('disabled')).toBe(true)
    expect(item.find('.ovf-hint').text()).toBe('Node reachability unknown — action unavailable')
  })

  it('blocks it for a viewer', async () => {
    sessionMocks.isAdmin.value = false

    const item = forceRefreshItem(await mountWith({ updateState: 'semver-pinned' }))!

    expect(item.props('disabled')).toBe(true)
    expect(item.find('.ovf-hint').text()).toBe('Admin role required')
  })

  // QA-128: a paused rollout never completes, so the override asks for a resume or a rollback.
  it.each([
    ['updating', 'Update in progress — wait for completion'],
    ['paused', 'Update paused — resume or roll back the service before refreshing'],
    ['rollback_paused', 'Rollback paused — resolve it before refreshing'],
  ])('names a %s rollout as Refresh digest does', async (updateState, reason) => {
    const { getService } = await import('@/api/services')
    vi.mocked(getService).mockResolvedValue({ ...serviceFixture, forensics: { ...serviceFixture.forensics, updateState } } as never)

    const item = forceRefreshItem(await mountWith({ updateState: 'semver-pinned' }))!

    vi.mocked(getService).mockResolvedValue(serviceFixture)
    expect(item.props('disabled')).toBe(true)
    expect(item.find('.ovf-hint').text()).toBe(reason)
  })
})

describe('WorkloadDetailPage restart/remove admin gating', () => {
  beforeEach(() => {
    routeMocks.query = {}
  })

  afterEach(async () => {
    const { getService } = await import('@/api/services')
    vi.mocked(getService).mockResolvedValue(serviceFixture)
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

  // The same gate the card and the palette read: a rollout in flight owns the service, and a paused
  // one is not reported as one that will complete.
  it.each([
    ['updating', 'Update in progress — wait for completion'],
    ['paused', 'Update paused — resume or roll back the service before restarting'],
    ['rollback_paused', 'Rollback paused — resolve it before restarting'],
  ])('disables Restart while the rollout is %s, with its own reason', async (updateState, reason) => {
    sessionMocks.isAdmin.value = true
    const { getService } = await import('@/api/services')
    vi.mocked(getService).mockResolvedValue({ ...serviceFixture, forensics: { updateState } })
    const wrapper = mountPage()
    await flushPromises()

    expectActionDisabled(wrapper, 'Restart', reason)
  })

  it('does not open the restart confirmation from a deep link while an update is paused', async () => {
    sessionMocks.isAdmin.value = true
    routeMocks.query = { confirm: 'restart' }
    const { getService } = await import('@/api/services')
    vi.mocked(getService).mockResolvedValue({ ...serviceFixture, forensics: { updateState: 'paused' } })
    const wrapper = mountPage()
    await flushPromises()

    expect(restartDialog(wrapper).props('open')).toBe(false)
  })

  // QA-88: the reason is inline, since the disabled item's pointer-events-none would hide a title.
  it('disables the Remove menu item for a viewer, saying why inline', async () => {
    sessionMocks.isAdmin.value = false
    // A leaf stub that renders its slot, so the item's inline reason is there to read.
    const wrapper = mountWithQuery(WorkloadDetailPage, {
      stubs: { ...globalStubs, DropdownMenuItem: { props: ['disabled'], template: '<div><slot /></div>' } },
    })
    await flushPromises()

    const items = wrapper.findAllComponents(DropdownMenuItem)
    expect(items[items.length - 1]!.props('disabled')).toBe(true)
    expect(items[items.length - 1]!.find('.ovf-hint').text()).toBe('Admin role required')
  })

  // QA-89: a pin's way out is an override a viewer cannot make, so a viewer is told the role.
  it('tells a viewer on a pinned workload the role, not the override', async () => {
    sessionMocks.isAdmin.value = false
    const { getWorkload } = await import('@/api/workloads')
    vi.mocked(getWorkload).mockResolvedValue({
      ...workloadFixture, updateState: 'semver-pinned',
      refreshBlockedReason: 'The image is semver-pinned; a refresh needs an explicit override',
    })
    const wrapper = mountPage()
    await flushPromises()

    vi.mocked(getWorkload).mockResolvedValue(workloadFixture)
    expectActionDisabled(wrapper, 'Refresh digest', 'Admin role required')
  })

  it('enables the Remove menu item for an admin', async () => {
    sessionMocks.isAdmin.value = true
    const wrapper = mountPage()
    await flushPromises()

    const items = wrapper.findAllComponents(DropdownMenuItem)
    expect(items[items.length - 1]!.props('disabled')).toBe(false)
  })
})

// The preflight's task count is the blast radius, beside the current node list: tasks retention
// keeps after a restart or an update are not part of it.
describe('WorkloadDetailPage remove task count', () => {
  afterEach(async () => {
    const { listTasks } = await import('@/api/tasks')
    vi.mocked(listTasks).mockResolvedValue({ items: [], total: 0 })
  })

  it('counts only the tasks desired running', async () => {
    sessionMocks.isAdmin.value = true
    routeMocks.query = { confirm: 'remove' }
    const { listTasks } = await import('@/api/tasks')
    vi.mocked(listTasks).mockResolvedValue({
      items: [
        { taskId: 'task-old', nodeId: 'node-1', containerId: 'c-old', desiredState: 'shutdown', currentState: 'shutdown' },
        { taskId: 'task-current', nodeId: 'node-1', containerId: 'c-new', desiredState: 'running', currentState: 'running' },
      ],
      total: 2,
    } as never)

    const wrapper = mountPage()
    await flushPromises()

    expect(removeDialog(wrapper).props('taskCount')).toBe(1)
  })
})

// A restart recreates tasks from the definition and loses nothing: a primary confirm, not a
// destructive one.
describe('WorkloadDetailPage restart confirmation', () => {
  it('is a primary confirm with the restart glyph', async () => {
    sessionMocks.isAdmin.value = true
    routeMocks.query = { confirm: 'restart' }
    const wrapper = mountPage()
    await flushPromises()

    const restart = restartDialog(wrapper)
    expect(restart.props('open')).toBe(true)
    expect(restart.props('kind')).toBe('primary')
    expect(restart.props('icon')).toBe(RotateCw)
  })

  // actions-and-edge-cases.md, Swarm restart: the confirmation spells out the rolling recreation.
  it('states the rolling task recreation in the spec\'s words', async () => {
    sessionMocks.isAdmin.value = true
    routeMocks.query = { confirm: 'restart' }
    const wrapper = mountPage()
    await flushPromises()

    expect(restartDialog(wrapper).props('description')).toBe(
      'This will force a rolling task recreation using the existing service definition. '
      + 'It does not change the declared image, replicas, mounts, labels, or networks.',
    )
  })

  // workloads.md, Restart: a dangerous-action confirmation, from the bar as from a deep link.
  it('opens from the action bar rather than restarting a Swarm workload at once', async () => {
    sessionMocks.isAdmin.value = true
    routeMocks.query = {}
    const { restartService } = await import('@/api/mutations')
    vi.mocked(restartService).mockClear()
    const wrapper = mountPage()
    await flushPromises()

    await actionButton(wrapper, 'Restart').find('button').trigger('click')
    await flushPromises()

    expect(restartDialog(wrapper).props('open')).toBe(true)
    expect(restartService).not.toHaveBeenCalled()
  })
})

// The remove preflight's protect verdict comes from the label the backend enforces. Reading any
// other spelling would show a protected service as safe to remove, and its removal would then fail.
describe('WorkloadDetailPage remove protect label', () => {
  beforeEach(() => {
    routeMocks.query = { confirm: 'remove' }
    sessionMocks.isAdmin.value = true
  })

  async function removeDialogProtected(labels: Record<string, string>) {
    const { getService } = await import('@/api/services')
    vi.mocked(getService).mockResolvedValueOnce({ ...serviceFixture, labels })
    const wrapper = mountPage()
    await flushPromises()

    const remove = removeDialog(wrapper)
    expect(remove.props('open')).toBe(true)

    return remove.props('protected')
  }

  it('marks the removal protected when the service carries runhold.prune.protect=true', async () => {
    expect(await removeDialogProtected({ 'runhold.prune.protect': 'true' })).toBe(true)
  })

  it('does not treat the unenforced runhold.protect spelling as protection', async () => {
    expect(await removeDialogProtected({ 'runhold.protect': 'true' })).toBe(false)
  })
})

// The server lifts runhold.prune.protect for one removal when an admin sends X-Runhold-Override;
// without the switch here, a protected service could not be removed from Runhold at all.
describe('WorkloadDetailPage remove protect override', () => {
  beforeEach(() => {
    routeMocks.query = { confirm: 'remove' }
    sessionMocks.isAdmin.value = true
  })

  async function openRemove(labels: Record<string, string>) {
    const { getService } = await import('@/api/services')
    vi.mocked(getService).mockResolvedValueOnce({ ...serviceFixture, labels })
    const wrapper = mountPage()
    await flushPromises()

    return removeDialog(wrapper)
  }

  it('offers an admin the override on a protected service, and sends it when ticked', async () => {
    const { deleteService } = await import('@/api/mutations')
    listReturnMocks.returnToList.mockClear()
    vi.mocked(deleteService).mockClear()
    vi.mocked(deleteService).mockResolvedValueOnce({ operationId: 'op-1', status: 'accepted' })

    const remove = await openRemove({ 'runhold.prune.protect': 'true' })
    expect(remove.props('canOverride')).toBe(true)

    remove.vm.$emit('confirm', true)
    await flushPromises()

    expect(vi.mocked(deleteService)).toHaveBeenCalledWith('svc-1', true)
    // The removed workload's row is gone; the list the operator came from is not.
    expect(listReturnMocks.returnToList).toHaveBeenCalledWith(routerMocks, 'workloads', '/workloads')
  })

  it('removes without the override when the switch is left off', async () => {
    const { deleteService } = await import('@/api/mutations')
    vi.mocked(deleteService).mockClear()
    vi.mocked(deleteService).mockResolvedValueOnce({ operationId: 'op-1', status: 'accepted' })

    const remove = await openRemove({})
    expect(remove.props('canOverride')).toBe(false)

    remove.vm.$emit('confirm', false)
    await flushPromises()

    expect(vi.mocked(deleteService)).toHaveBeenCalledWith('svc-1', false)
  })
})

describe('WorkloadDetailPage event timeline', () => {
  beforeEach(() => {
    routeMocks.query = {}
    sessionMocks.isAdmin.value = true
  })

  it('renders merged timeline entries with their lane marker, not the audit feed', async () => {
    const { listServiceTimeline } = await import('@/api/services')
    vi.mocked(listServiceTimeline).mockResolvedValueOnce({
      items: [
        {
          id: 'task:task-1:failed',
          at: '2026-01-02T15:04:30Z',
          source: 'task',
          kind: 'danger',
          action: 'failed',
          summary: 'my-service.2 · healthcheck failed',
          node: 'pollux',
        },
        {
          id: 'docker:1',
          at: '2026-01-02T15:04:20Z',
          source: 'docker',
          kind: 'danger',
          action: 'container die',
          node: 'pollux',
        },
      ],
      total: 2,
    })

    const wrapper = mountPage()
    await flushPromises()

    const rows = wrapper.findAll('.tl-row')
    expect(rows).toHaveLength(2)
    expect(rows[0]!.classes()).toContain('danger')
    expect(rows[0]!.text()).toContain('healthcheck failed')
    expect(rows[0]!.find('.src').text()).toBe('task')
    expect(rows[1]!.find('.src').text()).toBe('event')
  })

  it('shows the timeline-specific empty state when no lane has anything', async () => {
    const wrapper = mountPage()
    await flushPromises()

    expect(wrapper.findAll('.tl-row')).toHaveLength(0)
    expect(wrapper.text()).toContain('No Docker events, task changes, or Runhold operations')
  })

  // The design system's loading-skeleton contract requires the skeleton to match the resolved
  // layout (same row/column shape) rather than a plain loading sentence.
  it('shows layout-matching skeleton rows while the timeline is loading, not plain text', async () => {
    const { listServiceTimeline } = await import('@/api/services')
    vi.mocked(listServiceTimeline).mockReturnValueOnce(new Promise(() => {}))

    const wrapper = mountPage()
    await flushPromises()

    expect(wrapper.findAll('.tl-row').length).toBeGreaterThan(0)
    expect(wrapper.find('.tl-skel-tm').exists()).toBe(true)
    expect(wrapper.find('[role="status"]').exists()).toBe(true)
  })
})


// A Compose or standalone id resolves on none of the /api/services routes. Before this the page
// asked them anyway — four guaranteed 404s — and rendered nothing at all.
describe('WorkloadDetailPage per-type rendering', () => {
  const composeId = composeWorkloadId('agent-1', 'media', 'web')
  const standaloneId = standaloneWorkloadId('agent-1', 'ctr-solo')

  function container(overrides: Record<string, unknown> = {}) {
    return {
      containerId: 'ctr-1',
      name: '/media-web-1',
      agentId: 'agent-1',
      nodeId: 'node-1',
      imageRef: 'nginx:1.27',
      status: 'running',
      restartCount: 0,
      collectedAt: '2026-01-01T00:00:00Z',
      flags: [],
      ...overrides,
    }
  }

  /** What the page last asked the runtime panel to show, if it asked at all. */
  function openedTarget() {
    const calls = panelMocks.openRuntimePanel.mock.calls
    const target = calls[calls.length - 1]?.[0] as RuntimePanelTarget | undefined

    return target?.kind === 'runtime' ? target : undefined
  }

  async function backedBy(instances: ReturnType<typeof container>[]) {
    const { listContainers } = await import('@/api/containers')
    vi.mocked(listContainers).mockResolvedValue({ items: instances, total: instances.length } as never)
  }

  beforeEach(async () => {
    panelMocks.openRuntimePanel.mockClear()
    routeMocks.query = {}
    routeMocks.params = { workloadId: composeId }
    routerMocks.push.mockClear()
    routerMocks.replace.mockClear()

    // A Compose workload's runtime target is its backing container, so the bar's state depends on
    // this list rather than on a service.
    await backedBy([container()])

    const { getWorkload } = await import('@/api/workloads')
    vi.mocked(getWorkload).mockResolvedValue({
      ...workloadFixture,
      id: composeId,
      type: 'compose',
      name: 'web',
      project: 'media',
      updateState: null,
      refreshBlockedReason: 'This node cannot refresh this Compose project',
    })
  })

  afterEach(async () => {
    routeMocks.params = { workloadId: 'svc-1' }

    const { getWorkload } = await import('@/api/workloads')
    vi.mocked(getWorkload).mockResolvedValue(workloadFixture)

    const { listContainers, getContainer } = await import('@/api/containers')
    vi.mocked(listContainers).mockResolvedValue({ items: [], total: 0 })
    vi.mocked(getContainer).mockResolvedValue(null as never)
  })

  it('renders the container-backed grid and asks no service endpoint', async () => {
    const { getService } = await import('@/api/services')
    const { listTasks } = await import('@/api/tasks')
    vi.mocked(getService).mockClear()
    vi.mocked(listTasks).mockClear()

    const wrapper = mountPage()
    await flushPromises()

    expect(wrapper.findComponent(ContainerWorkloadDetail).exists()).toBe(true)
    expect(getService).not.toHaveBeenCalled()
    expect(listTasks).not.toHaveBeenCalled()
  })

  // A sole backing container is the workload's one unambiguous target, so the bar's Restart, Stop
  // and Remove are that container's, confirmed by the same dialog its instance row opens. Nothing
  // posts to /api/services/{id}, which this workload has no id for.
  it.each([
    ['Restart', 'restart'],
    ['Remove', 'remove'],
  ])('confirms %s on the sole backing container through its instance row', async (label, action) => {
    sessionMocks.isAdmin.value = true
    const { restartService, deleteService } = await import('@/api/mutations')
    vi.mocked(restartService).mockClear()
    vi.mocked(deleteService).mockClear()

    const wrapper = mountPage()
    await flushPromises()

    if (label === 'Restart') {
      expectActionEnabled(wrapper, label)
      await actionButton(wrapper, label).find('button').trigger('click')
    } else {
      wrapper.findComponent(WorkloadDetailHeader).vm.$emit('remove')
    }
    await flushPromises()

    const request = wrapper.findComponent(InstanceActionDialog).props('request')
    expect(request).toMatchObject({ action, scope: 'one', subject: 'media-web-1' })
    expect(restartService).not.toHaveBeenCalled()
    expect(deleteService).not.toHaveBeenCalled()
  })

  // A deep link opens the same confirmation the bar does, so a Compose workload's lands on its sole
  // instance's row dialog rather than on a service dialog it has no service for.
  it.each(['restart', 'remove'])('opens the sole instance confirmation for ?confirm=%s', async (action) => {
    sessionMocks.isAdmin.value = true
    routeMocks.query = { confirm: action }

    const wrapper = mountPage()
    await flushPromises()

    expect(wrapper.findComponent(InstanceActionDialog).props('request')).toMatchObject({ action, scope: 'one' })
    expect(routerMocks.replace).toHaveBeenCalledWith({ query: {} })
  })

  it('offers Stop on the sole container only while it runs', async () => {
    sessionMocks.isAdmin.value = true

    const running = mountPage()
    await flushPromises()
    const states = running.findComponent(WorkloadDetailHeader).props('actions')
    expect(states.stopOffered).toBe(true)
    expect(states.stop).toEqual({ disabled: false, reason: undefined })

    await backedBy([container({ status: 'exited' })])
    const stopped = mountPage()
    await flushPromises()
    expect(stopped.findComponent(WorkloadDetailHeader).props('actions').stop)
      .toEqual({ disabled: true, reason: 'Container is not running' })
  })

  // Two instances have no single target: picking one silently would act on a container the
  // operator did not choose, so the bar sends them to the rows.
  it('points Restart, Stop and Remove at the rows when there are several instances', async () => {
    sessionMocks.isAdmin.value = true
    await backedBy([container(), container({ containerId: 'ctr-2', name: '/media-web-2' })])

    const wrapper = mountPage()
    await flushPromises()

    const states = wrapper.findComponent(WorkloadDetailHeader).props('actions')
    for (const key of ['restart', 'stop', 'remove'] as const) {
      expect(states[key]).toEqual({ disabled: true, reason: 'Open this from an instance in the Instances section' })
    }
  })

  // Inspect, Logs and Terminal are container-scoped, and a workload with one backing container has
  // exactly one thing to open them on. Nothing about them needs a service.
  it('enables Logs, Terminal and Inspect on a workload with one backing container', async () => {
    sessionMocks.isAdmin.value = true

    const wrapper = mountPage()
    await flushPromises()

    for (const label of ['Logs', 'Terminal', 'Inspect']) {
      expectActionEnabled(wrapper, label)
    }
  })

  it.each(['Logs', 'Terminal', 'Inspect'])(
    'opens %s on the sole backing container rather than on the workload',
    async (label) => {
      sessionMocks.isAdmin.value = true

      const wrapper = mountPage()
      await flushPromises()

      await actionButton(wrapper, label).find('button').trigger('click')
      await flushPromises()

      const opened = openedTarget()
      expect(opened?.targetType).toBe('container')
      expect(opened?.targetId).toBe('ctr-1')
    },
  )

  // Two instances are two possible targets. Picking one silently would attach the operator to a
  // container they did not choose, so the bar sends them to the Instances section instead — and
  // Inspect has to name Container Detail, because the instance rows carry no Inspect button.
  it('disables all three, instance-scoped, when more than one container backs the workload', async () => {
    sessionMocks.isAdmin.value = true
    await backedBy([container(), container({ containerId: 'ctr-2', name: '/media-web-2' })])

    const wrapper = mountPage()
    await flushPromises()

    const fromInstance = 'Open this from an instance in the Instances section'
    expectActionDisabled(wrapper, 'Logs', fromInstance)
    expectActionDisabled(wrapper, 'Terminal', fromInstance)
    expectActionDisabled(
      wrapper,
      'Inspect',
      'Open an instance from the Instances section, then Inspect there',
    )
  })

  // The bar sits at the header's right edge, and Inspect's refusal is the longest it gives: centred
  // on the button, the reason ran past the viewport and widened the page to 1511 px at 1440 (QA-138).
  it('opens the Inspect refusal leftward from its right edge', async () => {
    sessionMocks.isAdmin.value = true
    await backedBy([container(), container({ containerId: 'ctr-2', name: '/media-web-2' })])

    const wrapper = mountPage()
    await flushPromises()

    expect(actionButton(wrapper, 'Inspect').find('.has-tip').classes()).toContain('tip-end')
  })

  // At 1024 px the bar wraps to the page's left edge, where Terminal's centred refusal ran under the
  // sidebar (QA-204): it opens rightward from its left edge instead.
  it('opens the Terminal refusal rightward from its left edge', async () => {
    sessionMocks.isAdmin.value = true
    await backedBy([container(), container({ containerId: 'ctr-2', name: '/media-web-2' })])

    const wrapper = mountPage()
    await flushPromises()

    expect(actionButton(wrapper, 'Terminal').find('.has-tip').classes()).toContain('tip-start')
  })

  // The list and the projection are separate queries. Until both have answered there is no target
  // and no stale flag, and reporting either as settled would offer an action on a workload nothing
  // has vouched for yet.
  it('reports the list as still loading rather than as instance-scoped', async () => {
    sessionMocks.isAdmin.value = true

    const { listContainers } = await import('@/api/containers')
    let release: (page: unknown) => void = () => {}
    vi.mocked(listContainers).mockImplementationOnce(
      () => new Promise((resolve) => {
        release = resolve
      }) as never,
    )

    const wrapper = mountPage()
    await flushPromises()

    expectActionDisabled(wrapper, 'Logs', 'Still loading this workload')

    release({ items: [container()], total: 1 })
    await flushPromises()

    expectActionEnabled(wrapper, 'Logs')
  })

  it('disables Terminal when the sole instance is not running', async () => {
    sessionMocks.isAdmin.value = true
    await backedBy([container({ status: 'exited' })])

    const wrapper = mountPage()
    await flushPromises()

    expectActionDisabled(wrapper, 'Terminal', 'Container is not running')
    expectActionEnabled(wrapper, 'Logs')
  })

  // The palette's ?runtime= link waited on a service, which never arrives for these kinds, so it
  // never fired and the param sat in the URL doing nothing.
  it('opens the panel from ?runtime=inspect on a Compose workload', async () => {
    sessionMocks.isAdmin.value = true
    routeMocks.query = { runtime: 'inspect' }

    mountPage()
    await flushPromises()

    const opened = openedTarget()
    expect(opened?.targetType).toBe('container')
    expect(opened?.targetId).toBe('ctr-1')
    // The tab the link named, not the panel's default — which is 'inspect', so only naming the
    // panel would pass for a link that lost its tab entirely.
    expect(opened?.tab).toBe('inspect')
    expect(routerMocks.replace).toHaveBeenCalledWith({ query: {} })
  })

  // Without these the link opens the service panel, which a Compose workload has no service for:
  // an empty target id, or nothing rendered at all.
  it.each(['inspect', 'logs'])(
    'opens nothing from ?runtime=%s when more than one container backs the workload',
    async (tab) => {
      sessionMocks.isAdmin.value = true
      routeMocks.query = { runtime: tab }
      await backedBy([container(), container({ containerId: 'ctr-2', name: '/media-web-2' })])

      mountPage()
      await flushPromises()

      expect(openedTarget()).toBeUndefined()
    },
  )

  // The container list and the projection race, and the projection is where the stale flag comes
  // from. Acting on the list alone would open a terminal on a workload that is about to be reported
  // offline — and the param is stripped either way, so the link would be gone with no retry.
  it('waits for the workload before acting on a container-backed deep link', async () => {
    sessionMocks.isAdmin.value = true
    routeMocks.query = { runtime: 'terminal' }

    const { getWorkload } = await import('@/api/workloads')
    const composeWorkload = {
      ...workloadFixture,
      id: composeId,
      type: 'compose',
      name: 'web',
      project: 'media',
      updateState: null,
    }

    let releaseWorkload: (workload: unknown) => void = () => {}
    vi.mocked(getWorkload).mockImplementationOnce(
      () => new Promise((resolve) => {
        releaseWorkload = resolve
      }) as never,
    )

    mountPage()
    await flushPromises()

    // The list has resolved and the projection has not: nothing may open, and nothing may be
    // consumed either.
    expect(openedTarget()).toBeUndefined()
    expect(routerMocks.replace).not.toHaveBeenCalled()

    releaseWorkload(composeWorkload)
    await flushPromises()

    expect(openedTarget()?.targetId).toBe('ctr-1')
    expect(openedTarget()?.tab).toBe('terminal')
    expect(routerMocks.replace).toHaveBeenCalledWith({ query: {} })
  })

  it('leaves a stale workload blocked when the deep link fires', async () => {
    sessionMocks.isAdmin.value = true
    routeMocks.query = { runtime: 'terminal' }

    const { getWorkload } = await import('@/api/workloads')
    vi.mocked(getWorkload).mockResolvedValue({
      ...workloadFixture,
      id: composeId,
      type: 'compose',
      name: 'web',
      project: 'media',
      updateState: null,
      stale: true,
    } as never)

    const wrapper = mountPage()
    await flushPromises()

    expect(openedTarget()).toBeUndefined()
    expectActionDisabled(wrapper, 'Terminal', 'Agent offline — terminal unavailable')
  })

  // A standalone workload is always sole-instance and reaches its container through getContainer
  // rather than a list, so it is the branch most likely to be silently wrong.
  it('opens the panel on the container of a standalone workload', async () => {
    sessionMocks.isAdmin.value = true
    routeMocks.params = { workloadId: standaloneId }

    const { getWorkload } = await import('@/api/workloads')
    vi.mocked(getWorkload).mockResolvedValue({
      ...workloadFixture,
      id: standaloneId,
      type: 'standalone',
      name: 'solo',
      project: null,
      updateState: null,
    } as never)

    const { getContainer } = await import('@/api/containers')
    vi.mocked(getContainer).mockResolvedValue(
      container({ containerId: 'ctr-solo', name: '/solo' }) as never,
    )

    const wrapper = mountPage()
    await flushPromises()

    await actionButton(wrapper, 'Logs').find('button').trigger('click')
    await flushPromises()

    const opened = openedTarget()
    expect(opened?.targetType).toBe('container')
    expect(opened?.targetId).toBe('ctr-solo')
  })

  // Refresh digest does have an equivalent as of v0.6 Phase 6 — a workload-scoped endpoint — so
  // when it is unavailable the bar states the server's own reason rather than the workload kind.
  it('disables Refresh digest with the reason the server gave', async () => {
    sessionMocks.isAdmin.value = true

    const wrapper = mountPage()
    await flushPromises()

    expectActionDisabled(wrapper, 'Refresh digest', 'This node cannot refresh this Compose project')
  })

  // QA-98: a pinned standalone container is refused for what it is, not for its pin, and the button
  // stays in the bar, disabled with that reason.
  it.each(['semver-pinned', 'monitor', 'pinned', 'major-available'])('keeps Refresh digest visible on a %s standalone container, disabled with the type reason', async (updateState) => {
    sessionMocks.isAdmin.value = true
    routeMocks.params = { workloadId: standaloneId }

    const { getWorkload } = await import('@/api/workloads')
    vi.mocked(getWorkload).mockResolvedValue({
      ...workloadFixture, id: standaloneId, type: 'standalone', name: 'solo', project: null,
      updateState, refreshBlockedReason: 'Unavailable — nothing declares a standalone container',
    } as never)
    const { getContainer } = await import('@/api/containers')
    vi.mocked(getContainer).mockResolvedValue(container({ containerId: 'ctr-solo', name: '/solo' }) as never)

    const wrapper = mountPage()
    await flushPromises()

    expectActionDisabled(wrapper, 'Refresh digest', 'Unavailable — nothing declares a standalone container')
  })

  // The refresh that does exist goes to the workload endpoint, behind the confirmation that shows
  // the exact command — sending a `cmp_` id to /api/services/{id} would address nothing.
  it('dispatches a Compose refresh to the workload endpoint after confirmation', async () => {
    sessionMocks.isAdmin.value = true

    const { getWorkload } = await import('@/api/workloads')
    vi.mocked(getWorkload).mockResolvedValue({
      ...workloadFixture,
      id: composeId,
      type: 'compose',
      name: 'web',
      project: 'media',
      updateState: 'update-available',
      refreshBlockedReason: null,
      refreshCommand: ['/usr/local/lib/docker/cli-plugins/docker-compose', 'up', '--detach'],
    })

    const { refreshDigest, refreshWorkloadDigest } = await import('@/api/mutations')
    vi.mocked(refreshDigest).mockClear()
    vi.mocked(refreshWorkloadDigest).mockClear().mockResolvedValue({
      operationId: 'op-1',
      status: 'accepted',
      message: 'compose digest refresh accepted',
    })

    const wrapper = mountPage()
    await flushPromises()

    await actionButton(wrapper, 'Refresh digest').find('button').trigger('click')

    expect(refreshWorkloadDigest).not.toHaveBeenCalled()

    wrapper.findComponent({ name: 'ComposeRefreshDialog' }).vm.$emit('confirm')
    await flushPromises()

    expect(refreshWorkloadDigest).toHaveBeenCalledWith(composeId)
    expect(refreshDigest).not.toHaveBeenCalled()
  })

  // QA-193: the overflow copied the opaque workload ID; the spec and the prototype offer the name,
  // the service's or a standalone container's.
  it('copies the service name, or a standalone container\'s', async () => {
    const writeText = vi.fn().mockResolvedValue(undefined)
    vi.stubGlobal('navigator', { clipboard: { writeText } })

    const wrapper = mountPage()
    await flushPromises()

    const copyItem = wrapper.findAllComponents(DropdownMenuItem)[0]!
    await copyItem.trigger('click')
    await flushPromises()
    expect(writeText).toHaveBeenCalledWith('web')

    routeMocks.params = { workloadId: standaloneId }
    const { getWorkload } = await import('@/api/workloads')
    vi.mocked(getWorkload).mockResolvedValue({ ...workloadFixture, id: standaloneId, type: 'standalone', name: 'solo' })
    const standalone = mountPage()
    await flushPromises()

    const standaloneItem = standalone.findAllComponents(DropdownMenuItem)[0]!
    await standaloneItem.trigger('click')
    await flushPromises()
    expect(writeText).toHaveBeenLastCalledWith('solo')

    vi.unstubAllGlobals()
  })

  it('says so plainly when the id does not decode', async () => {
    routeMocks.params = { workloadId: 'cmp_!!!!' }

    const wrapper = mountPage()
    await flushPromises()

    expect(wrapper.text()).toContain('This link does not name a workload.')
    expect(wrapper.text()).not.toContain('Workload not found')
    expect(wrapper.findComponent(EmptyState).props('ctaTo')).toBe('/workloads')
    expect(wrapper.findComponent(ContainerWorkloadDetail).exists()).toBe(false)
  })

  // "Not found" only on a 404 (QA-49): any other failure says nothing about whether it exists, and
  // telling an operator their workload is gone when the controller merely hiccuped sends them
  // looking for an outage that is not there.
  it.each([
    [404, 'Workload not found', "Couldn't load this workload"],
    [500, "Couldn't load this workload", 'Workload not found'],
  ])('reads a %i as its own empty state', async (status, heading, notHeading) => {
    const { getWorkload } = await import('@/api/workloads')
    vi.mocked(getWorkload).mockRejectedValueOnce(new ApiError(status, status === 404 ? 'not_found' : 'internal_error', 'nope'))

    const wrapper = mountPage()
    await flushPromises()

    const empty = wrapper.findComponent(EmptyState)
    expect(empty.props('heading')).toBe(heading)
    expect(wrapper.text()).not.toContain(notHeading)
    expect(wrapper.findComponent(ContainerWorkloadDetail).exists()).toBe(false)
  })

  // A 404 on a refetch leaves the last workload in the cache; the header must stop naming it and
  // offering actions on it (QA-66).
  it('drops the header of a loaded workload when a refetch answers 404', async () => {
    const queryClient = makeQueryClient()
    const { getWorkload } = await import('@/api/workloads')
    vi.mocked(getWorkload).mockResolvedValue(workloadFixture)
    const wrapper = mountWithQuery(WorkloadDetailPage, { stubs: globalStubs, queryClient })
    await flushPromises()
    expect(wrapper.findComponent(WorkloadDetailHeader).props('workload')).not.toBeNull()

    vi.mocked(getWorkload).mockRejectedValueOnce(new ApiError(404, 'not_found', 'gone'))
    await queryClient.invalidateQueries({ queryKey: workloadKeys.all })
    await flushPromises()

    expect(wrapper.findComponent(EmptyState).props('heading')).toBe('Workload not found')
    expect(wrapper.findComponent(WorkloadDetailHeader).props('workload')).toBeNull()
    expect(wrapper.findComponent(WorkloadDetailHeader).props('service')).toBeNull()
  })

  it('keeps the Swarm grid for a Swarm id', async () => {
    routeMocks.params = { workloadId: 'svc-1' }

    const { getWorkload } = await import('@/api/workloads')
    vi.mocked(getWorkload).mockResolvedValue(workloadFixture)

    const wrapper = mountPage()
    await flushPromises()

    expect(wrapper.findComponent(ContainerWorkloadDetail).exists()).toBe(false)
    expect(wrapper.text()).toContain('my-service')
  })
})

// runhold.description and runhold.group are surfaced read-only. The description reads as prose next
// to the name it describes; the group is an identity row in the identity card. Neither offers an
// affordance that would change it: the declaration owns both.
describe('WorkloadDetailPage declared labels', () => {
  beforeEach(async () => {
    routeMocks.query = {}
    routeMocks.params = { workloadId: 'svc-1' }

    const { getWorkload } = await import('@/api/workloads')
    vi.mocked(getWorkload).mockResolvedValue({
      ...workloadFixture,
      group: 'edge',
      description: 'Public entrypoint',
    })
  })

  afterEach(async () => {
    const { getWorkload } = await import('@/api/workloads')
    vi.mocked(getWorkload).mockResolvedValue(workloadFixture)
  })

  it('shows the description under the workload name', async () => {
    const wrapper = mountPage()
    await flushPromises()

    expect(wrapper.find('.wl-description').text()).toBe('Public entrypoint')
  })

  it('shows the group as an identity row', async () => {
    const wrapper = mountPage()
    await flushPromises()

    const row = wrapper
      .findAll('.kv .k')
      .find((key) => key.text() === 'Group')

    expect(row, 'the identity card must carry a Group row').toBeDefined()
    expect(row!.element.nextElementSibling?.textContent).toBe('edge')
  })

  // The spec's identity: the service's name, its copyable ID, and where it comes from.
  it('names the service, offers its ID to copy and says it is a Swarm service', async () => {
    const wrapper = mountPage()
    await flushPromises()

    const keys = wrapper.findAll('.kv .k').map((key) => key.text())
    expect(keys).toEqual(expect.arrayContaining(['Service name', 'Service ID', 'Source']))
    const idRow = wrapper.findAll('.kv .k').find((key) => key.text() === 'Service ID')!
    expect(idRow.element.nextElementSibling?.querySelector('button')).not.toBeNull()
    const sourceRow = wrapper.findAll('.kv .k').find((key) => key.text() === 'Source')!
    expect(sourceRow.element.nextElementSibling?.textContent).toBe('Swarm service')
  })

  // Its own labels, not the column headers of the tables under them.
  it('labels the runtime tables Published ports, Networks and Mounts', async () => {
    const wrapper = mountPage()
    await flushPromises()

    expect(wrapper.findAll('.rt-grid .section-label').map((label) => label.text()))
      .toEqual(['Published ports', 'Networks', 'Mounts'])
  })

  // Swarm stores the attachment by network id; the row shows the name and the service's VIP on it.
  it('names a service network from the network list and shows its virtual IP', async () => {
    const { inspectService } = await import('@/api/services')
    vi.mocked(inspectService).mockResolvedValueOnce({
      Spec: { TaskTemplate: { Networks: [{ Target: 'net-frontend-id' }] } },
      Endpoint: { VirtualIPs: [{ NetworkID: 'net-frontend-id', Addr: '10.0.1.4/24' }] },
    })

    const wrapper = mountPage()
    await flushPromises()

    const cells = wrapper.findAll('.rt-grid .spectbl tbody td').map((cell) => cell.text())
    expect(cells).toEqual(expect.arrayContaining(['shop_frontend', '10.0.1.4']))
    expect(cells).not.toContain('net-frontend-id')
  })

  it('shows neither when the workload declares neither', async () => {
    const { getWorkload } = await import('@/api/workloads')
    vi.mocked(getWorkload).mockResolvedValue(workloadFixture)

    const wrapper = mountPage()
    await flushPromises()

    expect(wrapper.find('.wl-description').exists()).toBe(false)
  })
})

// Created is when Swarm created the service, stated as its UTC date, and never when Runhold last
// collected it -- a long-lived service would otherwise read as created today.
describe('WorkloadDetailPage Swarm creation time', () => {
  const collectedAt = '2026-06-03T14:05:00Z'

  async function serviceCreatedAt(createdAt: string | null) {
    const { getService } = await import('@/api/services')
    vi.mocked(getService).mockResolvedValue({ ...serviceFixture, collectedAt, createdAt })
  }

  function createdRow(wrapper: VueWrapper) {
    return wrapper.findAll('.kv .k').find((key) => key.text() === 'Created')
  }

  afterEach(async () => {
    const { getService } = await import('@/api/services')
    vi.mocked(getService).mockResolvedValue(serviceFixture)
  })

  // QA-100: with no task running, the digest shown is the service spec's, so it is not called Running.
  // QA-191: Running is what the running tasks report, so it needs their digests, not just a count.
  it.each([[0, 'Spec'], [2, 'Running']])('labels the digest by where it was read with %i running', async (replicasRunning, label) => {
    const { getWorkload } = await import('@/api/workloads')
    const runningDigests = replicasRunning ? [{ digest: 'sha256:' + 'a'.repeat(64), count: replicasRunning }] : undefined
    vi.mocked(getWorkload).mockResolvedValue({ ...workloadFixture, replicasRunning, runningDigests })

    const wrapper = mountPage()
    await flushPromises()

    vi.mocked(getWorkload).mockResolvedValue(workloadFixture)
    expect(wrapper.findAll('.digline .tag').map((tag) => tag.text())).toContain(label)
  })

  // QA-100: the page's absolute times read one way, so Created reads as Refresh history's Started.
  it('shows when the service was created, in the local format Refresh history uses', async () => {
    await serviceCreatedAt('2026-04-02T09:30:00Z')

    const wrapper = mountPage()
    await flushPromises()

    const row = createdRow(wrapper)
    expect(row, 'the identity card must carry a Created row').toBeDefined()
    expect(row!.element.nextElementSibling?.textContent).toBe(formatDateTime('2026-04-02T09:30:00Z'))
    expect(wrapper.text()).not.toContain(new Date(collectedAt).toLocaleString())
    expect(wrapper.text()).not.toContain(new Date(collectedAt).toLocaleDateString())
  })

  it('leaves the row out when the creation time is unknown', async () => {
    await serviceCreatedAt(null)

    const wrapper = mountPage()
    await flushPromises()

    expect(createdRow(wrapper)).toBeUndefined()
    expect(wrapper.text()).not.toContain(new Date(collectedAt).toLocaleString())
    expect(wrapper.text()).not.toContain(new Date(collectedAt).toLocaleDateString())
  })
})

describe('WorkloadDetailPage release panel', () => {
  beforeEach(() => {
    routeMocks.query = {}
    routeMocks.params = { workloadId: 'svc-1' }
    sessionMocks.isAdmin.value = true
  })

  afterEach(async () => {
    const { getService } = await import('@/api/services')
    vi.mocked(getService).mockResolvedValue(serviceFixture)

    const { getWorkload } = await import('@/api/workloads')
    vi.mocked(getWorkload).mockResolvedValue(workloadFixture)
  })

  // Both halves of the projection are set, because the server states them together: a
  // major-available workload always carries derive.go's refreshBlockedReason, and a page mounted
  // with one and not the other tests a shape the API cannot produce.
  async function mountWithRelease(release: unknown, updateState = 'major-available') {
    const { getService } = await import('@/api/services')
    vi.mocked(getService).mockResolvedValue({ ...serviceFixture, updateState, release } as never)

    const { getWorkload } = await import('@/api/workloads')
    vi.mocked(getWorkload).mockResolvedValue({
      ...workloadFixture,
      updateState,
      refreshBlockedReason: updateState === 'major-available'
        ? 'Already current on its reference; the newer major is informational — adopting it is an IaC change'
        : null,
    })

    const wrapper = mountPage()
    await flushPromises()

    return wrapper
  }

  // A newer major is already named by the update badge, so the card adds only the chip that says
  // adopting it is an IaC change — not a second release line restating the same version.
  it('names a newer major once, as the change it needs', async () => {
    const wrapper = await mountWithRelease({
      status: 'major-available',
      runningTag: '1.2.3',
      latestMajor: '2.0.0',
      candidates: [{ tag: '2.0.0', kind: 'major' }],
    })

    expect(wrapper.findAll('.rel-chip').map(chip => chip.text()))
      .toEqual(['2.0.0 available — major upgrade needs an IaC change'])
    expect(wrapper.text()).not.toContain('Upstream published')
  })

  // The release answer and the digest answer are different questions, so the card states both:
  // this workload is current on its own reference and newer versions exist elsewhere.
  it('names the newest release beside a current digest, and lists several in full', async () => {
    const wrapper = await mountWithRelease({
      status: 'minor-available',
      runningTag: '1.2.3',
      latestMinor: '1.3.0',
      latestPatch: '1.2.4',
      candidates: [
        { tag: '1.3.0', kind: 'minor' },
        { tag: '1.2.4', kind: 'patch' },
      ],
    }, 'current')

    expect(wrapper.text()).toContain('Running digest matches the declared reference.')
    expect(wrapper.text()).toContain('Upstream published 1.3.0 · running 1.2.3 — informational; adopt it in your IaC.')
    expect(wrapper.text()).toContain('Newer releases visible (informational — adopt via IaC):')
    expect(wrapper.findAll('.rel-chip').map(chip => chip.text())).toEqual(['1.3.0', '1.2.4'])
  })

  it('carries both versions into the update badge', async () => {
    const wrapper = await mountWithRelease({
      status: 'major-available',
      runningTag: '1.2.3',
      latestMajor: '2.0.0',
      candidates: [{ tag: '2.0.0', kind: 'major' }],
    })

    // The page renders more than one update badge (the header carries the workload projection's
    // own state), so this asserts on the set rather than on whichever comes first in the DOM.
    const badges = wrapper.findAll('.update-badge').map(badge => badge.text())

    expect(badges).toContain('Major available — 1.2.3 → 2.0.0')
  })

  // "Could not find out" must not read as an all-clear, so a check that did not answer says why.
  // Nothing newer, or detection turned off, needs no line: the update state above covers it.
  it.each([
    ['check-failed', 'Release check failed — Runhold could not list this repository\'s tags, so it does not know whether a newer version exists.'],
    ['scheme-not-understood', 'Version scheme not read — The running tag is not a version Runhold reads, so nothing was compared.'],
    ['none', null],
    ['disabled', null],
  ])('explains a %s release check only when it did not answer', async (status, line) => {
    const wrapper = await mountWithRelease(
      { status, runningTag: '1.2.3', candidates: [] },
      'current',
    )

    expect(wrapper.findAll('.rel-chip')).toHaveLength(0)
    if (line) expect(wrapper.find('.rel-list').text()).toBe(line)
    else expect(wrapper.find('.rel-list').exists()).toBe(false)
  })

  // Refresh resolves the declared tag, and the declared tag is already current — the newer major
  // sits behind a reference only the deployment can change. The server states that too, at greater
  // length; the tooltip shows the matrix wording every other disabled action uses.
  it('blocks Refresh digest with the matrix reason rather than the server sentence', async () => {
    const wrapper = await mountWithRelease({
      status: 'major-available',
      runningTag: '1.2.3',
      latestMajor: '2.0.0',
      candidates: [{ tag: '2.0.0', kind: 'major' }],
    })

    expectActionDisabled(wrapper, 'Refresh digest', 'Already current · major upgrade needs an IaC change')
  })

  // derive.go refuses a mixed or stale workload before it ever reaches the major, and both of those
  // refusals clear on their own. Substituting "already current" for one of them would tell an
  // operator nothing is wrong while a node is unreachable.
  it.each([
    [
      'an offline agent',
      { stale: true },
      'An agent backing this workload is offline',
    ],
    [
      'instances running different images',
      { imageState: 'mixed' as const },
      'The backing instances run different images; there is no single current digest to refresh',
    ],
  ])('keeps the server sentence when %s outranks the major', async (_name, extra, serverReason) => {
    const { getService } = await import('@/api/services')
    vi.mocked(getService).mockResolvedValue({
      ...serviceFixture,
      updateState: 'major-available',
      release: {
        status: 'major-available',
        runningTag: '1.2.3',
        latestMajor: '2.0.0',
        candidates: [{ tag: '2.0.0', kind: 'major' }],
      },
    } as never)

    const { getWorkload } = await import('@/api/workloads')
    vi.mocked(getWorkload).mockResolvedValue({
      ...workloadFixture,
      ...extra,
      updateState: 'major-available',
      refreshBlockedReason: serverReason,
    })

    const wrapper = mountPage()
    await flushPromises()

    expectActionDisabled(wrapper, 'Refresh digest', serverReason)
  })

  // The page runs two queries: the gate reads the workload projection, the state ladder re-derives
  // from the service. On the scan run that first detects a major they straddle it — the workload
  // says current with no blocked reason, the service already says major-available. The tooltip must
  // still name the major rather than blaming a registry that is working.
  it('names the major when the workload projection has not caught up yet', async () => {
    const { getService } = await import('@/api/services')
    vi.mocked(getService).mockResolvedValue({
      ...serviceFixture,
      updateState: 'major-available',
      release: {
        status: 'major-available',
        runningTag: '1.2.3',
        latestMajor: '2.0.0',
        candidates: [{ tag: '2.0.0', kind: 'major' }],
      },
    } as never)

    const { getWorkload } = await import('@/api/workloads')
    vi.mocked(getWorkload).mockResolvedValue({
      ...workloadFixture,
      updateState: 'current',
      refreshBlockedReason: null,
    })

    const wrapper = mountPage()
    await flushPromises()

    expectActionDisabled(wrapper, 'Refresh digest', 'Already current · major upgrade needs an IaC change')
  })

  it('shows no release panel at all for a service the API answered nothing about', async () => {
    const wrapper = await mountWithRelease(undefined, 'current')

    expect(wrapper.findAll('.pill.release')).toHaveLength(0)
    expect(wrapper.text()).not.toContain('Newer release visible')
    expect(wrapper.text()).not.toContain('Release state')
  })
})

// keyboard-shortcuts.md's Row and Detail Actions, on the surface that owns them. The letters open
// the same confirmation the action bar opens and never dispatch on their own: a keystroke is easy to
// fire by accident, and restart/refresh/remove are not.
describe('WorkloadDetailPage keyboard actions', () => {
  beforeEach(() => {
    routeMocks.query = {}
    routeMocks.params = { workloadId: 'svc-1' }
    routerMocks.push.mockClear()
    routerMocks.replace.mockClear()
    __resetShortcutContext()
  })

  it('opens the remove confirmation on X for an admin, and never removes outright', async () => {
    sessionMocks.isAdmin.value = true
    const wrapper = mountPage(true)
    await flushPromises()

    const { runAction } = useShortcutContext()
    expect(runAction('X')).toBe(true)
    await flushPromises()

    expect(removeDialog(wrapper).props('open')).toBe(true)

    const { deleteService } = await import('@/api/mutations')
    expect(vi.mocked(deleteService)).not.toHaveBeenCalled()
  })

  it('opens the restart confirmation on R rather than restarting', async () => {
    sessionMocks.isAdmin.value = true
    const wrapper = mountPage(true)
    await flushPromises()

    expect(useShortcutContext().runAction('R')).toBe(true)
    await flushPromises()

    expect(restartDialog(wrapper).props('open')).toBe(true)

    const { restartService } = await import('@/api/mutations')
    expect(vi.mocked(restartService)).not.toHaveBeenCalled()
  })

  // An action a viewer cannot perform is not registered at all: the overlay lists what is
  // registered, and a documented key that 403s is worse than one that is not offered.
  it('binds no admin-only letter for a viewer', async () => {
    sessionMocks.isAdmin.value = false
    mountPage(true)
    await flushPromises()

    const { runAction, activeContext } = useShortcutContext()

    expect(runAction('X')).toBe(false)
    expect(runAction('R')).toBe(false)
    expect(activeContext().actionKeys).not.toContain('X')
  })
})

// Back returns to the workloads list as the operator left it — search, filters and sort included.
describe('WorkloadDetailPage back', () => {
  it('returns to the workloads list as it was left', async () => {
    listReturnMocks.returnToList.mockClear()
    const wrapper = mountPage()
    await flushPromises()

    wrapper.findComponent({ name: 'WorkloadDetailHeader' }).vm.$emit('back')

    expect(listReturnMocks.returnToList).toHaveBeenCalledWith(routerMocks, 'workloads', '/workloads')
    expect(routerMocks.push).not.toHaveBeenCalledWith('/workloads')
  })
})

// QA-55: a pending, complete or updating service has no running replica either, and is not failed.
// The banner is the server's status, never a re-derivation from the replica counts.
describe('WorkloadDetailPage failed banner', () => {
  beforeEach(() => {
    routeMocks.query = {}
    routeMocks.params = { workloadId: 'svc-1' }
    sessionMocks.isAdmin.value = false
  })

  afterEach(async () => {
    const { getWorkload } = await import('@/api/workloads')
    vi.mocked(getWorkload).mockImplementation(() => Promise.resolve(workloadFixture))
    const { getService } = await import('@/api/services')
    vi.mocked(getService).mockResolvedValue(serviceFixture)
  })

  it.each([
    ['pending', false],
    ['complete', false],
    ['updating', false],
    ['failed', true],
  ])('a %s service with no running replica raises it: %s', async (status, raised) => {
    const { getWorkload } = await import('@/api/workloads')
    vi.mocked(getWorkload).mockImplementation(() =>
      Promise.resolve({ ...workloadFixture, status, replicasRunning: 0, replicasDesired: 1 } as never))
    const { getService } = await import('@/api/services')
    vi.mocked(getService).mockResolvedValue({ ...serviceFixture, replicasRunning: 0, replicasDesired: 1 })

    const wrapper = mountPage()
    await flushPromises()

    expect(wrapper.text().includes('Workload is failed.')).toBe(raised)
  })

  // QA-160: Placement's replicas row read a finished job as 0 / 1, with no completions.
  it('reads a finished job\'s completions in Placement', async () => {
    const { getWorkload } = await import('@/api/workloads')
    vi.mocked(getWorkload).mockImplementation(() => Promise.resolve({
      ...workloadFixture, status: 'complete', replicasRunning: 0, replicasDesired: 1, jobProgress: { completed: 1, total: 1 },
    } as never))
    const { getService } = await import('@/api/services')
    vi.mocked(getService).mockResolvedValue({ ...serviceFixture, mode: 'replicated-job', replicasRunning: 0, replicasDesired: 1 })

    const wrapper = mountPage()
    await flushPromises()

    expect(wrapper.text()).toContain('0 / 1 (1/1 completed)')
    // The header's substatus reads them too, not a bare COMPLETE · 0/1 (the lab re-check).
    expect(wrapper.find('.wl-substatus').text()).toContain('0/1 (1/1 completed)')
  })

  // QA-59: a paused rollout is not failed and is not in progress: it waits on an operator. The
  // header badge says so, and the Update in progress banner is a moving rollout's alone.
  it.each([
    ['paused', 'update-paused', false],
    ['rollback_paused', 'update-paused', false],
    ['updating', 'running', true],
  ])('a %s rollout raises Update in progress: %s', async (rolloutState, status, inProgress) => {
    const { getWorkload } = await import('@/api/workloads')
    vi.mocked(getWorkload).mockImplementation(() =>
      Promise.resolve({ ...workloadFixture, status, rolloutState } as never))
    // The service carries the same Docker state, which the page's action gates read.
    const { getService } = await import('@/api/services')
    vi.mocked(getService).mockResolvedValue({ ...serviceFixture, forensics: { updateState: rolloutState } } as never)

    const wrapper = mountPage()
    await flushPromises()

    expect(wrapper.text().includes('Update in progress.')).toBe(inProgress)
    expect(wrapper.text().includes('Workload is failed.')).toBe(false)
    const badge = wrapper.findComponent(WorkloadDetailHeader).findComponent({ name: 'StatusBadge' })
    expect(badge.props('status')).toBe(inProgress ? 'updating' : 'update-paused')
  })
})

// The Runtime resources note says how much of the service the totals cover and, separately, how
// many sampled replicas run on an engine that cannot confirm per-container accounting: both can
// hold at once, and neither may hide the other.
describe('WorkloadDetailPage stats note', () => {
  beforeEach(() => {
    routeMocks.query = {}
    routeMocks.params = { workloadId: 'svc-1' }
  })

  it('names unconfirmed replicas next to the partial coverage', async () => {
    const { getServiceStats } = await import('@/api/services')
    vi.mocked(getServiceStats).mockResolvedValueOnce({
      serviceId: 'svc-1',
      cpuPercent: 40,
      memoryBytes: 150,
      memoryLimitBytes: 1000,
      containers: 3,
      sampled: 2,
      unconfirmed: 1,
      sampledAt: '2026-01-01T00:00:00Z',
    })

    const wrapper = mountPage()
    await flushPromises()

    expect(wrapper.text()).toContain('CPU and memory cover 2 of 3 running replicas')
    expect(wrapper.text()).toContain('1 of the sampled replicas run on an engine that cannot confirm per-container accounting')
  })

  it('shows no note for a fully sampled, confirmed service', async () => {
    const { getServiceStats } = await import('@/api/services')
    vi.mocked(getServiceStats).mockResolvedValueOnce({
      serviceId: 'svc-1',
      cpuPercent: 40,
      memoryBytes: 150,
      memoryLimitBytes: 1000,
      containers: 2,
      sampled: 2,
      unconfirmed: 0,
      sampledAt: '2026-01-01T00:00:00Z',
    })

    const wrapper = mountPage()
    await flushPromises()

    expect(wrapper.text()).not.toContain('cannot confirm per-container accounting')
    expect(wrapper.text()).not.toContain('running replicas')
  })
})
