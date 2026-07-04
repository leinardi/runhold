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

const globalStubs = { TargetResultsTable: true }

const job = { name: 'digest-refresh', type: 'digest_refresh', source: 'file', enabled: true, schedule: '0 4 * * *', nextRun: null, lastRun: null } as unknown as Job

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
