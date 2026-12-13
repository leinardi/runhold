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
import { flushPromises } from '@vue/test-utils'
import RunHistoryTable from './RunHistoryTable.vue'
import { makeRun } from '@/test/fixtures'
import { mountWithQuery } from '@/test/mountQuery'
import { routerLinkStub } from '@/test/stubs'
import type { MaintenanceRun } from '@/api/maintenance'

const getMaintenanceRunMock = vi.fn((id: string) =>
  Promise.resolve(makeRun({ runId: id, targets: [] })),
)

vi.mock('@/api/maintenance', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/api/maintenance')>()),
  getMaintenanceRun: (id: string) => getMaintenanceRunMock(id),
}))

// A finished run, so every row renders a duration.
const endedAt = '2026-01-01T00:01:00Z'

function mountTable(props: { runs: MaintenanceRun[]; focusRunId?: string; pinnedRunId?: string }) {
  return mountWithQuery(RunHistoryTable, { props, stubs: { RouterLink: routerLinkStub } })
}

describe('RunHistoryTable', () => {
  beforeEach(() => {
    vi.clearAllMocks()
  })

  it('the jump link points to /activity scoped to that row\'s runId', async () => {
    const wrapper = mountTable({ runs: [makeRun({ runId: 'r1', endedAt })] })
    await flushPromises()

    const link = wrapper.find('.col-links a')
    expect(link.attributes('href')).toBe('/activity?runId=r1')
    // The quiet 26px jump every audit-linked row carries, not a full-size icon button.
    expect(link.classes()).toContain('act-jump')
    expect(link.find('svg').attributes('width')).toBe('13')
  })

  it('names the links column header', () => {
    const last = mountTable({ runs: [makeRun({ runId: 'r1', endedAt })] }).findAll('thead th').at(-1)!

    expect(last.attributes('aria-label')).toBe('Links')
    expect(last.attributes('aria-hidden')).toBeUndefined()
  })

  // Every row carries a jump, so each one is named for its own run.
  it('names the jump for the run it opens', async () => {
    const tz = process.env.TZ
    process.env.TZ = 'Asia/Tokyo'
    onTestFinished(() => {
      if (tz === undefined) delete process.env.TZ
      else process.env.TZ = tz
    })
    const wrapper = mountTable({ runs: [makeRun({ runId: 'r1', startedAt: '2026-06-03T02:00:00Z', endedAt })] })
    await flushPromises()

    expect(wrapper.get('.col-links a').attributes('aria-label')).toBe('View audit entries for the run at 2026-06-03 11:00')
  })

  it('focusRunId auto-expands the matching row on mount', async () => {
    const wrapper = mountTable({ runs: [makeRun({ runId: 'r1', endedAt }), makeRun({ runId: 'r2', endedAt })], focusRunId: 'r2' })
    await flushPromises()

    const rows = wrapper.findAll('[data-run-id]')
    expect(rows.find(r => r.attributes('data-run-id') === 'r2')?.attributes('aria-expanded')).toBe('true')
    expect(rows.find(r => r.attributes('data-run-id') === 'r1')?.attributes('aria-expanded')).toBe('false')
    expect(getMaintenanceRunMock).toHaveBeenCalledWith('r2')
  })

  // A resumed run links the run it continues; one that resumed nothing shows no link.
  it('links a resumed run to the run it continues', async () => {
    getMaintenanceRunMock.mockImplementation((id: string) =>
      Promise.resolve(makeRun({ runId: id, targets: [], resumedFrom: id === 'child' ? 'root' : undefined })),
    )
    // Back to the shared stand-in for the tests after this one.
    onTestFinished(() => { getMaintenanceRunMock.mockReset() })
    const wrapper = mountTable({
      runs: [
        makeRun({ runId: 'child', endedAt }),
        makeRun({ runId: 'root', endedAt }),
        makeRun({ runId: 'plain', endedAt }),
      ],
      focusRunId: 'child',
    })
    await flushPromises()

    const link = wrapper.get('.rh-resumed')
    expect(link.attributes('href')).toContain('runId=root')
    expect(link.text()).toBe('Resumed from an interrupted run')

    // Followed, it opens the run it continues here, whatever the URL already named.
    await link.trigger('click')
    await flushPromises()
    expect(wrapper.get('[data-run-id="root"]').attributes('aria-expanded')).toBe('true')

    await wrapper.get('[data-run-id="plain"]').trigger('click')
    await flushPromises()
    expect(wrapper.find('.rh-resumed').exists()).toBe(false)
  })

  it('pinnedRunId marks the row as pinned', async () => {
    const wrapper = mountTable({ runs: [makeRun({ runId: 'r1', endedAt })], pinnedRunId: 'r1' })
    await flushPromises()

    expect(wrapper.find('[data-run-id="r1"]').classes()).toContain('rh-pinned')
  })

  it('a row with neither focusRunId nor pinnedRunId is collapsed and unmarked', async () => {
    const wrapper = mountTable({ runs: [makeRun({ runId: 'r1', endedAt })] })
    await flushPromises()

    const row = wrapper.find('[data-run-id="r1"]')
    expect(row.classes()).not.toContain('rh-pinned')
    expect(row.attributes('aria-expanded')).toBe('false')
  })

  // A row is named for what activating it does, and which run it is, so a screen reader hears more
  // than the row's cells read in a line.
  it('names a row for expanding or collapsing the run at its local start', async () => {
    const tz = process.env.TZ
    process.env.TZ = 'Asia/Tokyo'
    onTestFinished(() => {
      if (tz === undefined) delete process.env.TZ
      else process.env.TZ = tz
    })
    const wrapper = mountTable({ runs: [makeRun({ runId: 'r1', startedAt: '2026-06-03T02:00:00Z', endedAt })] })
    await flushPromises()

    const row = wrapper.find('[data-run-id="r1"]')
    expect(row.attributes('aria-label')).toBe('Expand per-target results for the run at 2026-06-03 11:00')

    await row.trigger('click')
    expect(row.attributes('aria-label')).toBe('Collapse per-target results for the run at 2026-06-03 11:00')
  })

  // Run history is the record of runs: an absolute start scans and compares down the column. A run
  // is an instant, so it reads in the viewer's zone like every other time (QA-136).
  it('writes each run\'s start in the viewer\'s timezone', async () => {
    const tz = process.env.TZ
    process.env.TZ = 'Asia/Tokyo'
    onTestFinished(() => {
      if (tz === undefined) delete process.env.TZ
      else process.env.TZ = tz
    })
    const wrapper = mountTable({ runs: [makeRun({ runId: 'r1', startedAt: '2026-06-03T02:00:04Z', endedAt })] })
    await flushPromises()

    const when = wrapper.find('[data-run-id="r1"] time')
    expect(when.text()).toBe('2026-06-03 11:00')
    expect(when.attributes('datetime')).toBe('2026-06-03T02:00:04.000Z')
  })

  // maintenance.md § Run history: When · Trigger · Result · Summary · Duration, the Summary carrying
  // every count the run report has (§10.7), zeros included.
  it('summarizes each run with all of its counts', async () => {
    const wrapper = mountTable({
      runs: [
        makeRun({ runId: 'r1', endedAt, summary: { scanned: 42, updated: 2, skipped: 2, failed: 1 } }),
        makeRun({ runId: 'r2', endedAt }),
      ],
    })
    await flushPromises()

    expect(wrapper.find('[data-run-id="r1"] .rh-sum').text()).toBe('42 checked · 2 refreshed · 2 skipped · 1 failed')
    expect(wrapper.find('[data-run-id="r2"] .rh-sum').text()).toBe('—')
  })

  it('names what a dry run or a prune changed in its own words', async () => {
    const summary = { scanned: 4, updated: 3, skipped: 0, failed: 1 }
    const wrapper = mountTable({
      runs: [
        makeRun({ runId: 'r1', endedAt, dryRun: true, summary }),
        makeRun({ runId: 'r2', endedAt, jobType: 'prune', summary }),
      ],
    })
    await flushPromises()

    expect(wrapper.find('[data-run-id="r1"] .rh-sum').text()).toBe('4 checked · 3 would refresh · 0 skipped · 1 failed')
    expect(wrapper.find('[data-run-id="r2"] .rh-sum').text()).toBe('4 checked · 3 pruned · 0 skipped · 1 failed')
  })

  // viewports.md: the table flips to cards at <= 768px, where the hidden column headers are replaced
  // by each cell's own data-label. The trailing cell holds the row's affordances — a jump link and
  // the expand chevron — and carries none, because there is no column name worth reading beside a
  // button.
  it('labels every data cell for the mobile card reflow', async () => {
    const wrapper = mountTable({ runs: [makeRun({ runId: 'r1', endedAt })] })
    await flushPromises()

    expect(wrapper.find('table').classes()).toContain('flip')

    const labels = wrapper.find('[data-run-id="r1"]').findAll('td')
      .map((cell) => cell.attributes('data-label'))

    expect(labels).toEqual(['When', 'Trigger', 'Result', 'Summary', 'Duration', undefined])
  })
})
