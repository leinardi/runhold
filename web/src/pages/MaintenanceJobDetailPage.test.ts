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
import { defineComponent, h, ref } from 'vue'
import { mount, flushPromises } from '@vue/test-utils'
import { QueryClient, VueQueryPlugin } from '@tanstack/vue-query'
import MaintenanceJobDetailPage from './MaintenanceJobDetailPage.vue'
import BlockedBtn from '@/components/BlockedBtn.vue'
import ActionBtn from '@/components/detail/ActionBtn.vue'
import ConfirmDangerDialog from '@/components/ConfirmDangerDialog.vue'
import DryRunSheet from '@/components/maintenance/DryRunSheet.vue'
import Signal from '@/components/detail/Signal.vue'
import Pager from '@/components/Pager.vue'
import { makeTestI18n } from '@/test/i18n'
import type { Job, MaintenanceRun } from '@/api/maintenance'

// MaintenanceJobDetailPage's template reads `isAdmin` directly (v-if="!isAdmin"), so the mock
// must be a real Vue ref for <script setup>'s automatic top-level ref unwrapping — see
// MaintJobRow.test.ts for the same constraint.
const sessionMocks = vi.hoisted(() => ({ isAdmin: true }))
const jobRunMocks = vi.hoisted(() => ({ runJobNow: vi.fn().mockResolvedValue(undefined) }))
const routeMocks = vi.hoisted(() => ({
  params: { jobName: 'digest-refresh' } as Record<string, string>,
  query: {} as Record<string, unknown>,
}))
const routerMocks = vi.hoisted(() => ({ push: vi.fn(), replace: vi.fn() }))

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

const digestJob = {
  name: 'digest-refresh', type: 'digest_refresh', source: 'file', enabled: true,
  schedule: '0 4 * * *', nextRun: '2026-07-05T04:00:00Z', lastRun: null,
} as unknown as Job

const scanJob = {
  name: 'image-scan', type: 'scan', source: 'file', enabled: true,
  schedule: '30 8 * * *', nextRun: '2026-07-05T08:30:00Z', lastRun: null,
} as unknown as Job

const pruneJob = {
  name: 'prune', type: 'prune', source: 'file', enabled: true,
  schedule: '30 4 * * 0', nextRun: '2026-07-06T04:30:00Z', lastRun: null,
  prunePolicy: {
    until: '168h', containers: true, networks: true, images: true, buildCache: true, allImages: false, volumes: false,
  },
} as unknown as Job

const failedLastRun = {
  runId: 'run-1', status: 'failed' as const, startedAt: '2026-07-04T04:00:00Z',
} as unknown as NonNullable<Job['lastRun']>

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

vi.mock('@/api/maintenance', () => ({
  maintenanceKeys: {
    jobs: () => ['maintenance', 'jobs'],
    run: (id: string) => ['maintenance', 'run', id],
    runs: (params?: unknown) => ['maintenance', 'runs', params ?? {}],
  },
  listJobs: () => listJobsMock(),
  listMaintenanceRuns: (params: unknown) => listMaintenanceRunsMock(params),
  getMaintenanceRun: (id: string) => getMaintenanceRunMock(id),
}))

// A real RouterLink isn't installed in this test (vue-router is mocked wholesale for
// useRoute/useRouter), so router-link tags resolve to nothing without a stub — this renders
// `to` as an inspectable href for the "View audit entries" scoping test.
function toHref(to: string | { path: string; query?: Record<string, string> }): string {
  if (typeof to === 'string') return to
  const qs = Object.entries(to.query ?? {}).map(([k, v]) => `${k}=${v}`).join('&')
  return qs ? `${to.path}?${qs}` : to.path
}

const RouterLinkStub = defineComponent({
  props: { to: { type: [String, Object], required: true } },
  setup(props, { slots }) {
    return () => h('a', { href: toHref(props.to as never) }, slots.default?.())
  },
})

const globalStubs = {
  ConfirmDangerDialog: true,
  DryRunSheet: true,
  DropdownMenu: true,
  DropdownMenuTrigger: true,
  DropdownMenuContent: true,
  DropdownMenuItem: true,
  RouterLink: RouterLinkStub,
}

