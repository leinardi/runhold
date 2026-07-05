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
import DryRunSheet from './DryRunSheet.vue'
import { makeTestI18n } from '@/test/i18n'
import { runJob } from '@/api/mutations'
import type { Job, MaintenanceRun } from '@/api/maintenance'

vi.mock('@/api/mutations', () => ({ runJob: vi.fn() }))
vi.mock('@/api/client', () => ({ errorMessage: (_err: unknown, fallback: string) => fallback }))

const globalStubs = { TargetResultsTable: true, PrunePlanCategories: true }

const job = { name: 'digest-refresh', type: 'digest_refresh', source: 'file', enabled: true, schedule: '0 4 * * *', nextRun: null, lastRun: null } as unknown as Job

const pruneJob = { name: 'prune', type: 'prune', source: 'file', enabled: true, schedule: '30 4 * * 0', nextRun: null, lastRun: null } as unknown as Job

const runReport = {
  runId: 'run-1',
  jobName: 'digest-refresh',
  dryRun: true,
  summary: { scanned: 3, updated: 2, skipped: 1, failed: 0 },
  targets: [],
} as unknown as MaintenanceRun

function mountSheet(open: boolean, currentJob: Job | null) {
  return mount(DryRunSheet, {
    props: { open, job: currentJob },
    global: { stubs: globalStubs, plugins: [makeTestI18n()] },
  })
}

describe('DryRunSheet', () => {
  beforeEach(() => {
    vi.clearAllMocks()
  })

  it('renders nothing when closed', () => {
    const wrapper = mountSheet(false, null)
    expect(wrapper.find('.dryrun-modal').exists()).toBe(false)
  })

  it('requests a dry run and shows a computing state while it is in flight', async () => {
    let resolveRun!: (value: MaintenanceRun) => void
    vi.mocked(runJob).mockReturnValue(new Promise((resolve) => { resolveRun = resolve }))

    const wrapper = mount(DryRunSheet, {
      props: { open: false, job: null },
      global: { stubs: globalStubs, plugins: [makeTestI18n()] },
    })
    await wrapper.setProps({ open: true, job })
    await flushPromises()

    expect(runJob).toHaveBeenCalledWith('digest-refresh', true)
    expect(wrapper.text()).toContain('Computing preview…')

    resolveRun(runReport)
    await flushPromises()
    expect(wrapper.text()).not.toContain('Computing preview…')
  })

  it('shows the blast headline and enables Run now on a successful preview', async () => {
    vi.mocked(runJob).mockResolvedValue(runReport)

    const wrapper = mount(DryRunSheet, {
      props: { open: false, job: null },
      global: { stubs: globalStubs, plugins: [makeTestI18n()] },
    })
    await wrapper.setProps({ open: true, job })
    await flushPromises()

    expect(wrapper.text()).toContain('Would refresh 2 of 3 scanned services')
    expect(wrapper.text()).toContain('Nothing is mutated by a dry run')

    const runNowBtn = wrapper.findAll('button').find((b) => b.text().includes('Run now'))!
    expect(runNowBtn.attributes('disabled')).toBeUndefined()

    await runNowBtn.trigger('click')
    expect(wrapper.emitted('runNow')).toEqual([[job]])
  })

  it('shows an error message and keeps Run now disabled when the preview request fails', async () => {
    vi.mocked(runJob).mockRejectedValue(new Error('boom'))

    const wrapper = mount(DryRunSheet, {
      props: { open: false, job: null },
      global: { stubs: globalStubs, plugins: [makeTestI18n()] },
    })
    await wrapper.setProps({ open: true, job })
    await flushPromises()

    expect(wrapper.text()).toContain('Failed to compute dry-run preview.')
    const runNowBtn = wrapper.findAll('button').find((b) => b.text().includes('Run now'))!
    expect(runNowBtn.attributes('disabled')).toBeDefined()
  })

  it('emits close from both the header dismiss and footer Close button', async () => {
    vi.mocked(runJob).mockResolvedValue(runReport)
    const wrapper = mountSheet(true, job)
    await flushPromises()

    await wrapper.find('.dr-head button.iconact').trigger('click')
    expect(wrapper.emitted('close')).toHaveLength(1)

    const closeBtn = wrapper.findAll('button').find((b) => b.text() === 'Close')!
    await closeBtn.trigger('click')
    expect(wrapper.emitted('close')).toHaveLength(2)
  })

  it('renders the prune-specific blast headline, policy note, and a danger Run now button', async () => {
    const pruneReport = {
      runId: 'run-2',
      jobName: 'prune',
      jobType: 'prune',
      dryRun: true,
      summary: { scanned: 2, updated: 1, skipped: 1, failed: 0 },
      prunePolicy: { until: '168h', containers: true, networks: true, images: true, buildCache: true, allImages: false, volumes: false },
      targets: [
        {
          serviceId: 'n1', service: 'castor', node: 'n1', image: '', result: 'would_prune', durationMs: 100,
          prune: { containers: { count: 3, spaceReclaimed: 400_000_000 }, images: { count: 5, spaceReclaimed: 4_700_000_000 } },
        },
        { serviceId: 'n2', service: 'helios', node: 'n2', image: '', result: 'failed', detail: 'agent offline', durationMs: 50 },
      ],
    } as unknown as MaintenanceRun
    vi.mocked(runJob).mockResolvedValue(pruneReport)

    const wrapper = mount(DryRunSheet, {
      props: { open: false, job: null },
      global: { stubs: globalStubs, plugins: [makeTestI18n()] },
    })
    await wrapper.setProps({ open: true, job: pruneJob })
    await flushPromises()

    expect(wrapper.text()).toContain('Would delete 3 stopped containers, 5 unused images across castor')
    expect(wrapper.text()).toContain('helios skipped: agent offline')
    expect(wrapper.text()).toContain('Policy: only objects unused ≥ 168h · named volumes excluded · dangling images only')
    expect(wrapper.text()).toContain('Running containers, named volumes (unless enabled), and tagged images are never touched.')

    const runNowBtn = wrapper.findAll('button').find((b) => b.text().includes('Run now'))!
    expect(runNowBtn.classes()).toContain('dl-btn-danger-solid')
  })

  it('ignores a stale in-flight response from a job that is no longer showing', async () => {
    let resolveFirst!: (value: MaintenanceRun) => void
    vi.mocked(runJob).mockReturnValueOnce(new Promise((resolve) => { resolveFirst = resolve }))

    const wrapper = mount(DryRunSheet, {
      props: { open: false, job: null },
      global: { stubs: globalStubs, plugins: [makeTestI18n()] },
    })

    // Open for `job`, request left in flight.
    await wrapper.setProps({ open: true, job })
    await flushPromises()

    // Sheet is closed (e.g. user dismissed it) before the first request resolves.
    await wrapper.setProps({ open: false, job: null })
    await flushPromises()

    const secondJob = { ...job, name: 'image-scan' } as Job
    const secondReport = { ...runReport, jobName: 'image-scan', summary: { scanned: 5, updated: 5, skipped: 0, failed: 0 } } as unknown as MaintenanceRun
    vi.mocked(runJob).mockResolvedValueOnce(secondReport)

    // Reopened for a different job — its own request resolves first.
    await wrapper.setProps({ open: true, job: secondJob })
    await flushPromises()

    expect(wrapper.text()).toContain('Would refresh 5 of 5 scanned services')

    // The stale first request now resolves — it must not clobber the second job's report.
    resolveFirst(runReport)
    await flushPromises()

    expect(wrapper.text()).toContain('Would refresh 5 of 5 scanned services')
  })
})
