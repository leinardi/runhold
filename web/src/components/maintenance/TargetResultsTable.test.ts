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

import { describe, it, expect } from 'vitest'
import { mount } from '@vue/test-utils'
import TargetResultsTable from './TargetResultsTable.vue'
import { makeTestI18n } from '@/test/i18n'
import type { TargetResult } from '@/api/maintenance'

function mountTable(rows: TargetResult[], serviceNodes?: (serviceId: string) => string[]) {
  return mount(TargetResultsTable, {
    props: { rows, serviceNodes },
    global: { stubs: { NodeChip: true }, plugins: [makeTestI18n()] },
  })
}

describe('TargetResultsTable', () => {
  // QA-188: a Swarm service's line names no node, so its Node cell read "—"; it shows where the
  // service runs when the caller knows.
  it('names the nodes a Swarm service runs on', () => {
    const wrapper = mountTable([
      { targetType: 'service', targetId: 'svc-1', targetName: 'traefik', image: 'traefik:v3', result: 'would_refresh', durationMs: 1 },
    ] as TargetResult[], (serviceId) => (serviceId === 'svc-1' ? ['n1', 'n2'] : []))

    expect(wrapper.findAllComponents({ name: 'NodeChip' }).map((chip) => chip.props('nodeId'))).toEqual(['n1', 'n2'])
  })

  it('falls back to the free-text detail for a non-prune row', () => {
    const wrapper = mountTable([
      { serviceId: 's1', service: 'traefik', node: 'n1', image: 'traefik:v3', result: 'updated', detail: 'updated to new digest', durationMs: 100 },
    ] as TargetResult[])

    expect(wrapper.text()).toContain('updated to new digest')
  })

  it('renders the structured per-category breakdown for a prune row instead of the raw detail string', () => {
    const wrapper = mountTable([
      {
        serviceId: 'n1', service: 'castor', node: 'n1', image: '', result: 'would_prune', durationMs: 100,
        detail: 'stale raw string that should not be shown verbatim',
        prune: {
          containers: { count: 3, spaceReclaimed: 400_000_000 },
          images: { count: 5, spaceReclaimed: 4_700_000_000, protectedSkipped: 2 },
        },
      },
    ] as TargetResult[])

    expect(wrapper.text()).toContain('containers: 3 (400.0 MB); images: 5 (4.7 GB), 2 protected skipped')
    expect(wrapper.text()).not.toContain('stale raw string')
    expect(wrapper.text()).toContain('Would delete')
  })

  it('falls back to the detail string for a prune row with no structured data (e.g. a failed dispatch)', () => {
    const wrapper = mountTable([
      { serviceId: 'n2', service: 'helios', node: 'n2', image: '', result: 'failed', detail: 'agent offline', durationMs: 50 },
    ] as TargetResult[])

    expect(wrapper.text()).toContain('agent offline')
  })

  // viewports.md: this table flips to cards at <= 768px, where the column headers are hidden and
  // each cell renders its own data-label instead. A cell without one reads as a value with nothing
  // to say what it is.
  it('labels every data cell for the mobile card reflow', () => {
    const wrapper = mountTable([
      { serviceId: 'n1', service: 'castor', node: 'n1', image: '', result: 'pruned', durationMs: 10 },
    ] as TargetResult[])

    expect(wrapper.find('table').classes()).toContain('flip')
    expect(wrapper.findAll('tbody td').map((cell) => cell.attributes('data-label')))
      .toEqual(['Target', 'Node', 'Result', 'Detail'])
  })

  // maintenance.md: a per-target results table in monospace — the target and its detail are the
  // record's machine values.
  it('sets the target and its detail in monospace', () => {
    const wrapper = mountTable([
      { serviceId: 's1', service: 'traefik', node: 'n1', image: '', result: 'updated', detail: 'refreshed', durationMs: 10 },
    ] as TargetResult[])

    const [target, , , detail] = wrapper.findAll('tbody td')
    expect(target!.classes()).toContain('mono')
    expect(detail!.classes()).toContain('mono')
  })

  // QA-95: a row with no node (a scan's) says so with a dash, rather than leaving the cell blank.
  it('shows a dash in the Node cell of a row with no node', () => {
    const wrapper = mountTable([
      { serviceId: 's1', service: 'traefik', node: '', image: 'traefik:v3', result: 'skipped', detail: 'pinned', durationMs: 0 },
    ])

    expect(wrapper.get('td[data-label="Node"]').text()).toBe('—')
  })
})
