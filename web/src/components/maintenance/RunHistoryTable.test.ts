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
import { defineComponent, h } from 'vue'
import { mount, flushPromises } from '@vue/test-utils'
import { QueryClient, VueQueryPlugin } from '@tanstack/vue-query'
import RunHistoryTable from './RunHistoryTable.vue'
import { makeTestI18n } from '@/test/i18n'
import type { MaintenanceRun } from '@/api/maintenance'

const getMaintenanceRunMock = vi.fn((id: string) =>
  Promise.resolve({ runId: id, jobName: 'digest-refresh', targets: [] } as unknown as MaintenanceRun),
)

vi.mock('@/api/maintenance', () => ({
  maintenanceKeys: { run: (id: string) => ['maintenance', 'run', id] },
  getMaintenanceRun: (id: string) => getMaintenanceRunMock(id),
}))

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

function run(overrides: Partial<MaintenanceRun> = {}): MaintenanceRun {
  return {
    runId: 'r1',
    jobName: 'digest-refresh',
    jobType: 'digest_refresh',
    trigger: 'manual',
    actor: 'roberto',
    status: 'completed',
    dryRun: false,
    startedAt: '2026-07-04T04:00:00Z',
    endedAt: '2026-07-04T04:01:00Z',
    ...overrides,
  } as unknown as MaintenanceRun
}

function mountTable(props: { runs: MaintenanceRun[]; focusRunId?: string; pinnedRunId?: string }) {
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return mount(RunHistoryTable, {
    props,
    global: {
      stubs: { RouterLink: RouterLinkStub },
      plugins: [makeTestI18n(), [VueQueryPlugin, { queryClient }]],
    },
  })
}

describe('RunHistoryTable', () => {
  beforeEach(() => {
    vi.clearAllMocks()
  })

  it('the jump link points to /activity scoped to that row\'s runId', async () => {
    const wrapper = mountTable({ runs: [run({ runId: 'r1' })] })
    await flushPromises()

    const link = wrapper.find('.col-jump a')
    expect(link.attributes('href')).toBe('/activity?runId=r1')
  })

  it('focusRunId auto-expands the matching row on mount', async () => {
    const wrapper = mountTable({ runs: [run({ runId: 'r1' }), run({ runId: 'r2' })], focusRunId: 'r2' })
    await flushPromises()

    const rows = wrapper.findAll('[data-run-id]')
    expect(rows.find(r => r.attributes('data-run-id') === 'r2')?.attributes('aria-expanded')).toBe('true')
    expect(rows.find(r => r.attributes('data-run-id') === 'r1')?.attributes('aria-expanded')).toBe('false')
    expect(getMaintenanceRunMock).toHaveBeenCalledWith('r2')
  })

  it('pinnedRunId marks the row as pinned', async () => {
    const wrapper = mountTable({ runs: [run({ runId: 'r1' })], pinnedRunId: 'r1' })
    await flushPromises()

    expect(wrapper.find('[data-run-id="r1"]').classes()).toContain('rh-pinned')
  })

  it('a row with neither focusRunId nor pinnedRunId is collapsed and unmarked', async () => {
    const wrapper = mountTable({ runs: [run({ runId: 'r1' })] })
    await flushPromises()

    const row = wrapper.find('[data-run-id="r1"]')
    expect(row.classes()).not.toContain('rh-pinned')
    expect(row.attributes('aria-expanded')).toBe('false')
  })

  // viewports.md: the table flips to cards at <= 768px, where the hidden column headers are replaced
  // by each cell's own data-label. The two trailing cells are the row's affordances — a jump link
  // and the expand chevron — and carry none, because there is no column name worth reading beside a
  // button.
  it('labels every data cell for the mobile card reflow', async () => {
    const wrapper = mountTable({ runs: [run({ runId: 'r1' })] })
    await flushPromises()

    expect(wrapper.find('table').classes()).toContain('flip')

    const labels = wrapper.find('[data-run-id="r1"]').findAll('td')
      .map((cell) => cell.attributes('data-label'))

    expect(labels).toEqual(['When', 'Trigger', 'Result', 'Duration', undefined, undefined])
  })
})
