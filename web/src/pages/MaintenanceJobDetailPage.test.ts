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
import { ref } from 'vue'
import { flushPromises } from '@vue/test-utils'
import MaintenanceJobDetailPage from './MaintenanceJobDetailPage.vue'
import BlockedBtn from '@/components/BlockedBtn.vue'
import ActionBtn from '@/components/detail/ActionBtn.vue'
import ConfirmDialog from '@/components/confirm/ConfirmDialog.vue'
import DryRunSheet from '@/components/maintenance/DryRunSheet.vue'
import Signal from '@/components/detail/Signal.vue'
import Pager from '@/components/Pager.vue'
import EmptyState from '@/components/EmptyState.vue'
import { ApiError } from '@/api/errors'
import { mountWithQuery } from '@/test/mountQuery'
import { baseStubs, routerLinkStub } from '@/test/stubs'
import { makeJob, makeRun } from '@/test/fixtures'
import type { Job, MaintenanceRun } from '@/api/maintenance'

// MaintenanceJobDetailPage's template reads `isAdmin` directly (v-if="!isAdmin"), so the mock
// must be a real Vue ref for <script setup>'s automatic top-level ref unwrapping — see
// MaintJobRow.test.ts for the same constraint.
const sessionMocks = vi.hoisted(() => ({ isAdmin: true }))
const jobRunMocks = await vi.hoisted(async () => {
  const { jobRunHandle } = await import('@/test/mocks')
  return jobRunHandle()
})
const { route: routeMocks, router: routerMocks } = await vi.hoisted(async () => {
  const { routerHandles } = await import('@/test/mocks')
  const handles = routerHandles()
  handles.route.params = { jobName: 'digest-refresh' }
  return handles
})

vi.mock('@/composables/useSession', () => ({
  useSession: () => ({ isAdmin: ref(sessionMocks.isAdmin) }),
}))
vi.mock('@/composables/useJobRun', () => ({
  useJobRun: () => ({ runJobNow: jobRunMocks.runJobNow }),
}))
vi.mock('@/composables/useToast', () => ({
  useToast: () => ({ success: vi.fn(), error: vi.fn() }),
}))
vi.mock('vue-router', () => ({
  useRoute: () => routeMocks,
  useRouter: () => routerMocks,
}))

const digestJob = makeJob({ nextRun: '2026-07-05T04:00:00Z', lastRun: null })

const scanJob = makeJob({ name: 'image-scan', type: 'scan', schedule: '30 8 * * *', nextRun: '2026-07-05T08:30:00Z', lastRun: null })

const pruneJob = makeJob({
  name: 'prune', type: 'prune',
  schedule: '30 4 * * 0', nextRun: '2026-07-06T04:30:00Z', lastRun: null,
  prunePolicy: {
    until: '168h', containers: true, networks: true, images: true, buildCache: true, allImages: false, volumes: false,
  },
})

const failedLastRun = makeRun({ status: 'failed', startedAt: '2026-07-04T04:00:00Z' })

let jobsFixture: Job[] = []
let runsFixture: MaintenanceRun[] = []
let runsTotalFixture = 0
let lastRunFullFixture: MaintenanceRun | null = null
// Keyed lookups for a specific run — used by the ?runId= deep-link tests, where the fetched run
// must differ from job.lastRun and from the history page's own rows.
let runByIdFixture: Record<string, MaintenanceRun> = {}

const listJobsMock = vi.fn(() => Promise.resolve({ items: jobsFixture }))
const listMaintenanceRunsMock = vi.fn((_params?: unknown) => Promise.resolve({ items: runsFixture, total: runsTotalFixture }))
const getMaintenanceRunMock = vi.fn((id?: string) =>
  Promise.resolve(id && runByIdFixture[id] ? runByIdFixture[id] : lastRunFullFixture),
)

