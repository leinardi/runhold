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

import { describe, it, expect, vi, beforeEach, afterEach, onTestFinished } from 'vitest'
import { toValue } from 'vue'
import { flushPromises } from '@vue/test-utils'
import NodeDetailPage from './NodeDetailPage.vue'
import ActionBtn from '@/components/detail/ActionBtn.vue'
import ConfirmDialog from '@/components/confirm/ConfirmDialog.vue'
import EmptyState from '@/components/EmptyState.vue'
import { ApiError } from '@/api/errors'
import { makeNode, makeWorkload } from '@/test/fixtures'
import { makeQueryClient, mountWithQuery } from '@/test/mountQuery'
import { listAuditEvents } from '@/api/audit'
import { nodeKeys } from '@/api/nodes'

const { route: routeMocks, router: routerMocks } = await vi.hoisted(async () => {
  const { routerHandles } = await import('@/test/mocks')
  return routerHandles()
})
const sessionMocks = await vi.hoisted(async () => ({ isAdmin: (await import('vue')).ref(false) }))

vi.mock('vue-router', () => ({
  useRoute: () => ({ params: { nodeId: 'node-1' }, query: routeMocks.query }),
  useRouter: () => routerMocks,
}))

// The return itself is listReturn's, tested over a real router there; here only which list the page
// asks to return to.
const listReturnMocks = vi.hoisted(() => ({ returnToList: vi.fn(() => Promise.resolve()) }))

vi.mock('@/router/listReturn', () => listReturnMocks)

vi.mock('@/composables/useSession', () => ({
  useSession: () => ({ isAdmin: sessionMocks.isAdmin }),
}))

vi.mock('@/composables/useToast', async () => {
  const { toastSpies } = await import('@/test/mocks')
  return { useToast: () => toastSpies() }
})

vi.mock('@/api/errors', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/api/errors')>()),
  errorMessage: (_err: unknown, fallback: string) => fallback,
}))

const problemFixtures = vi.hoisted(() => ({ items: [] as unknown[] }))

const nodeFixture = await vi.hoisted(async () => {
  const { makeNode } = await import('@/test/fixtures')
  return makeNode({
    hostname: 'castor',
    agentStatus: 'online',
    lastSeenAt: '2026-01-01T00:00:00Z',
  })
})

vi.mock('@/api/nodes', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/api/nodes')>()),
  getNode: vi.fn().mockResolvedValue(nodeFixture),
}))

const agentsFixture = vi.hoisted(() => ({ items: [] as Record<string, unknown>[] }))

vi.mock('@/api/agents', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/api/agents')>()),
  listAgents: vi.fn(() => Promise.resolve(agentsFixture.items)),
}))

vi.mock('@/api/workloads', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/api/workloads')>()),
  listWorkloads: vi.fn().mockResolvedValue({ items: [], total: 0 }),
}))

vi.mock('@/api/audit', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/api/audit')>()),
  listAuditEvents: vi.fn().mockResolvedValue({ events: [], total: 0 }),
}))

vi.mock('@/api/images', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/api/images')>()),
  listImages: vi.fn().mockResolvedValue({ items: [], total: 0 }),
}))

vi.mock('@/api/mutations', () => ({
  prunePlanForNode: vi.fn().mockResolvedValue({
    result: 'would_prune',
    detail: 'would delete 3 containers · ~1.2 GB reclaimable',
    prune: {},
    prunePolicy: { volumes: false, allImages: false },
  }),
  pruneNode: vi.fn().mockResolvedValue({ runId: 'run-1', status: 'running' }),
}))

vi.mock('@/api/problems', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/api/problems')>()),
  listProblems: vi.fn().mockImplementation(() => Promise.resolve({
    items: problemFixtures.items,
    total: problemFixtures.items.length,
  })),
}))

const panelMocks = vi.hoisted(() => ({ openRuntimePanel: vi.fn() }))

vi.mock('@/composables/useRuntimePanel', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/composables/useRuntimePanel')>()),
  openRuntimePanel: panelMocks.openRuntimePanel,
}))

const globalStubs = {
  RunOutcome: true,
  PrunePlanCategories: true,
}

function mountPage() {
  return mountWithQuery(NodeDetailPage, { stubs: globalStubs })
}

