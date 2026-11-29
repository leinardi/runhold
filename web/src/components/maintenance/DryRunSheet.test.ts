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
import { flushPromises } from '@vue/test-utils'
import DryRunSheet from './DryRunSheet.vue'
import { Button } from '@/components/ui/button'
import { makeJob } from '@/test/fixtures'
import { mountWithQuery } from '@/test/mountQuery'
import { runJob } from '@/api/mutations'
import type { Job, MaintenanceRun } from '@/api/maintenance'

vi.mock('@/api/mutations', () => ({ runJob: vi.fn() }))
vi.mock('@/api/client', () => ({ errorMessage: (_err: unknown, fallback: string) => fallback }))
vi.mock('@/api/workloads', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/api/workloads')>()),
  listWorkloads: vi.fn().mockResolvedValue({ items: [], total: 0 }),
}))

const globalStubs = { TargetResultsTable: true, PrunePlanCategories: true }

const job = makeJob({ nextRun: null, lastRun: null })

const pruneJob = makeJob({ name: 'prune', type: 'prune', schedule: '30 4 * * 0', nextRun: null, lastRun: null })

const runReport = {
  runId: 'run-1',
  jobName: 'digest-refresh',
  dryRun: true,
  summary: { scanned: 3, updated: 2, skipped: 1, failed: 0 },
  targets: [],
} as unknown as MaintenanceRun

// The sheet portals into the body, so assertions read the document rather than the wrapper.
function mountSheet(open: boolean, currentJob: Job | null) {
  return mountWithQuery(DryRunSheet, {
    props: { open, job: currentJob },
    stubs: globalStubs,
    attach: true,
  })
}

function sheet(): HTMLElement | null {
  return document.querySelector<HTMLElement>('.modal.dryrun')
}

function sheetText(): string {
  return sheet()?.textContent ?? ''
}

function sheetButton(label: string): HTMLButtonElement {
  const found = Array.from(sheet()?.querySelectorAll<HTMLButtonElement>('button') ?? [])
    .find((b) => b.textContent?.includes(label))
  if (!found) throw new Error(`button ${label} not found`)

  return found
}

// Reka moves focus into the content on the tick after it mounts.
async function settle(): Promise<void> {
  await flushPromises()
  await new Promise((resolve) => setTimeout(resolve, 0))
}