// The offline-target signal names each node's last contact, which lives on the agent row.
const agentMocks = vi.hoisted(() => ({
  agents: [
    { agentId: 'agent-1', nodeId: 'node-1', hostname: 'pollux.local', status: 'offline', lastSeenAt: new Date(Date.now() - 360_000).toISOString() },
    { agentId: 'agent-2', nodeId: 'node-2', hostname: 'castor.local', status: 'degraded', lastSeenAt: new Date(Date.now() - 120_000).toISOString() },
  ],
}))
vi.mock('@/api/agents', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/api/agents')>()),
  listAgents: vi.fn().mockImplementation(() => Promise.resolve(agentMocks.agents)),
}))

vi.mock('@/api/maintenance', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/api/maintenance')>()),
  listJobs: () => listJobsMock(),
  listMaintenanceRuns: (params: unknown) => listMaintenanceRunsMock(params),
  getMaintenanceRun: (id: string) => getMaintenanceRunMock(id),
}))

const globalStubs = {
  ...baseStubs,
  DryRunSheet: true,
  DropdownMenu: true,
  DropdownMenuTrigger: true,
  DropdownMenuContent: true,
  DropdownMenuItem: true,
  RouterLink: routerLinkStub,
}

function mountPage() {
  return mountWithQuery(MaintenanceJobDetailPage, { stubs: globalStubs })
}

