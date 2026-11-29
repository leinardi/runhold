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

import { describe, it, expect, vi, beforeEach, onTestFinished } from 'vitest'
import { ref } from 'vue'
import { flushPromises } from '@vue/test-utils'
import MaintenancePage from './MaintenancePage.vue'
import ActionBtn from '@/components/detail/ActionBtn.vue'
import ConfirmDialog from '@/components/confirm/ConfirmDialog.vue'
import DryRunSheet from '@/components/maintenance/DryRunSheet.vue'
import MaintJobRow from '@/components/maintenance/MaintJobRow.vue'
import { makeJob, makeRun } from '@/test/fixtures'
import { mountWithQuery } from '@/test/mountQuery'
import type { Job, MaintenanceRun } from '@/api/maintenance'

const routerPush = vi.fn()
const sessionMocks = vi.hoisted(() => ({ isAdmin: true }))
const jobRunMocks = await vi.hoisted(async () => {
  const { jobRunHandle } = await import('@/test/mocks')
  return jobRunHandle()
})

vi.mock('vue-router', () => ({
  useRouter: () => ({ push: routerPush }),
}))

vi.mock('@/composables/useSession', () => ({
  useSession: () => ({ isAdmin: ref(sessionMocks.isAdmin) }),
}))

vi.mock('@/composables/useJobRun', () => ({
  useJobRun: () => ({ runJobNow: jobRunMocks.runJobNow }),
}))

const digestJob = makeJob({ nextRun: null, lastRun: null })
const scanJob = makeJob({ name: 'image-scan', type: 'scan', schedule: '30 8 * * *', nextRun: null, lastRun: null })
const pruneJob = makeJob({ name: 'prune', type: 'prune', schedule: '30 4 * * 0', nextRun: null, lastRun: null })

const completedRun = makeRun({
  trigger: 'schedule',
  actor: 'scheduler',
  startedAt: '2026-07-04T04:00:00Z',
  endedAt: '2026-07-04T04:00:12Z',
  summary: { scanned: 3, updated: 2, skipped: 1, failed: 0 },
})

let jobsFixture: Job[] = []
let runsFixture: MaintenanceRun[] = []

vi.mock('@/api/maintenance', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/api/maintenance')>()),
  listJobs: vi.fn(() => Promise.resolve({ items: jobsFixture })),
  listMaintenanceRuns: vi.fn(() => Promise.resolve({ items: runsFixture, total: runsFixture.length })),
}))

function mountPage() {
  return mountWithQuery(MaintenancePage, { stubs: { DryRunSheet: true, ConfirmDialog: true } })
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
    expect(headers.slice(0, 3)).toEqual(['Image digest refresh jobs', 'Image scan / monitor-only jobs', 'Prune jobs'])
    // maintenance.md: the count sits in a group's header only when it has jobs to count.
    expect(wrapper.findAll('.card-h__count')).toHaveLength(0)
  })

  it('counts each group\'s jobs in its header', async () => {
    jobsFixture = [digestJob]
    runsFixture = []
    const wrapper = mountPage()
    await flushPromises()

    const counts = wrapper.findAll('.card-h').slice(0, 3).map((h) => h.find('.card-h__count'))
    expect(counts.map((c) => (c.exists() ? c.text() : null))).toEqual(['1', null, null])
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

    // The action is offered and refused, not hidden: the page says what it would do and why it
    // cannot, which is how an operator learns the jobs are file-configured.
    const newJob = wrapper.findAllComponents(ActionBtn).find((btn) => btn.props('label') === 'New job')
    expect(newJob).toBeDefined()
    expect(newJob!.props('reason')).toBe('Configured by file — UI editing disabled')
    expect(newJob!.find('button[aria-disabled="true"]').exists()).toBe(true)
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
    expect(row.attributes('aria-label')).toBe('Open job digest-refresh')
    expect(row.text()).toContain('digest-refresh')
    expect(row.text()).toContain('2 refreshed')
    expect(row.text()).toContain('0:12')
    // The short run outcome every maintenance surface reads: OK / Partial / Skipped / Failed.
    expect(row.get('td[data-label="Result"]').text()).toBe('OK')

    await row.trigger('click')
    expect(routerPush).toHaveBeenCalledWith('/maintenance/digest-refresh')
  })

  // Recent runs is a record: its times compare down the column as stamps, in the viewer's zone
  // (QA-136).
  it('dates a recent run by its local start to the minute, in a <time>', async () => {
    const tz = process.env.TZ
    process.env.TZ = 'Asia/Tokyo'
    onTestFinished(() => {
      if (tz === undefined) delete process.env.TZ
      else process.env.TZ = tz
    })
    jobsFixture = []
    runsFixture = [completedRun]
    const wrapper = mountPage()
    await flushPromises()

    const when = wrapper.get('tr.rowlink time')
    expect(when.text()).toBe('2026-07-04 13:00')
    expect(when.attributes('datetime')).toBe('2026-07-04T04:00:00.000Z')
  })

  // A run row's jump to its audit entries is the quiet 26px act-jump, in a links column that sizes
  // itself rather than one pinned narrower than its button.
  it('jumps from a recent run to Activity through the quiet act-jump', async () => {
    jobsFixture = []
    runsFixture = [completedRun]
    const wrapper = mountPage()
    await flushPromises()

    const jump = wrapper.get('tr.rowlink .act-jump')
    expect(jump.find('svg').attributes('width')).toBe('13')
    expect(jump.element.closest('td')!.classList.contains('col-jump')).toBe(false)
    expect(jump.attributes('aria-label')).toBe(`View audit entries for this run of ${completedRun.jobName}`)
  })

  // The links column has a header a screen reader can announce, though it shows no text.
  it('names the links column header', async () => {
    jobsFixture = []
    runsFixture = [completedRun]
    const wrapper = mountPage()
    await flushPromises()

    const last = wrapper.findAll('thead th').at(-1)!
    expect(last.attributes('aria-label')).toBe('Links')
    expect(last.attributes('aria-hidden')).toBeUndefined()
  })

  // MaintJobRow renders its own (always-open-false) ConfirmDialog per row; the page-level
  // one for the DryRunSheet path is declared last in the template, so it's always the last match.
  function pageDialog(wrapper: ReturnType<typeof mountPage>) {
    const dialogs = wrapper.findAllComponents(ConfirmDialog)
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

  // QA-95: a scan changes nothing, so a Run now that reaches the page for one starts it on the
  // click, with no confirmation; a refresh still confirms (the test above).
  it('runs a scan the sheet hands over with no confirmation', async () => {
    jobsFixture = [scanJob]
    runsFixture = []
    const wrapper = mountPage()
    await flushPromises()

    await wrapper.findComponent(DryRunSheet).vm.$emit('run-now', scanJob)
    await flushPromises()

    expect(jobRunMocks.runJobNow).toHaveBeenCalledWith('image-scan', { override: false })
    expect(wrapper.findAllComponents(ConfirmDialog).some((d) => d.props('open'))).toBe(false)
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
    expect(dialog.props('override')).toMatchObject({ label: 'Override protect label' })
    expect(dialog.props('kind')).toBe('danger')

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

    expect(pageDialog(wrapper).props('override')).toBeNull()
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
