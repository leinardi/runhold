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
import { GitCompare, ScanSearch } from '@lucide/vue'
import MaintJobRow from './MaintJobRow.vue'
import ConfirmDialog from '@/components/confirm/ConfirmDialog.vue'
import BlockedBtn from '@/components/BlockedBtn.vue'
import { Button } from '@/components/ui/button'
import { makeJob, makeRun } from '@/test/fixtures'
import { mountWithI18n } from '@/test/mount'
import type { Job } from '@/api/maintenance'

// MaintJobRow's template reads `isAdmin` directly (v-if="!isAdmin"), so the mock must be a real
// Vue ref for <script setup>'s automatic top-level ref unwrapping to work in the template —
// a plain `{ value }` object renders as truthy regardless of its value.
const sessionMocks = vi.hoisted(() => ({ isAdmin: true }))
const jobRunMocks = await vi.hoisted(async () => {
  const { jobRunHandle } = await import('@/test/mocks')
  return jobRunHandle()
})

vi.mock('@/composables/useSession', () => ({
  useSession: () => ({ isAdmin: ref(sessionMocks.isAdmin) }),
}))
vi.mock('@/composables/useJobRun', () => ({
  useJobRun: () => ({ runJobNow: jobRunMocks.runJobNow }),
}))
vi.mock('vue-router', () => ({
  useRouter: () => ({ push: vi.fn() }),
}))

const globalStubs = { ConfirmDialog: true }

function digestJob(overrides: Partial<Job> = {}): Job {
  return makeJob({ nextRun: null, lastRun: null, ...overrides })
}

function mountRow(job: Job, icon = GitCompare) {
  return mountWithI18n(MaintJobRow, {
    props: { job, icon },
    stubs: globalStubs,
  })
}