describe('MaintenanceJobDetailPage', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    sessionMocks.isAdmin = true
    routeMocks.params = { jobName: 'digest-refresh' }
    routeMocks.query = {}
    jobsFixture = [digestJob]
    runsFixture = []
    runsTotalFixture = 0
    lastRunFullFixture = null
    runByIdFixture = {}
  })

  // QA-66: the same empty state the other detail pages show, with a way back. A job the list does
  // not hold is not found; a list that could not be read is a failure, not a missing job.
  it('shows the not-found state when no job matches the route param', async () => {
    routeMocks.params = { jobName: 'does-not-exist' }
    const wrapper = mountPage()
    await flushPromises()

    const empty = wrapper.findComponent(EmptyState)
    expect(empty.props('heading')).toBe('Job not found')
    expect(empty.props('ctaTo')).toBe('/maintenance')
    expect(wrapper.text()).not.toContain("Couldn't load this job")
  })

  it('says the jobs could not be read when the list fails, not that the job is missing', async () => {
    listJobsMock.mockRejectedValueOnce(new ApiError(500, 'internal_error', 'nope'))
    const wrapper = mountPage()
    await flushPromises()

    const empty = wrapper.findComponent(EmptyState)
    expect(empty.props('heading')).toBe("Couldn't load this job")
    expect(wrapper.text()).not.toContain('Job not found')
  })

  it('blocks Run now and Dry run for a viewer with the admin-required reason', async () => {
    sessionMocks.isAdmin = false
    const wrapper = mountPage()
    await flushPromises()

    const reasons = wrapper.findAllComponents(BlockedBtn).map((b) => b.props('reason'))
    expect(reasons.filter((r) => r === 'Admin role required to trigger maintenance jobs')).toHaveLength(2)
  })

  it('blocks Dry run for a scan job regardless of role, with the monitor-only reason', async () => {
    jobsFixture = [scanJob]
    routeMocks.params = { jobName: 'image-scan' }
    const wrapper = mountPage()
    await flushPromises()

    const blocked = wrapper.findAllComponents(BlockedBtn).find((b) => b.props('reason') === 'Monitor-only — every scan run is already non-mutating')
    expect(blocked).toBeDefined()
  })

  it('shows a disabled-job signal when the job is disabled', async () => {
    jobsFixture = [{ ...digestJob, enabled: false }]
    const wrapper = mountPage()
    await flushPromises()

    const signals = wrapper.findAllComponents(Signal)
    expect(signals.some((s) => s.props('variant') === 'info')).toBe(true)
  })

  it('shows a danger signal when the last run failed', async () => {
    jobsFixture = [{ ...digestJob, lastRun: failedLastRun }]
    lastRunFullFixture = { ...failedLastRun, targets: [] }
    const wrapper = mountPage()
    await flushPromises()

    const signals = wrapper.findAllComponents(Signal)
    expect(signals.some((s) => s.props('variant') === 'danger')).toBe(true)
  })

  it('shows no signals for a healthy, enabled job with no prior run', async () => {
    const wrapper = mountPage()
    await flushPromises()

    expect(wrapper.findAllComponents(Signal)).toHaveLength(0)
  })

  it('shows a live targeted-node-unreachable signal naming the hostname, with a View node CTA', async () => {
    jobsFixture = [{
      ...digestJob,
      targetNodes: [{ nodeId: 'node-1', hostname: 'pollux.local', agentState: 'offline' }],
    }]
    const wrapper = mountPage()
    await flushPromises()

    const signal = wrapper.findAllComponents(Signal).find((s) => s.props('variant') === 'warn')
    expect(signal).toBeDefined()
    expect(wrapper.text()).toContain('pollux.local')
    expect(wrapper.text()).toContain('View node')
  })

  // maintenance.md, State signals: each offline node with its last contact, the skip-and-report
  // statement, and View node whatever their number.
  it('names every unreachable target with its last contact and still offers View node', async () => {
    jobsFixture = [{
      ...digestJob,
      targetNodes: [
        { nodeId: 'node-1', hostname: 'pollux.local', agentState: 'offline' },
        { nodeId: 'node-2', hostname: 'castor.local', agentState: 'degraded' },
        { nodeId: 'node-3', hostname: 'rhea.local', agentState: 'online' },
      ],
    }]
    const wrapper = mountPage()
    await flushPromises()

    const signal = wrapper.findAllComponents(Signal).find((s) => s.props('variant') === 'warn')!
    expect(signal.text()).toContain('A targeted node is unreachable.')
    expect(signal.text()).toContain('pollux.local — last contact 6m ago, castor.local — last contact 2m ago.')
    expect(signal.text()).toContain('Offline targets are skipped on the next run and reported in the run result')
    const viewNode = signal.findAllComponents(ActionBtn).find((b) => b.props('label') === 'View node')!
    await viewNode.trigger('click')
    expect(routerMocks.push).toHaveBeenCalledWith('/nodes/node-1')
  })

  it('says the job has nothing to run against when every target is unreachable', async () => {
    jobsFixture = [{
      ...digestJob,
      targetNodes: [{ nodeId: 'node-1', hostname: 'pollux.local', agentState: 'offline' }],
    }]
    const wrapper = mountPage()
    await flushPromises()

    const signal = wrapper.findAllComponents(Signal).find((s) => s.props('variant') === 'warn')!
    expect(signal.text()).toContain('All targeted nodes are unreachable.')
    expect(signal.text()).toContain('nothing to run against until an agent reconnects')
  })

  it('shows no unreachable-target signal when every target is online', async () => {
    jobsFixture = [{
      ...digestJob,
      targetNodes: [{ nodeId: 'node-1', hostname: 'pollux.local', agentState: 'online' }],
    }]
    const wrapper = mountPage()
    await flushPromises()

    expect(wrapper.findAllComponents(Signal)).toHaveLength(0)
  })

  it('blocks Run now and Dry run with an all-offline reason when every target is unreachable', async () => {
    jobsFixture = [{
      ...digestJob,
      targetNodes: [{ nodeId: 'node-1', hostname: 'pollux.local', agentState: 'offline' }],
    }]
    const wrapper = mountPage()
    await flushPromises()

    const reasons = wrapper.findAllComponents(BlockedBtn).map((b) => b.props('reason'))
    expect(reasons.filter((r) => r === 'All targeted nodes are unreachable')).toHaveLength(2)
  })

  it('does not block Run now when only some targets are unreachable', async () => {
    jobsFixture = [{
      ...digestJob,
      targetNodes: [
        { nodeId: 'node-1', hostname: 'pollux.local', agentState: 'online' },
        { nodeId: 'node-2', hostname: 'castor.local', agentState: 'offline' },
      ],
    }]
    const wrapper = mountPage()
    await flushPromises()

    const reasons = wrapper.findAllComponents(BlockedBtn).map((b) => b.props('reason'))
    expect(reasons).not.toContain('All targeted nodes are unreachable')
  })

  it('?confirm=run opens the same non-danger confirmation as the action bar and clears the query param', async () => {
    routeMocks.query = { confirm: 'run' }
    const wrapper = mountPage()
    await flushPromises()

    const dialog = wrapper.findComponent(ConfirmDialog)
    expect(dialog.props('open')).toBe(true)
    expect(dialog.props('kind')).toBe('primary')
    expect(routerMocks.replace).toHaveBeenCalledWith({ query: {} })
  })

  it('?confirm=dryrun opens the DryRunSheet for a non-scan job', async () => {
    routeMocks.query = { confirm: 'dryrun' }
    const wrapper = mountPage()
    await flushPromises()

    expect(wrapper.findComponent(DryRunSheet).props('open')).toBe(true)
  })

  it('?confirm=dryrun is ignored for a scan job — dry run is never auto-opened for a monitor-only job', async () => {
    jobsFixture = [scanJob]
    routeMocks.params = { jobName: 'image-scan' }
    routeMocks.query = { confirm: 'dryrun' }
    const wrapper = mountPage()
    await flushPromises()

    expect(wrapper.findComponent(DryRunSheet).props('open')).toBe(false)
  })

  it('a deep-link confirm is never honored for a viewer, even with the query param set', async () => {
    sessionMocks.isAdmin = false
    routeMocks.query = { confirm: 'run' }
    const wrapper = mountPage()
    await flushPromises()

    expect(wrapper.findComponent(ConfirmDialog).props('open')).toBe(false)
  })

  it('?confirm=run is never honored when every target is unreachable, and never runs the job', async () => {
    jobsFixture = [{
      ...digestJob,
      targetNodes: [{ nodeId: 'node-1', hostname: 'pollux.local', agentState: 'offline' }],
    }]
    routeMocks.query = { confirm: 'run' }
    const wrapper = mountPage()
    await flushPromises()

    expect(wrapper.findComponent(ConfirmDialog).props('open')).toBe(false)
    expect(jobRunMocks.runJobNow).not.toHaveBeenCalled()
  })

  it('?confirm=dryrun is never honored when every target is unreachable', async () => {
    jobsFixture = [{
      ...digestJob,
      targetNodes: [{ nodeId: 'node-1', hostname: 'pollux.local', agentState: 'offline' }],
    }]
    routeMocks.query = { confirm: 'dryrun' }
    const wrapper = mountPage()
    await flushPromises()

    expect(wrapper.findComponent(DryRunSheet).props('open')).toBe(false)
  })

  // QA-95: a scan runs from its Run now with no confirm, but a link never starts one (Palette Safety).
  describe('a scan job', () => {
    beforeEach(() => {
      jobsFixture = [scanJob]
      routeMocks.params = { jobName: 'image-scan' }
    })

    it('runs from Run now with no dialog', async () => {
      const wrapper = mountPage()
      await flushPromises()

      await wrapper.findComponent(ActionBtn).trigger('click')
      await flushPromises()

      expect(wrapper.findComponent(ConfirmDialog).props('open')).toBe(false)
      expect(jobRunMocks.runJobNow).toHaveBeenCalledWith('image-scan', { override: false })
    })

    it.each(['confirm', 'focus'])('?%s=run focuses Run now and sends no request', async (param) => {
      routeMocks.query = { [param]: 'run' }
      const wrapper = mountWithQuery(MaintenanceJobDetailPage, { stubs: globalStubs, attach: true })
      await flushPromises()

      expect(document.activeElement).toBe(wrapper.findComponent(ActionBtn).element)
      expect(document.activeElement?.textContent).toContain('Run now')
      expect(wrapper.findComponent(ConfirmDialog).props('open')).toBe(false)
      expect(jobRunMocks.runJobNow).not.toHaveBeenCalled()
      expect(routerMocks.replace).toHaveBeenCalledWith({ query: {} })
    })

    it.each([
      ['a viewer', () => { sessionMocks.isAdmin = false }],
      // A scan reads registries from the controller, so only a node-targeting job can be all-offline.
      ['an all-offline job', () => {
        routeMocks.params = { jobName: 'digest-refresh' }
        jobsFixture = [{ ...digestJob, targetNodes: [{ nodeId: 'node-1', hostname: 'pollux.local', agentState: 'offline' }] }]
      }],
    ])('?focus=run focuses nothing and runs nothing for %s', async (_label, arrange) => {
      arrange()
      routeMocks.query = { focus: 'run' }
      const wrapper = mountWithQuery(MaintenanceJobDetailPage, { stubs: globalStubs, attach: true })
      await flushPromises()

      expect(wrapper.find('[data-run-now]').exists()).toBe(false)
      expect(document.activeElement).toBe(document.body)
      expect(jobRunMocks.runJobNow).not.toHaveBeenCalled()
    })
  })

  it("a prune's ?confirm=run still opens its danger confirmation", async () => {
    routeMocks.params = { jobName: 'prune' }
    jobsFixture = [pruneJob]
    routeMocks.query = { confirm: 'run' }
    const wrapper = mountPage()
    await flushPromises()

    const dialog = wrapper.findComponent(ConfirmDialog)
    expect(dialog.props('open')).toBe(true)
    expect(dialog.props('kind')).toBe('danger')
    expect(jobRunMocks.runJobNow).not.toHaveBeenCalled()
  })

  it('confirming the Run now dialog triggers runJobNow for this job', async () => {
    const wrapper = mountPage()
    await flushPromises()

    await wrapper.findComponent(ActionBtn).trigger('click')
    const dialog = wrapper.findComponent(ConfirmDialog)
    await dialog.vm.$emit('confirm', false)
    await flushPromises()

    expect(jobRunMocks.runJobNow).toHaveBeenCalledWith('digest-refresh', { override: false })
  })

  it('opens the dangerous-action preflight for a prune job, with the never-touched scope row', async () => {
    routeMocks.params = { jobName: 'prune' }
    jobsFixture = [pruneJob]
    const wrapper = mountPage()
    await flushPromises()

    expect(wrapper.text()).toContain('Never touched')
    expect(wrapper.text()).toContain('until=168h — only objects unused for 168h+ are eligible')
    expect(wrapper.text()).toContain('volumes=false — named volumes are never pruned')
    expect(wrapper.text()).toContain('all_images=false — dangling images only; tagged images are kept')

    await wrapper.findComponent(ActionBtn).trigger('click')
    const dialog = wrapper.findComponent(ConfirmDialog)
    expect(dialog.props('kind')).toBe('danger')
    expect(dialog.props('preflight')).toMatchObject({ willHappen: expect.any(Array) })

    await dialog.vm.$emit('confirm', false)
    await flushPromises()
    expect(jobRunMocks.runJobNow).toHaveBeenCalledWith('prune', { override: false })
  })

  it('exposes the protect-override opt-in for a prune job, admin only, off by default', async () => {
    routeMocks.params = { jobName: 'prune' }
    jobsFixture = [pruneJob]
    const wrapper = mountPage()
    await flushPromises()

    await wrapper.findComponent(ActionBtn).trigger('click')
    const dialog = wrapper.findComponent(ConfirmDialog)
    expect(dialog.props('override')).toMatchObject({ label: 'Override protect label' })

    await dialog.vm.$emit('confirm', true)
    await flushPromises()
    expect(jobRunMocks.runJobNow).toHaveBeenCalledWith('prune', { override: true })
  })

  it('never exposes the protect-override opt-in for a non-prune job', async () => {
    const wrapper = mountPage()
    await flushPromises()

    await wrapper.findComponent(ActionBtn).trigger('click')
    expect(wrapper.findComponent(ConfirmDialog).props('override')).toBeNull()
  })

  it("DryRunSheet's Run now routes through the same confirm dialog, not a direct run", async () => {
    const wrapper = mountPage()
    await flushPromises()

    const sheet = wrapper.findComponent(DryRunSheet)
    await sheet.vm.$emit('run-now', digestJob)
    await flushPromises()

    expect(jobRunMocks.runJobNow).not.toHaveBeenCalled()
    expect(wrapper.findComponent(ConfirmDialog).props('open')).toBe(true)
    expect(sheet.props('open')).toBe(false)
  })

  it('wires the run-history Pager to page forward and back', async () => {
    runsFixture = [makeRun({ runId: 'r1' })]
    runsTotalFixture = 5
    const wrapper = mountPage()
    await flushPromises()

    const pager = wrapper.findComponent(Pager)
    expect(pager.props('hasNext')).toBe(true)
    expect(pager.props('hasPrev')).toBe(false)

    await pager.vm.$emit('next')
    await flushPromises()
    expect(listMaintenanceRunsMock).toHaveBeenCalledWith(
      expect.objectContaining({ jobName: 'digest-refresh', offset: 3 }),
    )
  })

  it('?runId= for a run outside the current history page pins and expands it', async () => {
    routeMocks.query = { runId: 'run-pinned' }
    runsFixture = [makeRun({ runId: 'run-on-page', startedAt: '2026-07-04T04:00:00Z' })]
    runByIdFixture = {
      'run-pinned': makeRun({
        runId: 'run-pinned', jobName: 'digest-refresh', startedAt: '2026-07-01T04:00:00Z', targets: [],
      }),
    }
    const wrapper = mountPage()
    await flushPromises()

    const rows = wrapper.findAll('[data-run-id]')
    expect(rows[0]?.attributes('data-run-id')).toBe('run-pinned')
    expect(rows[0]?.classes()).toContain('rh-pinned')
    expect(rows[0]?.attributes('aria-expanded')).toBe('true')
  })

  it('?runId= for a run already on the current history page is not duplicated or pinned', async () => {
    routeMocks.query = { runId: 'run-on-page' }
    runsFixture = [makeRun({ runId: 'run-on-page', startedAt: '2026-07-04T04:00:00Z' })]
    runByIdFixture = {
      'run-on-page': makeRun({
        runId: 'run-on-page', jobName: 'digest-refresh', startedAt: '2026-07-04T04:00:00Z', targets: [],
      }),
    }
    const wrapper = mountPage()
    await flushPromises()

    const rows = wrapper.findAll('[data-run-id]')
    expect(rows).toHaveLength(1)
    expect(rows[0]?.classes()).not.toContain('rh-pinned')
    expect(rows[0]?.attributes('aria-expanded')).toBe('true')
  })

  it('?runId= for a run belonging to a different job shows an inline not-found note', async () => {
    routeMocks.query = { runId: 'run-other-job' }
    runByIdFixture = {
      'run-other-job': makeRun({
        runId: 'run-other-job', jobName: 'prune', startedAt: '2026-07-01T04:00:00Z', targets: [],
      }),
    }
    const wrapper = mountPage()
    await flushPromises()

    expect(wrapper.text()).toContain('run-other-job')
    expect(wrapper.findAll('[data-run-id="run-other-job"]')).toHaveLength(0)
  })

  it('"View audit entries" scopes to the last run when one exists', async () => {
    jobsFixture = [{ ...digestJob, lastRun: failedLastRun }]
    lastRunFullFixture = { ...failedLastRun, targets: [] }
    const wrapper = mountPage()
    await flushPromises()

    const link = wrapper.findAll('a').find((a) => a.text() === 'View audit entries')!
    expect(link.attributes('href')).toContain('runId=run-1')
  })
})