describe('DryRunSheet', () => {
  beforeEach(() => {
    vi.clearAllMocks()
  })

  // QA-188: the headline read only "Would refresh 0 of 18 scanned services"; it names why the rest
  // were skipped (maintenance.md, Dry run).
  it('breaks the skipped targets down by reason in the headline', async () => {
    vi.mocked(runJob).mockResolvedValue({
      ...runReport,
      summary: { scanned: 3, updated: 0, skipped: 3, failed: 0 },
      targets: [
        { targetType: 'service', targetId: 's1', image: 'a:1', result: 'skipped', detail: 'skipped: pinned digest', durationMs: 1 },
        { targetType: 'service', targetId: 's2', image: 'b:1', result: 'skipped', detail: 'skipped: pinned digest', durationMs: 1 },
        { targetType: 'service', targetId: 's3', image: 'c:1', result: 'skipped', detail: 'skipped: monitor-only', durationMs: 1 },
      ],
    } as unknown as MaintenanceRun)
    const wrapper = mountSheet(false, null)
    await wrapper.setProps({ open: true, job })
    await settle()

    expect(sheet()?.querySelector('.dr-blast-t')?.textContent)
      .toBe('Would refresh 0 of 3 scanned services · 3 skipped: pinned digest (2), monitor-only')
    wrapper.unmount()
  })

  // QA-188: a Swarm service's line names no node; the sheet hands the table where it runs.
  it('hands the table the nodes each Swarm service runs on', async () => {
    const { listWorkloads } = await import('@/api/workloads')
    vi.mocked(listWorkloads).mockResolvedValue({
      items: [{ id: 'svc-1', type: 'swarm', nodes: ['n1', 'n2'] }],
      total: 1,
    } as never)
    vi.mocked(runJob).mockResolvedValue(runReport)
    const wrapper = mountSheet(false, null)
    await wrapper.setProps({ open: true, job })
    await settle()

    const table = wrapper.findComponent({ name: 'TargetResultsTable' })
    expect(table.props('serviceNodes')('svc-1')).toEqual(['n1', 'n2'])
    wrapper.unmount()
  })

  it('renders nothing when closed', () => {
    mountSheet(false, null)
    expect(sheet()).toBeNull()
  })

  it('requests a dry run and shows a computing state while it is in flight', async () => {
    let resolveRun!: (value: MaintenanceRun) => void
    vi.mocked(runJob).mockReturnValue(new Promise((resolve) => { resolveRun = resolve }))

    const wrapper = mountSheet(false, null)
    await wrapper.setProps({ open: true, job })
    await flushPromises()

    expect(runJob).toHaveBeenCalledWith('digest-refresh', true)
    expect(sheetText()).toContain('Computing preview…')

    resolveRun(runReport)
    await flushPromises()
    expect(sheetText()).not.toContain('Computing preview…')
  })

  it('shows the blast headline and enables Run now on a successful preview', async () => {
    vi.mocked(runJob).mockResolvedValue(runReport)

    const wrapper = mountSheet(false, null)
    await wrapper.setProps({ open: true, job })
    await flushPromises()

    expect(sheetText()).toContain('Would refresh 2 of 3 scanned services')
    expect(sheetText()).toContain('Nothing is mutated by a dry run')

    const runNowBtn = sheetButton('Run now')
    expect(runNowBtn.disabled).toBe(false)

    runNowBtn.click()
    expect(wrapper.emitted('runNow')).toEqual([[job]])
  })

  it('shows an error message and keeps Run now disabled when the preview request fails', async () => {
    vi.mocked(runJob).mockRejectedValue(new Error('boom'))

    const wrapper = mountSheet(false, null)
    await wrapper.setProps({ open: true, job })
    await flushPromises()

    expect(sheetText()).toContain('Failed to compute dry-run preview.')
    const runNowBtn = sheetButton('Run now')
    expect(runNowBtn.disabled).toBe(true)
  })

  it('emits close from both the header dismiss and footer Close button', async () => {
    vi.mocked(runJob).mockResolvedValue(runReport)
    const wrapper = mountSheet(true, job)
    await flushPromises()

    sheet()!.querySelector<HTMLButtonElement>('.dr-head button.iconact')!.click()
    expect(wrapper.emitted('close')).toHaveLength(1)

    const closeBtn = Array.from(sheet()!.querySelectorAll('button')).find((b) => b.textContent?.trim() === 'Close')!
    closeBtn.click()
    expect(wrapper.emitted('close')).toHaveLength(2)
  })

  // A dialog primitive, not a positioned div: focus moves in, Escape leaves, and focus goes back to
  // the control that opened it.
  it('takes focus on open, closes on Escape and hands focus back to its trigger', async () => {
    vi.mocked(runJob).mockResolvedValue(runReport)
    const closes = ref(0)
    const Host = defineComponent({
      setup() {
        const open = ref(false)

        return () => [
          h('button', { id: 'dry-run-trigger', onClick: () => { open.value = true } }, 'Dry run'),
          h(DryRunSheet, { open: open.value, job, onClose: () => { open.value = false; closes.value += 1 } }),
        ]
      },
    })
    mountWithQuery(Host, { stubs: globalStubs, attach: true })

    const trigger = document.getElementById('dry-run-trigger')!
    trigger.focus()
    trigger.click()
    await settle()

    expect(sheet()).not.toBeNull()
    expect(sheet()!.contains(document.activeElement)).toBe(true)

    document.activeElement!.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true }))
    await settle()

    expect(closes.value).toBe(1)
    expect(sheet()).toBeNull()
    expect(document.activeElement).toBe(trigger)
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

    const wrapper = mountSheet(false, null)
    await wrapper.setProps({ open: true, job: pruneJob })
    await flushPromises()

    // The policy is dangling-only, so the images are named for what it deletes.
    expect(sheetText()).toContain('Would delete 3 stopped containers, 5 dangling images across castor')
    expect(sheetText()).toContain('helios skipped: agent offline')
    expect(sheetText()).toContain('Policy: only objects unused ≥ 168h · named volumes excluded · dangling images only')
    expect(sheetText()).toContain('Running containers, named volumes (unless enabled), and tagged images are never touched.')
    // Every dry run, Swarm or Compose, says IaC is untouched, not that Compose files are.
    expect(sheetText()).toContain('IaC will not be affected.')
    expect(sheetText()).not.toContain('Compose files')

    // Through Button, whose scoped .dl-btn rules a raw <button> with the same classes never gets.
    const runNowBtn = wrapper.findAllComponents(Button).find((b) => b.text().includes('Run now'))!
    expect(runNowBtn.props('variant')).toBe('danger-solid')
    expect(runNowBtn.classes()).toContain('dl-btn-danger-solid')
  })

  it('ignores a stale in-flight response from a job that is no longer showing', async () => {
    let resolveFirst!: (value: MaintenanceRun) => void
    vi.mocked(runJob).mockReturnValueOnce(new Promise((resolve) => { resolveFirst = resolve }))

    const wrapper = mountSheet(false, null)

    // Open for `job`, request left in flight.
    await wrapper.setProps({ open: true, job })
    await flushPromises()

    // Sheet is closed (e.g. user dismissed it) before the first request resolves.
    await wrapper.setProps({ open: false, job: null })
    await flushPromises()

    const secondJob = makeJob({ ...job, name: 'image-scan' })
    const secondReport = { ...runReport, jobName: 'image-scan', summary: { scanned: 5, updated: 5, skipped: 0, failed: 0 } } as unknown as MaintenanceRun
    vi.mocked(runJob).mockResolvedValueOnce(secondReport)

    // Reopened for a different job — its own request resolves first.
    await wrapper.setProps({ open: true, job: secondJob })
    await flushPromises()

    expect(sheetText()).toContain('Would refresh 5 of 5 scanned services')

    // The stale first request now resolves — it must not clobber the second job's report.
    resolveFirst(runReport)
    await flushPromises()

    expect(sheetText()).toContain('Would refresh 5 of 5 scanned services')
  })
})