// The prune confirmation's "What will happen" lines: the plan first, then the policy and limits.
function willHappen(dialog: { props: (key: 'preflight') => unknown }): string[] {
  return (dialog.props('preflight') as { willHappen: string[] }).willHappen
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

function findActionBtn(wrapper: ReturnType<typeof mountPage>, label: string) {
  const btn = wrapper.findAllComponents(ActionBtn).find((candidate) => candidate.props('label') === label)
  expect(btn).toBeDefined()
  return btn!
}

// A prune preview is a dry run against the engine: nothing asks the agent for one until the
// operator does, and POST /nodes/{id}/prune/plan is admin-only.
describe('NodeDetailPage prune preview on demand', () => {
  beforeEach(async () => {
    routeMocks.query = {}
    sessionMocks.isAdmin.value = false
    vi.clearAllMocks()

    const { getNode } = await import('@/api/nodes')
    vi.mocked(getNode).mockResolvedValue(nodeFixture)
    const { prunePlanForNode } = await import('@/api/mutations')
    vi.mocked(prunePlanForNode).mockResolvedValue({
      result: 'would_prune',
      detail: 'would delete 3 containers · ~1.2 GB reclaimable',
      prune: {},
      prunePolicy: { volumes: false, allImages: false },
    } as never)
  })

  it('does not ask for a plan when an admin opens the page', async () => {
    sessionMocks.isAdmin.value = true
    const { prunePlanForNode } = await import('@/api/mutations')
    const wrapper = mountPage()
    await flushPromises()

    expect(prunePlanForNode).not.toHaveBeenCalled()
    expect(wrapper.text()).toContain('No preview yet.')
  })

  it('asks for a plan when an admin runs the preview, and stamps the result', async () => {
    sessionMocks.isAdmin.value = true
    const { prunePlanForNode } = await import('@/api/mutations')
    const wrapper = mountPage()
    await flushPromises()

    findActionBtn(wrapper, 'Run prune preview').vm.$emit('click')
    await flushPromises()

    expect(prunePlanForNode).toHaveBeenCalledWith('node-1')
    expect(wrapper.text()).toContain('ran at')
    expect(wrapper.text()).not.toContain('No preview yet.')
  })

  // QA-91: the footer's figure leaves volumes out unless the policy prunes them, and says which.
  it.each([
    [false, 'Reclaimable: at least 2.0 GB · volumes excluded by default · dry-run estimate'],
    [true, 'Reclaimable: at least 7.0 GB · volumes included · dry-run estimate'],
  ])('totals the reclaimable space with volumes %s', async (volumes, footer) => {
    sessionMocks.isAdmin.value = true
    const { prunePlanForNode } = await import('@/api/mutations')
    vi.mocked(prunePlanForNode).mockResolvedValue({
      result: 'would_prune',
      prune: {
        containers: { count: 3, spaceReclaimed: 1_500_000_000 },
        images: { count: 2, spaceReclaimed: 500_000_000 },
        volumes: { count: 1, spaceReclaimed: 5_000_000_000 },
      },
      prunePolicy: { volumes, allImages: false },
    } as never)
    const wrapper = mountPage()
    await flushPromises()

    findActionBtn(wrapper, 'Run prune preview').vm.$emit('click')
    await flushPromises()

    expect(wrapper.find('.prune-foot').text()).toContain(footer)
    expect(wrapper.find('.prune-foot').text()).not.toContain('never touched')
    expect(wrapper.find('.prune-note').text()).toContain('Running containers, named volumes (unless enabled), and tagged images are never touched.')
  })

  it('shows a viewer the preview button, disabled, with the reason', async () => {
    const { prunePlanForNode } = await import('@/api/mutations')
    const wrapper = mountPage()
    await flushPromises()

    const cta = findActionBtn(wrapper, 'Run prune preview')
    expect(cta.props('disabled')).toBe(true)
    expect(wrapper.text()).toContain('Admin role required')

    cta.vm.$emit('click')
    await flushPromises()

    expect(prunePlanForNode).not.toHaveBeenCalled()
  })

  it('runs the preview from a ?preview=prune link for an admin', async () => {
    sessionMocks.isAdmin.value = true
    routeMocks.query = { preview: 'prune' }
    const { prunePlanForNode } = await import('@/api/mutations')
    mountPage()
    await flushPromises()

    expect(prunePlanForNode).toHaveBeenCalledWith('node-1')
  })

  it('says the preview is unavailable, and asks for nothing, while the agent is offline', async () => {
    sessionMocks.isAdmin.value = true
    routeMocks.query = { preview: 'prune' }
    const { getNode } = await import('@/api/nodes')
    vi.mocked(getNode).mockResolvedValue(makeNode({ ...nodeFixture, agentStatus: 'offline' }))
    const { prunePlanForNode } = await import('@/api/mutations')
    const wrapper = mountPage()
    await flushPromises()

    expect(prunePlanForNode).not.toHaveBeenCalled()
    expect(wrapper.text()).toContain('Prune preview is unavailable')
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
    vi.mocked(getNode).mockResolvedValue(makeNode({ ...nodeFixture, telemetry }))

    const wrapper = mountPage()
    await flushPromises()

    expect(wrapper.text()).toContain('8.2 GB')
    expect(wrapper.text()).toContain('109.4 of 120 GB used')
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
    vi.mocked(getNode).mockResolvedValue(makeNode({ ...nodeFixture, telemetry }))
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
    vi.mocked(getNode).mockResolvedValue(makeNode({ ...nodeFixture, telemetry, agentStatus: 'offline' }))

    const wrapper = mountPage()
    await flushPromises()

    expect(wrapper.text()).toContain('unknown · stale')
    expect(wrapper.text()).not.toContain('109.4 of 120 GB used')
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
    vi.mocked(getNode).mockResolvedValue(makeNode({
      ...nodeFixture,
      agentStatus: 'degraded',
      telemetry: {
        diskUsedPercent: 91.2,
        diskTotalBytes: 120_000_000_000,
        reclaimableBytes: 8_200_000_000,
        collectedAt: '2026-06-03T14:30:00Z',
      },
    }))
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

    expect(wrapper.text()).toContain('109.4 of 120 GB used')
    expect(wrapper.get('.disktag').text()).toContain('Disk pressure')
  })
})

// Run prune is a destructive, admin-only action on one node. The dialog is what makes it safe to
// offer at all: it names what will be deleted, on which node, and that nothing declared is touched.
describe('NodeDetailPage run prune', () => {
  beforeEach(async () => {
    problemFixtures.items = []
    sessionMocks.isAdmin.value = true
    vi.clearAllMocks()

    // clearAllMocks strips the module mocks' return values too, so the fixtures this describe
    // depends on — a reachable node and a preview with something in it — are re-established here.
    const { getNode } = await import('@/api/nodes')
    vi.mocked(getNode).mockResolvedValue(nodeFixture)

    const { prunePlanForNode, pruneNode } = await import('@/api/mutations')
    vi.mocked(prunePlanForNode).mockResolvedValue({
      result: 'would_prune',
      detail: 'would delete 3 containers · ~1.2 GB reclaimable',
      prune: {},
      prunePolicy: { volumes: false, allImages: false },
    } as never)
    vi.mocked(pruneNode).mockResolvedValue({ runId: 'run-1', status: 'running' } as never)
  })

  async function openConfirm() {
    const wrapper = mountPage()
    await flushPromises()

    const runPrune = wrapper.findAllComponents(ActionBtn)
      .find((btn) => btn.props('label') === 'Run prune')
    expect(runPrune).toBeDefined()

    runPrune!.vm.$emit('click')
    await flushPromises()

    return wrapper
  }

  it('offers the action to an admin on a reachable node', async () => {
    const wrapper = mountPage()
    await flushPromises()

    const runPrune = wrapper.findAllComponents(ActionBtn)
      .find((btn) => btn.props('label') === 'Run prune')

    expect(runPrune?.props('disabled')).toBe(false)
  })

  it('refuses it to a viewer', async () => {
    sessionMocks.isAdmin.value = false

    const wrapper = mountPage()
    await flushPromises()

    const runPrune = wrapper.findAllComponents(ActionBtn)
      .find((btn) => btn.props('label') === 'Run prune')

    expect(runPrune?.props('disabled')).toBe(true)
  })

  it('refuses it while the agent is unreachable', async () => {
    const { getNode } = await import('@/api/nodes')
    vi.mocked(getNode).mockResolvedValue(makeNode({ ...nodeFixture, agentStatus: 'offline' }))

    const wrapper = mountPage()
    await flushPromises()

    const runPrune = wrapper.findAllComponents(ActionBtn)
      .find((btn) => btn.props('label') === 'Run prune')

    expect(runPrune?.props('disabled')).toBe(true)
  })

  // The blast radius is this node's own dry-run plan, not a generic warning.
  it('shows what the prune would delete here, and that nothing declared is touched', async () => {
    const wrapper = await openConfirm()

    const dialog = wrapper.findComponent(ConfirmDialog)
    expect(dialog.props('open')).toBe(true)
    expect(dialog.props('kind')).toBe('danger')
    expect(dialog.props('title')).toContain('castor')
    expect(dialog.props('override')).toMatchObject({ label: 'Override protect label' })

    const lines = willHappen(dialog)
    expect(lines[0]).toContain('would delete 3 containers')
    expect(lines.some((line) => line.includes('Policy:'))).toBe(true)
    expect(lines.some((line) => line.includes('Never touches service definitions'))).toBe(true)
  })

  // A failed preview's detail is an error string; putting it where the deletion plan goes would
  // read as if the error were what the prune will do.
  it('falls back to saying the plan is unknown when the preview failed', async () => {
    const { prunePlanForNode } = await import('@/api/mutations')
    vi.mocked(prunePlanForNode).mockResolvedValue({
      result: 'failed',
      detail: 'agent offline',
      prunePolicy: { volumes: false, allImages: false },
    } as never)

    const wrapper = await openConfirm()

    const lines = willHappen(wrapper.findComponent(ConfirmDialog))

    expect(lines[0]).toContain('No preview is available')
    expect(lines[0]).not.toContain('agent offline')
  })

  // The tooltip names the action being hovered and the reason that actually applies to it.
  it('tells a viewer why running a prune is refused, in terms of this action', async () => {
    sessionMocks.isAdmin.value = false

    const wrapper = mountPage()
    await flushPromises()

    const runPrune = wrapper.findAllComponents(ActionBtn)
      .find((btn) => btn.props('label') === 'Run prune')

    expect(runPrune?.props('reason')).toBe('Admin role required')
  })

  it('starts the run and reports it, carrying the protect override the operator opted into', async () => {
    const { pruneNode } = await import('@/api/mutations')
    const wrapper = await openConfirm()

    wrapper.findComponent(ConfirmDialog).vm.$emit('confirm', true)
    await flushPromises()

    expect(pruneNode).toHaveBeenCalledWith('node-1', true)
  })
})

// "Run prune" confirms against this node's own dry-run plan, so it fetches one first unless the
// cached plan is under five minutes old.
describe('NodeDetailPage run prune plan freshness', () => {
  const T0 = new Date('2026-06-03T14:00:00Z').getTime()

  beforeEach(async () => {
    routeMocks.query = {}
    sessionMocks.isAdmin.value = true
    vi.clearAllMocks()
    vi.useFakeTimers({ toFake: ['Date'] })
    vi.setSystemTime(T0)

    const { getNode } = await import('@/api/nodes')
    vi.mocked(getNode).mockResolvedValue(nodeFixture)
    const { prunePlanForNode } = await import('@/api/mutations')
    vi.mocked(prunePlanForNode).mockResolvedValue({
      result: 'would_prune',
      detail: 'would delete 3 containers · ~1.2 GB reclaimable',
      prune: {},
      prunePolicy: { volumes: false, allImages: false },
    } as never)
  })

  afterEach(() => {
    vi.useRealTimers()
  })

  it('waits for a plan before opening the confirmation', async () => {
    const { prunePlanForNode } = await import('@/api/mutations')
    let resolvePlan!: (plan: unknown) => void
    vi.mocked(prunePlanForNode).mockImplementationOnce(() => new Promise((resolve) => { resolvePlan = resolve }) as never)

    const wrapper = mountPage()
    await flushPromises()

    findActionBtn(wrapper, 'Run prune').vm.$emit('click')
    await flushPromises()

    expect(prunePlanForNode).toHaveBeenCalledTimes(1)
    expect(wrapper.findComponent(ConfirmDialog).props('open')).toBe(false)

    resolvePlan({ result: 'would_prune', detail: 'would delete 1 image', prune: {}, prunePolicy: { volumes: false, allImages: false } })
    await flushPromises()

    const dialog = wrapper.findComponent(ConfirmDialog)
    expect(dialog.props('open')).toBe(true)
    expect(willHappen(dialog)[0]).toContain('would delete 1 image')
  })

  it('reuses a plan taken 4m59s ago and asks again once it is 5m00s old', async () => {
    const { prunePlanForNode } = await import('@/api/mutations')
    const wrapper = mountPage()
    await flushPromises()

    findActionBtn(wrapper, 'Run prune preview').vm.$emit('click')
    await flushPromises()
    expect(prunePlanForNode).toHaveBeenCalledTimes(1)

    vi.setSystemTime(T0 + 4 * 60_000 + 59_000)
    findActionBtn(wrapper, 'Run prune').vm.$emit('click')
    await flushPromises()

    expect(prunePlanForNode).toHaveBeenCalledTimes(1)
    expect(wrapper.findComponent(ConfirmDialog).props('open')).toBe(true)

    wrapper.findComponent(ConfirmDialog).vm.$emit('cancel')
    await flushPromises()

    vi.setSystemTime(T0 + 5 * 60_000)
    findActionBtn(wrapper, 'Run prune').vm.$emit('click')
    await flushPromises()

    expect(prunePlanForNode).toHaveBeenCalledTimes(2)
    expect(wrapper.findComponent(ConfirmDialog).props('open')).toBe(true)
  })

  it('opens the confirmation on a failed plan, saying the plan is unknown', async () => {
    const { prunePlanForNode } = await import('@/api/mutations')
    vi.mocked(prunePlanForNode).mockRejectedValue(new Error('agent unreachable'))

    const wrapper = mountPage()
    await flushPromises()

    findActionBtn(wrapper, 'Run prune').vm.$emit('click')
    await flushPromises()

    const dialog = wrapper.findComponent(ConfirmDialog)
    expect(dialog.props('open')).toBe(true)
    expect(willHappen(dialog)[0]).toContain('No preview is available')
  })
})

describe('NodeDetailPage navigation and capacity', () => {
  beforeEach(async () => {
    routeMocks.query = {}
    routerMocks.push.mockClear()
    sessionMocks.isAdmin.value = false
    vi.clearAllMocks()

    const { getNode } = await import('@/api/nodes')
    vi.mocked(getNode).mockResolvedValue(makeNode({
      ...nodeFixture,
      cpuCount: 8,
      memBytes: 32 * 1024 ** 3,
      containerCount: 5,
    }))
    const { listWorkloads } = await import('@/api/workloads')
    vi.mocked(listWorkloads).mockResolvedValue({
      items: [makeWorkload({ id: 'cmp_web', type: 'compose', name: 'web' })],
      total: 1,
    } as never)
  })

  it('shows the host capacity in one tile', async () => {
    const wrapper = mountPage()
    await flushPromises()

    const tile = wrapper.findAll('.sumcard').find((card) => card.text().includes('Capacity'))
    expect(tile).toBeDefined()
    expect(tile!.text()).toContain('8 vCPU')
    expect(tile!.text()).toContain('32 GiB RAM')
  })

  // QA-135: the tile is the engine's figure, not the prune preview's, and its label says so where
  // every reader sees it, not only in a hover title.
  it('labels the reclaimable tile as the engine-wide figure', async () => {
    const wrapper = mountPage()
    await flushPromises()

    const label = wrapper.findAll('.sumcard .k').find((k) => k.text().startsWith('Disk reclaimable'))
    expect(label?.text()).toBe('Disk reclaimable · engine-wide')
    expect(label?.attributes('title')).toContain('not the prune preview')
  })

  it('counts the workloads and containers on this node', async () => {
    const wrapper = mountPage()
    await flushPromises()

    expect(wrapper.text()).toContain('1 workloads · 5 containers')
  })

  it('opens a workload from its row by click, Enter and Space', async () => {
    const wrapper = mountPage()
    await flushPromises()

    const row = wrapper.get('tr.rowlink')
    expect(row.attributes('role')).toBe('button')
    expect(row.attributes('tabindex')).toBe('0')

    await row.trigger('click')
    await row.trigger('keydown', { key: 'Enter' })
    await row.trigger('keydown', { key: ' ' })

    expect(routerMocks.push).toHaveBeenCalledTimes(3)
    expect(routerMocks.push).toHaveBeenCalledWith('/workloads/cmp_web')
  })

  // QA-93: a Compose service's name is only unique within its project, so the row carries it, in
  // the cell and in what a screen reader hears. A Swarm stack name is already in the service name.
  it('prefixes a Compose workload with its project, and not a Swarm one', async () => {
    const { listWorkloads } = await import('@/api/workloads')
    vi.mocked(listWorkloads).mockResolvedValue({
      items: [
        makeWorkload({ id: 'cmp_web', type: 'compose', name: 'web', project: 'media' }),
        makeWorkload({ id: 'svc_api', type: 'swarm', name: 'core_api', project: 'core' }),
      ],
      total: 2,
    } as never)
    const wrapper = mountPage()
    await flushPromises()

    const [swarm, compose] = wrapper.findAll('tr.rowlink')
    expect(compose!.get('td[data-label="Workload"]').text()).toBe('media/web')
    expect(compose!.find('.proj').exists()).toBe(true)
    expect(compose!.attributes('aria-label')).toBe('Open workload media/web')
    expect(swarm!.get('td[data-label="Workload"]').text()).toBe('core_api')
    expect(swarm!.attributes('aria-label')).toBe('Open workload core_api')
  })

  // QA-185: the server sorts by the bare service name, which scattered a Compose project's
  // services; the rows read by the qualified name the cell shows, as the prototype sorts by full ID.
  it('orders the workloads by their qualified name', async () => {
    const { listWorkloads } = await import('@/api/workloads')
    vi.mocked(listWorkloads).mockResolvedValue({
      items: [
        makeWorkload({ id: 'c-api', type: 'compose', name: 'api', project: 'shop' }),
        makeWorkload({ id: 's-core', type: 'swarm', name: 'core_x', project: 'core' }),
        makeWorkload({ id: 'c-db', type: 'compose', name: 'db', project: 'media' }),
        makeWorkload({ id: 'c-web', type: 'compose', name: 'web', project: 'media' }),
      ],
      total: 4,
    } as never)
    const wrapper = mountPage()
    await flushPromises()

    expect(wrapper.findAll('tr.rowlink').map((row) => row.get('td[data-label="Workload"]').text()))
      .toEqual(['core_x', 'media/db', 'media/web', 'shop/api'])
  })

  // Every kind of workload runs on a node, and only the server knows which ones without fetching
  // the whole inventory: the card asks it for this node, and counts what it says is there.
  it('lists the workloads the server places on this node, counting its total', async () => {
    const { listWorkloads } = await import('@/api/workloads')
    vi.mocked(listWorkloads).mockResolvedValue({
      items: [makeWorkload({ id: 'cmp_web', type: 'compose', name: 'web' })],
      total: 501,
    } as never)

    const wrapper = mountPage()
    await flushPromises()

    expect(vi.mocked(listWorkloads).mock.calls[0]![0]).toMatchObject({ node: 'node-1' })
    expect(wrapper.text()).toContain('501 workloads · 5 containers')
  })

  // The badge is the workload's own state: a rollout in flight or paused says so, and a finished
  // job is complete, where the replica count alone would read Pending or Failed.
  it("shows each workload's own state, its rollout over its replicas", async () => {
    const { listWorkloads } = await import('@/api/workloads')
    vi.mocked(listWorkloads).mockResolvedValue({
      items: [
        makeWorkload({ id: 'w-upd', name: 'api', status: 'pending', rolloutState: 'updating' }),
        makeWorkload({ id: 'w-pau', name: 'pay', status: 'running', rolloutState: 'paused' }),
        makeWorkload({ id: 'w-job', name: 'backup', status: 'complete' }),
        makeWorkload({ id: 'w-bad', name: 'bad', status: 'failed', rolloutState: 'updating' }),
      ],
      total: 4,
    } as never)

    const wrapper = mountPage()
    await flushPromises()

    const states = wrapper.findAll('tr.rowlink').map((row) => row.get('[role="status"]').text())
    // api, backup, bad, pay: the rows read in name order.
    expect(states).toEqual(['Updating', 'Complete', 'Failed', 'Update paused'])
    expect(wrapper.find('.stale').exists()).toBe(false)
  })

  it('marks every state stale while the node\'s agent is offline', async () => {
    const { getNode } = await import('@/api/nodes')
    vi.mocked(getNode).mockResolvedValue(makeNode({ ...nodeFixture, agentStatus: 'offline' }))

    const wrapper = mountPage()
    await flushPromises()

    expect(wrapper.get('tr.rowlink').find('.stale').exists()).toBe(true)
  })

  // QA-184: the five actions were a plain row, which wrapped into a block of buttons on a phone. They
  // are the detail action bar every detail page uses, which moves them into its bottom sheet there.
  it('puts its actions in the detail action bar', async () => {
    const wrapper = mountPage()
    await flushPromises()

    const bar = wrapper.get(`[role="toolbar"][aria-label="Actions for ${nodeFixture.hostname}"]`)
    expect(bar.findAll('button.act-btn').map((button) => button.text()))
      .toEqual(['Inspect', 'Prune preview', 'Run prune', 'View containers', 'View agent logs'])
  })

  it('opens the containers list filtered to this node', async () => {
    const wrapper = mountPage()
    await flushPromises()

    const viewContainers = wrapper.findAll('button').find((btn) => btn.text().includes('View containers'))
    expect(viewContainers).toBeDefined()
    await viewContainers!.trigger('click')

    // A fresh list scoped to this node, not the containers list as it was last left.
    expect(routerMocks.push).toHaveBeenCalledWith({ path: '/containers', query: { node: 'node-1' } })
    expect(listReturnMocks.returnToList).not.toHaveBeenCalled()
  })

  it('returns to the nodes list as it was left', async () => {
    const wrapper = mountPage()
    await flushPromises()

    await wrapper.getComponent({ name: 'DetailBackBtn' }).trigger('click')

    expect(listReturnMocks.returnToList).toHaveBeenCalledWith(routerMocks, 'nodes', '/nodes')
  })
})

// The agent's own logs need only its session: a degraded agent (Docker unreachable) still serves
// them, so the action is refused only when the agent is offline.
describe('NodeDetailPage agent logs', () => {
  beforeEach(() => {
    routeMocks.query = {}
    sessionMocks.isAdmin.value = false
    vi.clearAllMocks()
  })

  for (const agentStatus of ['online', 'degraded'] as const) {
    it(`opens the agent's logs in the runtime panel when the agent is ${agentStatus}`, async () => {
      const { getNode } = await import('@/api/nodes')
      vi.mocked(getNode).mockResolvedValue(makeNode({ ...nodeFixture, agentId: 'agent-1', agentStatus }))

      const wrapper = mountPage()
      await flushPromises()

      const action = findActionBtn(wrapper, 'View agent logs')
      expect(action.props('disabled')).toBe(false)

      action.vm.$emit('click')
      await flushPromises()

      expect(panelMocks.openRuntimePanel).toHaveBeenCalledOnce()
      const [target] = panelMocks.openRuntimePanel.mock.calls[0]
      expect(target).toMatchObject({ kind: 'runtime', targetType: 'node', tab: 'logs', agentId: 'agent-1' })
      // Read live, not captured: an agent going offline while its logs are open takes the tab away.
      expect(toValue(target.agentStatus)).toBe(agentStatus)
    })
  }

  it('refuses the agent logs of an offline agent, saying why', async () => {
    const { getNode } = await import('@/api/nodes')
    vi.mocked(getNode).mockResolvedValue(makeNode({ ...nodeFixture, agentId: 'agent-1', agentStatus: 'offline' }))

    const wrapper = mountPage()
    await flushPromises()

    const action = findActionBtn(wrapper, 'View agent logs')
    expect(action.props('disabled')).toBe(true)
    expect(action.props('reason')).toBe('Agent offline — no live log stream')
  })
})

describe('NodeDetailPage agent logs availability', () => {
  beforeEach(() => {
    routeMocks.query = {}
    vi.clearAllMocks()
  })

  it('says no agent is bound when there is none, rather than calling it offline', async () => {
    const { getNode } = await import('@/api/nodes')
    vi.mocked(getNode).mockResolvedValue(makeNode({ ...nodeFixture, agentId: null, agentStatus: 'online' }))

    const wrapper = mountPage()
    await flushPromises()

    const action = findActionBtn(wrapper, 'View agent logs')
    expect(action.props('disabled')).toBe(true)
    expect(action.props('reason')).toBe('No agent is bound to this node — no log stream')
  })

  // The panel offers no Agent logs tab for an agent whose status is unknown; the button agrees.
  it('refuses the agent logs while the agent\'s status is unknown', async () => {
    const { getNode } = await import('@/api/nodes')
    vi.mocked(getNode).mockResolvedValue(makeNode({ ...nodeFixture, agentId: 'agent-1', agentStatus: null }))

    const wrapper = mountPage()
    await flushPromises()

    expect(findActionBtn(wrapper, 'View agent logs').props('disabled')).toBe(true)
  })
})

// A node's events say what happened, as Activity does: the action name alone cannot tell a prune
// from its dry-run preview, or say what either reclaimed (QA-37).
describe('NodeDetailPage recent node events', () => {
  beforeEach(() => {
    routeMocks.query = {}
    vi.clearAllMocks()
  })

  afterEach(() => {
    vi.mocked(listAuditEvents).mockResolvedValue({ events: [], meta: { total: 0, limit: 10, offset: 0 } })
  })

  it('reads a dry-run prune as what it would remove, with the phrase Activity shows', async () => {
    vi.mocked(listAuditEvents).mockResolvedValue({
      events: [{
        operationId: 'op-preview',
        trigger: 'manual',
        actor: 'admin',
        targetType: 'node',
        targetId: 'node-1',
        action: 'node.prune',
        result: 'success',
        startedAt: '2026-10-17T09:00:00Z',
        outcome: { kind: 'prune', prune: { dryRun: true, reclaimedBytes: 15_100_000_000, removed: 687 } },
      }],
      meta: { total: 1, limit: 10, offset: 0 },
    })

    const wrapper = mountPage()
    await flushPromises()

    // QA-100 and QA-171: the action, then the phrase Activity shows for it (nodes.md). On this page
    // the target is the node itself, so it goes unnamed.
    const row = wrapper.get('.tl-row .tx').text()
    expect(row).toMatch(/^node\.prune · would reclaim/)
    expect(row).toContain('would remove 687')
    expect(row).not.toMatch(/\d removed/)
  })

  // QA-70: the card asks for every event recorded on the node (the node_id filter), not only the
  // ones that target it, so a container restarted here is in its history.
  it('asks for the events recorded on the node and lists one that targets a container on it', async () => {
    vi.mocked(listAuditEvents).mockResolvedValue({
      events: [{
        operationId: 'op-restart',
        trigger: 'manual',
        actor: 'admin',
        targetType: 'container',
        targetId: 'ctr-on-node-1',
        nodeId: 'node-1',
        action: 'container.restart',
        result: 'success',
        startedAt: '2026-10-17T09:00:00Z',
      }],
      meta: { total: 1, limit: 10, offset: 0 },
    })

    const wrapper = mountPage()
    await flushPromises()

    expect(listAuditEvents).toHaveBeenCalledWith({ nodeId: 'node-1', limit: 10 }, expect.anything())
    expect(listAuditEvents).not.toHaveBeenCalledWith(expect.objectContaining({ targetId: 'node-1' }), expect.anything())
    expect(wrapper.get('.tl-row .tx').text()).toContain('container.restart')
  })
})

// The node is refetched far less often than a seconds-counted age moves, so each of these ages runs
// on a clock of its own rather than being read once when the page renders.
describe('NodeDetailPage relative times', () => {
  afterEach(() => {
    vi.useRealTimers()
  })

  // QA-163: the header read the node's lastSeenAt, which moves only on the 5-minute resync; the
  // agent's moves with every 30-second heartbeat.
  it('reads every heartbeat age from the agent, not the node', async () => {
    const { getNode } = await import('@/api/nodes')
    vi.useFakeTimers({ toFake: ['Date', 'setInterval', 'clearInterval'] })
    vi.setSystemTime(new Date('2026-01-01T00:05:00Z'))
    vi.mocked(getNode).mockResolvedValueOnce(makeNode({
      hostname: 'castor',
      agentId: 'agent-castor',
      agentStatus: 'offline',
      lastSeenAt: '2026-01-01T00:00:00Z',
    }))
    agentsFixture.items = [{ agentId: 'agent-castor', nodeId: 'node-1', lastSeenAt: '2026-01-01T00:04:50Z' }]
    onTestFinished(() => {
      agentsFixture.items = []
    })

    const wrapper = mountPage()
    await flushPromises()

    expect(wrapper.findAll('.nd-head .meta .mono').at(-1)?.text()).toBe('10s ago')
    expect(wrapper.get('.banner.warn .body').text()).toContain('Last contact 10s ago.')
    expect(wrapper.get('.nd-grid .sumcard .sub').text()).toBe('last seen 10s ago')
    expect(wrapper.get('.card-note').text()).toContain('went offline 10s ago')
  })

  // The agent list is re-read on the heartbeat cadence: no stream event announces a heartbeat, so
  // read once, the age would count up from the page's first load for an agent checking in every 30 s.
  it('takes each new heartbeat as it lands', async () => {
    const { getNode } = await import('@/api/nodes')
    vi.useFakeTimers({ toFake: ['Date', 'setInterval', 'clearInterval'] })
    vi.setSystemTime(new Date('2026-01-01T00:05:00Z'))
    vi.mocked(getNode).mockResolvedValueOnce(makeNode({ agentId: 'agent-1', lastSeenAt: '2026-01-01T00:00:00Z' }))
    agentsFixture.items = [{ agentId: 'agent-1', nodeId: 'node-1', lastSeenAt: '2026-01-01T00:04:50Z' }]
    onTestFinished(() => {
      agentsFixture.items = []
    })

    const wrapper = mountPage()
    await flushPromises()
    expect(wrapper.findAll('.nd-head .meta .mono').at(-1)?.text()).toBe('10s ago')

    agentsFixture.items = [{ agentId: 'agent-1', nodeId: 'node-1', lastSeenAt: '2026-01-01T00:05:28Z' }]
    await vi.advanceTimersByTimeAsync(30_000)
    await flushPromises()

    expect(wrapper.findAll('.nd-head .meta .mono').at(-1)?.text()).toBe('2s ago')
  })

  it('moves every heartbeat age with the clock, without a refetch', async () => {
    const { getNode } = await import('@/api/nodes')
    vi.useFakeTimers({ toFake: ['Date', 'setInterval', 'clearInterval'] })
    vi.setSystemTime(new Date('2026-01-01T00:00:10Z'))
    vi.mocked(getNode).mockResolvedValueOnce(makeNode({
      hostname: 'castor',
      agentStatus: 'offline',
      lastSeenAt: '2026-01-01T00:00:00Z',
    }))

    const wrapper = mountPage()
    await flushPromises()

    const ages = () => ({
      header: wrapper.findAll('.nd-head .meta .mono').at(-1)?.text(),
      banner: wrapper.get('.banner.warn .body').text(),
      tile: wrapper.get('.nd-grid .sumcard .sub').text(),
      events: wrapper.get('.card-note').text(),
    })
    expect(ages()).toEqual({
      header: '10s ago',
      banner: expect.stringContaining('Last contact 10s ago.'),
      tile: 'last seen 10s ago',
      events: expect.stringContaining('went offline 10s ago'),
    })

    vi.advanceTimersByTime(5000)
    await flushPromises()

    expect(ages()).toEqual({
      header: '15s ago',
      banner: expect.stringContaining('Last contact 15s ago.'),
      tile: 'last seen 15s ago',
      events: expect.stringContaining('went offline 15s ago'),
    })
    expect(getNode).toHaveBeenCalledTimes(1)
  })
})

// QA-66: a node the API cannot return gets its own empty state, not a back link over a blank page.
// "Not found" only on a 404; any other failure says nothing about whether the node still exists.
describe('NodeDetailPage missing node', () => {
  beforeEach(() => {
    routeMocks.query = {}
  })

  it.each([
    [404, 'Node not found', "Couldn't load this node"],
    [500, "Couldn't load this node", 'Node not found'],
  ])('reads a %i as its own empty state', async (status, heading, notHeading) => {
    const { getNode } = await import('@/api/nodes')
    vi.mocked(getNode).mockRejectedValueOnce(new ApiError(status, status === 404 ? 'not_found' : 'internal_error', 'nope'))

    const wrapper = mountPage()
    await flushPromises()

    const empty = wrapper.findComponent(EmptyState)
    expect(empty.exists()).toBe(true)
    expect(empty.props('heading')).toBe(heading)
    expect(empty.props('ctaTo')).toBe('/nodes')
    expect(wrapper.text()).not.toContain(notHeading)
  })
  // A 404 on a refetch replaces a page already shown, though the cache still holds the last node.
  it('replaces a loaded page when a refetch answers 404', async () => {
    const queryClient = makeQueryClient()
    const { getNode } = await import('@/api/nodes')
    vi.mocked(getNode).mockResolvedValue(nodeFixture)
    const wrapper = mountWithQuery(NodeDetailPage, { stubs: globalStubs, queryClient })
    await flushPromises()
    expect(wrapper.text()).toContain('castor')

    vi.mocked(getNode).mockRejectedValueOnce(new ApiError(404, 'not_found', 'gone'))
    await queryClient.invalidateQueries({ queryKey: nodeKeys.all })
    await flushPromises()

    expect(wrapper.findComponent(EmptyState).props('heading')).toBe('Node not found')
    expect(wrapper.findAllComponents(ActionBtn)).toHaveLength(0)
  })
})