function mountPage() {
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return mount(MaintenanceJobDetailPage, {
    global: {
      stubs: globalStubs,
      plugins: [makeTestI18n(), [VueQueryPlugin, { queryClient }]],
    },
  })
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

  it('shows the not-found state when no job matches the route param', async () => {
    routeMocks.params = { jobName: 'does-not-exist' }
    const wrapper = mountPage()
    await flushPromises()

    expect(wrapper.text()).toContain('Job not found.')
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
    lastRunFullFixture = { ...failedLastRun, targets: [] } as unknown as MaintenanceRun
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

  it('omits the View node CTA when more than one target is unreachable', async () => {
    jobsFixture = [{
      ...digestJob,
      targetNodes: [
        { nodeId: 'node-1', hostname: 'pollux.local', agentState: 'offline' },
        { nodeId: 'node-2', hostname: 'castor.local', agentState: 'degraded' },
      ],
    }]
    const wrapper = mountPage()
    await flushPromises()

    expect(wrapper.text()).toContain('pollux.local')
    expect(wrapper.text()).toContain('castor.local')
    expect(wrapper.text()).not.toContain('View node')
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

    const dialog = wrapper.findComponent(ConfirmDangerDialog)
    expect(dialog.props('open')).toBe(true)
    expect(dialog.props('danger')).toBe(false)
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

    expect(wrapper.findComponent(ConfirmDangerDialog).props('open')).toBe(false)
  })

  it('?confirm=run is never honored when every target is unreachable, and never runs the job', async () => {
    jobsFixture = [{
      ...digestJob,
      targetNodes: [{ nodeId: 'node-1', hostname: 'pollux.local', agentState: 'offline' }],
    }]
    routeMocks.query = { confirm: 'run' }
    const wrapper = mountPage()
    await flushPromises()

    expect(wrapper.findComponent(ConfirmDangerDialog).props('open')).toBe(false)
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

  it('confirming the Run now dialog triggers runJobNow for this job', async () => {
    const wrapper = mountPage()
    await flushPromises()

    await wrapper.findComponent(ActionBtn).trigger('click')
    const dialog = wrapper.findComponent(ConfirmDangerDialog)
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
    const dialog = wrapper.findComponent(ConfirmDangerDialog)
    expect(dialog.props('danger')).toBe(true)
    expect(dialog.props('whatWillHappen')).not.toBeNull()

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
    const dialog = wrapper.findComponent(ConfirmDangerDialog)
    expect(dialog.props('optInLabel')).toBe('Override protect label')

    await dialog.vm.$emit('confirm', true)
    await flushPromises()
    expect(jobRunMocks.runJobNow).toHaveBeenCalledWith('prune', { override: true })
  })

  it('never exposes the protect-override opt-in for a non-prune job', async () => {
    const wrapper = mountPage()
    await flushPromises()

    await wrapper.findComponent(ActionBtn).trigger('click')
    expect(wrapper.findComponent(ConfirmDangerDialog).props('optInLabel')).toBeUndefined()
  })

  it("DryRunSheet's Run now routes through the same confirm dialog, not a direct run", async () => {
    const wrapper = mountPage()
    await flushPromises()

    const sheet = wrapper.findComponent(DryRunSheet)
    await sheet.vm.$emit('run-now', digestJob)
    await flushPromises()

    expect(jobRunMocks.runJobNow).not.toHaveBeenCalled()
    expect(wrapper.findComponent(ConfirmDangerDialog).props('open')).toBe(true)
    expect(sheet.props('open')).toBe(false)
  })

  it('wires the run-history Pager to page forward and back', async () => {
    runsFixture = [{ runId: 'r1' } as unknown as MaintenanceRun]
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
    runsFixture = [{ runId: 'run-on-page', startedAt: '2026-07-04T04:00:00Z' } as unknown as MaintenanceRun]
    runByIdFixture = {
      'run-pinned': {
        runId: 'run-pinned', jobName: 'digest-refresh', startedAt: '2026-07-01T04:00:00Z', targets: [],
      } as unknown as MaintenanceRun,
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
    runsFixture = [{ runId: 'run-on-page', startedAt: '2026-07-04T04:00:00Z' } as unknown as MaintenanceRun]
    runByIdFixture = {
      'run-on-page': {
        runId: 'run-on-page', jobName: 'digest-refresh', startedAt: '2026-07-04T04:00:00Z', targets: [],
      } as unknown as MaintenanceRun,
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
      'run-other-job': {
        runId: 'run-other-job', jobName: 'prune', startedAt: '2026-07-01T04:00:00Z', targets: [],
      } as unknown as MaintenanceRun,
    }
    const wrapper = mountPage()
    await flushPromises()

    expect(wrapper.text()).toContain('run-other-job')
    expect(wrapper.findAll('[data-run-id="run-other-job"]')).toHaveLength(0)
  })

  it('"View audit entries" scopes to the last run when one exists', async () => {
    jobsFixture = [{ ...digestJob, lastRun: failedLastRun }]
    lastRunFullFixture = { ...failedLastRun, targets: [] } as unknown as MaintenanceRun
    const wrapper = mountPage()
    await flushPromises()

    const link = wrapper.find('.view-audit-link')
    expect(link.attributes('href')).toContain('runId=run-1')
  })
})