describe('MaintJobRow', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    sessionMocks.isAdmin = true
  })

  it('blocks Run now for a viewer with the admin-required reason', () => {
    sessionMocks.isAdmin = false
    const wrapper = mountRow(digestJob())

    const blocked = wrapper.findAllComponents(BlockedBtn)
    const runBlock = blocked.find((b) => b.props('reason') === 'Admin role required')
    expect(runBlock).toBeDefined()
    expect(runBlock!.find('button[aria-disabled="true"]').exists()).toBe(true)
  })

  it('blocks Dry run for the scan job type regardless of role, with the monitor-only reason', () => {
    sessionMocks.isAdmin = true
    const wrapper = mountRow(digestJob({ name: 'image-scan', type: 'scan', schedule: '30 8 * * *' }), ScanSearch)

    const blocked = wrapper.findAllComponents(BlockedBtn)
    const dryRunBlock = blocked.find((b) => b.props('reason') === 'Monitor-only — every scan run is already non-mutating')
    expect(dryRunBlock).toBeDefined()
    // Refused, but still named by its label, so a screen reader hears what is refused.
    expect(dryRunBlock!.get('button[aria-disabled="true"]').text()).toBe('Dry run')
  })

  // Button.vue's .dl-btn rules are scoped: a raw <button> carrying its classes renders unstyled.
  it.each([true, false])('renders Run now through the primary small Button (admin %s)', (isAdmin) => {
    sessionMocks.isAdmin = isAdmin
    const runNow = mountRow(digestJob()).findAllComponents(Button)
      .find(button => button.text().includes('Run now'))

    expect(runNow?.props()).toMatchObject({ size: 'sm' })
    expect(runNow?.classes()).toEqual(expect.arrayContaining(['dl-btn', 'dl-btn-primary', 'dl-btn-sm']))
    // A small button keeps its icon's own size, which is the kit's 13px.
    expect(runNow?.get('svg').attributes('width')).toBe('13')
  })

  it('renders Dry run as a labelled secondary small Button', () => {
    const dryRun = mountRow(digestJob()).findAllComponents(Button)
      .find((button) => button.text() === 'Dry run')

    expect(dryRun?.props()).toMatchObject({ variant: 'secondary', size: 'sm' })
    expect(dryRun?.get('svg').attributes('width')).toBe('13')
  })

  it('emits dryRun with the job when an admin clicks Dry run on a non-scan job', async () => {
    const job = digestJob()
    const wrapper = mountRow(job)

    await wrapper.findAll('button').find((button) => button.text() === 'Dry run')!.trigger('click')

    expect(wrapper.emitted('dryRun')).toEqual([[job]])
  })

  it('opens a non-danger confirmation before running, then calls runJobNow and shows a done state', async () => {
    vi.useFakeTimers()
    const job = digestJob()
    const wrapper = mountRow(job)

    await wrapper.find('button.dl-btn-primary').trigger('click')

    const dialog = wrapper.findComponent(ConfirmDialog)
    expect(dialog.props('open')).toBe(true)
    expect(dialog.props('kind')).toBe('primary')
    expect(dialog.props('preflight')).toBeNull()
    expect(dialog.props('note')).toBe('Pinned and monitor-only workloads are skipped.')

    await dialog.vm.$emit('confirm', false)
    await flushPromises()

    expect(jobRunMocks.runJobNow).toHaveBeenCalledWith('digest-refresh', { override: false })
    expect(wrapper.text()).toContain('Done')

    await vi.advanceTimersByTimeAsync(3000)
    expect(wrapper.text()).not.toContain('Done')

    vi.useRealTimers()
  })

  // QA-95: a scan reads registries and changes nothing, so Run now starts it on the click.
  it('runs a scan on the click, with no confirmation', async () => {
    const wrapper = mountRow(digestJob({ name: 'image-scan', type: 'scan', schedule: '30 8 * * *' }), ScanSearch)

    await wrapper.find('button.dl-btn-primary').trigger('click')
    await flushPromises()

    expect(jobRunMocks.runJobNow).toHaveBeenCalledWith('image-scan', { override: false })
    expect(wrapper.findComponent(ConfirmDialog).exists() && wrapper.findComponent(ConfirmDialog).props('open')).toBe(false)
  })

  it('cancelling the confirmation never runs the job', async () => {
    const job = digestJob()
    const wrapper = mountRow(job)

    await wrapper.find('button.dl-btn-primary').trigger('click')
    const dialog = wrapper.findComponent(ConfirmDialog)

    await dialog.vm.$emit('cancel')

    expect(dialog.props('open')).toBe(false)
    expect(jobRunMocks.runJobNow).not.toHaveBeenCalled()
  })

  it('opens the dangerous-action preflight for a prune job, with what-will-happen bullets', async () => {
    const job = digestJob({ name: 'prune', type: 'prune', schedule: '30 4 * * 0' })
    const wrapper = mountRow(job)

    await wrapper.find('button.dl-btn-primary').trigger('click')

    const dialog = wrapper.findComponent(ConfirmDialog)
    expect(dialog.props('kind')).toBe('danger')
    expect(dialog.props('preflight')).toEqual({
      willHappen: [
        "Deletes unused runtime objects on the targeted nodes, per this job's policy — permanent for what's listed",
        'Running containers, named volumes (unless enabled), and tagged images are never touched',
        'Audit entry recorded with per-node results',
      ],
    })
    // The opt-in sits under a No verdict: nothing blocks the prune itself.
    expect(dialog.props('protectBlock')).toBeFalsy()
    expect(dialog.props('blocked')).toBeFalsy()

    await dialog.vm.$emit('confirm', false)
    await flushPromises()
    expect(jobRunMocks.runJobNow).toHaveBeenCalledWith('prune', { override: false })
  })

  it('exposes the protect-override opt-in for a prune job, off by default, admin only', async () => {
    const job = digestJob({ name: 'prune', type: 'prune', schedule: '30 4 * * 0' })
    const wrapper = mountRow(job)

    await wrapper.find('button.dl-btn-primary').trigger('click')
    const dialog = wrapper.findComponent(ConfirmDialog)

    expect(dialog.props('override')).toMatchObject({ label: 'Override protect label' })
    expect((dialog.props('override') as { detail?: string }).detail).toBeTruthy()

    await dialog.vm.$emit('confirm', true)
    await flushPromises()
    expect(jobRunMocks.runJobNow).toHaveBeenCalledWith('prune', { override: true })
  })

  it('never exposes the protect-override opt-in for a non-prune job', async () => {
    const job = digestJob()
    const wrapper = mountRow(job)

    await wrapper.find('button.dl-btn-primary').trigger('click')
    const dialog = wrapper.findComponent(ConfirmDialog)

    expect(dialog.props('override')).toBeNull()
  })

  it('never exposes the protect-override opt-in to a non-admin, even for a prune job', async () => {
    sessionMocks.isAdmin = false
    const job = digestJob({ name: 'prune', type: 'prune', schedule: '30 4 * * 0' })
    const wrapper = mountRow(job)

    // Non-admins never see the primary Run now button (BlockedBtn stands in), so the dialog
    // never opens — this asserts the row renders no live path to the opt-in at all.
    expect(wrapper.find('button[aria-disabled="true"]').exists()).toBe(true)
    expect(wrapper.findComponent(ConfirmDialog).props('override')).toBeNull()
  })

  it('shows an amber offline pill naming unreachable target hostnames when some, not all, targets are down', () => {
    const job = digestJob({
      targetNodes: [
        { nodeId: 'node-1', hostname: 'castor.local', agentState: 'online' },
        { nodeId: 'node-2', hostname: 'pollux.local', agentState: 'offline' },
      ],
    })
    const wrapper = mountRow(job)

    const pill = wrapper.find('.pill.warn')
    expect(pill.exists()).toBe(true)
    expect(pill.text()).toBe('1 target offline')
    expect(pill.attributes('title')).toContain('pollux.local')

    // Not all offline — Run now/Dry run must still work.
    expect(wrapper.find('button.dl-btn-primary[aria-disabled]').exists()).toBe(false)
  })

  // ui/maintenance.md: the marker reads "N targets offline", and a degraded agent — one whose Docker
  // daemon is unreachable — cannot run a target either.
  it('counts every target that cannot run, in the spec\'s words', () => {
    const job = digestJob({
      targetNodes: [
        { nodeId: 'node-1', hostname: 'rhea', agentState: 'degraded' },
        { nodeId: 'node-2', hostname: 'helios', agentState: 'offline' },
        { nodeId: 'node-3', hostname: 'castor', agentState: 'online' },
      ],
    })

    expect(mountRow(job).find('.pill.warn').text()).toBe('2 targets offline')
  })

  // ui/maintenance.md, the job row: name + schedule sub-line, a last-run line with the outcome, the
  // run's timestamp and its one-line detail, and a next-run label.
  it('states the schedule as its cron and what the cron means', () => {
    const wrapper = mountRow(digestJob({ schedule: '0 2 * * *' }))

    expect(wrapper.find('.sc').text()).toBe('0 2 * * * · Daily · 02:00')
    expect(wrapper.find('.sc .mono').text()).toBe('0 2 * * * ·')
  })

  // QA-205: the cron's time is the schedule's zone's, while run times are the viewer's, so it is
  // marked with the zone the job names.
  it('marks the schedule\'s time with the zone it fires in', () => {
    const wrapper = mountRow(digestJob({ schedule: '30 8 * * *', timezone: 'Europe/Berlin' }))

    expect(wrapper.find('.sc').text()).toBe('30 8 * * * · Daily · 08:30 Europe/Berlin')
  })

  it('dates the last run in the viewer\'s timezone beside its outcome and counts', () => {
    const tz = process.env.TZ
    process.env.TZ = 'Asia/Tokyo'
    onTestFinished(() => {
      if (tz === undefined) delete process.env.TZ
      else process.env.TZ = tz
    })
    const wrapper = mountRow(digestJob({
      lastRun: makeRun({
        status: 'failed',
        startedAt: '2026-06-03T02:00:04Z',
        summary: { scanned: 42, updated: 2, skipped: 39, failed: 1 },
      }),
    }))

    expect(wrapper.find('.res').text().replace(/\s+/g, ' ')).toBe('Failed last run 2026-06-03 11:00 · 2 refreshed · 1 failed')
  })

  it('reads the next run as how far ahead it is', () => {
    vi.useFakeTimers({ now: new Date('2026-06-03T14:05:00Z'), toFake: ['Date'] })
    try {
      const wrapper = mountRow(digestJob({ nextRun: '2026-06-04T02:00:00Z' }))

      expect(wrapper.find('.next').text()).toBe('next in 12h')
    } finally {
      vi.useRealTimers()
    }
  })

  it('renders no offline pill when every target is reachable', () => {
    const job = digestJob({
      targetNodes: [{ nodeId: 'node-1', hostname: 'castor.local', agentState: 'online' }],
    })
    const wrapper = mountRow(job)

    expect(wrapper.find('.pill.warn').exists()).toBe(false)
  })

  it('blocks Run now and Dry run with an all-offline reason when every target is unreachable', () => {
    const job = digestJob({
      targetNodes: [{ nodeId: 'node-1', hostname: 'castor.local', agentState: 'offline' }],
    })
    const wrapper = mountRow(job)

    const blocked = wrapper.findAllComponents(BlockedBtn)
    const reasons = blocked.map((b) => b.props('reason'))
    expect(reasons.filter((r) => r === 'All targeted nodes are unreachable')).toHaveLength(2)
  })

  // The row's actions sit at its right edge: a tip centred on them would hang past the page and,
  // hidden or not, widen it sideways (QA-39).
  it('opens both refusal tips leftward from the right edge', () => {
    const job = digestJob({
      targetNodes: [{ nodeId: 'node-1', hostname: 'castor.local', agentState: 'offline' }],
    })
    const blocked = mountRow(job).findAllComponents(BlockedBtn)

    expect(blocked).toHaveLength(2)
    for (const btn of blocked) {
      expect(btn.props('tipEnd')).toBe(true)
      expect(btn.get('.has-tip').classes()).toContain('tip-end')
    }
  })
})
