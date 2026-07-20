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
import { mount, flushPromises } from '@vue/test-utils'
import { QueryClient, VueQueryPlugin } from '@tanstack/vue-query'
import MaintenancePage from './MaintenancePage.vue'
import BlockedBtn from '@/components/BlockedBtn.vue'
import ConfirmDangerDialog from '@/components/ConfirmDangerDialog.vue'
import DryRunSheet from '@/components/maintenance/DryRunSheet.vue'
import MaintJobRow from '@/components/maintenance/MaintJobRow.vue'
import { makeTestI18n } from '@/test/i18n'
import type { Job, MaintenanceRun } from '@/api/maintenance'

const routerPush = vi.fn()
const sessionMocks = vi.hoisted(() => ({ isAdmin: true }))
const jobRunMocks = vi.hoisted(() => ({ runJobNow: vi.fn().mockResolvedValue(undefined) }))

vi.mock('vue-router', () => ({
  useRouter: () => ({ push: routerPush }),
}))

vi.mock('@/composables/useSession', () => ({
  useSession: () => ({ isAdmin: ref(sessionMocks.isAdmin) }),
}))

vi.mock('@/composables/useJobRun', () => ({
  useJobRun: () => ({ runJobNow: jobRunMocks.runJobNow }),
}))

const digestJob = { name: 'digest-refresh', type: 'digest_refresh', source: 'file', enabled: true, schedule: '0 4 * * *', nextRun: null, lastRun: null } as unknown as Job
const scanJob = { name: 'image-scan', type: 'scan', source: 'file', enabled: true, schedule: '30 8 * * *', nextRun: null, lastRun: null } as unknown as Job
const pruneJob = { name: 'prune', type: 'prune', source: 'file', enabled: true, schedule: '30 4 * * 0', nextRun: null, lastRun: null } as unknown as Job

const completedRun = {
  runId: 'run-1',
  jobName: 'digest-refresh',
  jobType: 'digest_refresh',
  status: 'completed',
  trigger: 'schedule',
  actor: 'scheduler',
  dryRun: false,
  startedAt: '2026-07-04T04:00:00Z',
  endedAt: '2026-07-04T04:00:12Z',
  summary: { scanned: 3, updated: 2, skipped: 1, failed: 0 },
} as unknown as MaintenanceRun

let jobsFixture: Job[] = []
let runsFixture: MaintenanceRun[] = []

vi.mock('@/api/maintenance', () => ({
  maintenanceKeys: {
    jobs: () => ['maintenance', 'jobs'],
    runs: (params?: unknown) => ['maintenance', 'runs', params ?? {}],
  },
  listJobs: vi.fn(() => Promise.resolve({ items: jobsFixture })),
  listMaintenanceRuns: vi.fn(() => Promise.resolve({ items: runsFixture, total: runsFixture.length })),
}))

const globalStubs = { DryRunSheet: true, ConfirmDangerDialog: true }

function mountPage() {
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return mount(MaintenancePage, {
    global: {
      stubs: globalStubs,
      plugins: [makeTestI18n(), [VueQueryPlugin, { queryClient }]],
    },
  })
}

describe('MaintenancePage', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    sessionMocks.isAdmin = true
  })

  it('renders the three maintenance group cards in order: digest refresh, scan, prune', async () => {
    jobsFixture = []
    runsFixture = []
    const wrapper = mountPage()
    await flushPromises()

    const headers = wrapper.findAll('.card-h .t').map((h) => h.text())
    expect(headers.slice(0, 3)).toEqual(['Digest refresh jobs', 'Scan jobs', 'Prune jobs'])
  })

  it('renders a configured digest-refresh job as a MaintJobRow and shows the prune empty state', async () => {
    jobsFixture = [digestJob]
    runsFixture = []
    const wrapper = mountPage()
    await flushPromises()

    const rows = wrapper.findAllComponents(MaintJobRow)
    expect(rows).toHaveLength(1)
    expect(rows[0].props('job')).toEqual(digestJob)

    expect(wrapper.text()).toContain('No prune jobs configured.')
  })

  it('renders both digest-refresh and scan jobs in their respective groups', async () => {
    jobsFixture = [digestJob, scanJob]
    runsFixture = []
    const wrapper = mountPage()
    await flushPromises()

    const rows = wrapper.findAllComponents(MaintJobRow)
    expect(rows.map((r) => (r.props('job') as Job).name).sort()).toEqual(['digest-refresh', 'image-scan'])
  })

  it('blocks the New job action with the file-configured reason', async () => {
    jobsFixture = []
    runsFixture = []
    const wrapper = mountPage()
    await flushPromises()

    const newJobBlock = wrapper.findAllComponents(BlockedBtn).find((b) => b.props('reason') === 'Configured by file — UI editing disabled')
    expect(newJobBlock).toBeDefined()
    expect(newJobBlock!.find('button[aria-disabled="true"]').exists()).toBe(true)
  })

  it('shows the empty state when there are no recent runs', async () => {
    jobsFixture = []
    runsFixture = []
    const wrapper = mountPage()
    await flushPromises()

    expect(wrapper.text()).toContain('No maintenance runs yet.')
  })

  it('renders a recent run row and navigates to the owning job on click', async () => {
    jobsFixture = []
    runsFixture = [completedRun]
    const wrapper = mountPage()
    await flushPromises()

    const row = wrapper.find('tr.rowlink')
    expect(row.exists()).toBe(true)
    expect(row.text()).toContain('digest-refresh')
    expect(row.text()).toContain('2 refreshed')
    expect(row.text()).toContain('12s')

    await row.trigger('click')
    expect(routerPush).toHaveBeenCalledWith('/maintenance/digest-refresh')
  })

  // MaintJobRow renders its own (always-open-false) ConfirmDangerDialog per row; the page-level
  // one for the DryRunSheet path is declared last in the template, so it's always the last match.
  function pageDialog(wrapper: ReturnType<typeof mountPage>) {
    const dialogs = wrapper.findAllComponents(ConfirmDangerDialog)
    return dialogs[dialogs.length - 1]!
  }

  it("DryRunSheet's Run now routes through the confirm dialog, not a direct run", async () => {
    jobsFixture = [digestJob]
    runsFixture = []
    const wrapper = mountPage()
    await flushPromises()

    await wrapper.findComponent(DryRunSheet).vm.$emit('run-now', digestJob)
    await flushPromises()

    expect(jobRunMocks.runJobNow).not.toHaveBeenCalled()
    const dialog = pageDialog(wrapper)
    expect(dialog.props('open')).toBe(true)
    expect(dialog.props('title')).toBe('Run digest-refresh now?')
  })

  it('confirming after a sheet-triggered run calls runJobNow for that job', async () => {
    jobsFixture = [digestJob]
    runsFixture = []
    const wrapper = mountPage()
    await flushPromises()

    await wrapper.findComponent(DryRunSheet).vm.$emit('run-now', digestJob)
    await flushPromises()

    await pageDialog(wrapper).vm.$emit('confirm', false)
    await flushPromises()

    expect(jobRunMocks.runJobNow).toHaveBeenCalledWith('digest-refresh', { override: false })
  })

  it('exposes the protect-override opt-in for a sheet-triggered prune run, admin only', async () => {
    jobsFixture = [pruneJob]
    runsFixture = []
    const wrapper = mountPage()
    await flushPromises()

    await wrapper.findComponent(DryRunSheet).vm.$emit('run-now', pruneJob)
    await flushPromises()

    const dialog = pageDialog(wrapper)
    expect(dialog.props('optInLabel')).toBe('Override protect label')
    expect(dialog.props('danger')).toBe(true)

    await dialog.vm.$emit('confirm', true)
    await flushPromises()
    expect(jobRunMocks.runJobNow).toHaveBeenCalledWith('prune', { override: true })
  })

  it('never exposes the protect-override opt-in for a sheet-triggered non-prune run', async () => {
    jobsFixture = [digestJob]
    runsFixture = []
    const wrapper = mountPage()
    await flushPromises()

    await wrapper.findComponent(DryRunSheet).vm.$emit('run-now', digestJob)
    await flushPromises()

    expect(pageDialog(wrapper).props('optInLabel')).toBeUndefined()
  })

  it('cancelling the sheet-triggered confirmation never runs the job', async () => {
    jobsFixture = [digestJob]
    runsFixture = []
    const wrapper = mountPage()
    await flushPromises()

    await wrapper.findComponent(DryRunSheet).vm.$emit('run-now', digestJob)
    await flushPromises()

    await pageDialog(wrapper).vm.$emit('cancel')
    await flushPromises()

    expect(jobRunMocks.runJobNow).not.toHaveBeenCalled()
  })
})
