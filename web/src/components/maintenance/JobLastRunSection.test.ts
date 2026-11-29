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

import { describe, it, expect, onTestFinished } from 'vitest'
import JobLastRunSection from './JobLastRunSection.vue'
import { makeJob, makeRun } from '@/test/fixtures'
import { mountWithI18n } from '@/test/mount'
import { routerLinkStub } from '@/test/stubs'

const run = makeRun({
  runId: 'run-7',
  trigger: 'schedule',
  status: 'failed',
  startedAt: '2026-06-03T02:00:00Z',
  endedAt: '2026-06-03T02:00:47Z',
  summary: { scanned: 42, updated: 2, skipped: 39, failed: 1 },
  targets: [
    { targetName: 'traefik', node: 'n1', image: 'traefik:v3', result: 'updated', durationMs: 1 },
    { targetName: 'internal-api', node: 'n1', image: 'api:2.4', result: 'failed', detail: 'registry auth failed', durationMs: 1 },
  ],
})

function mountSection(props: Record<string, unknown>) {
  return mountWithI18n(JobLastRunSection, { props, stubs: { RouterLink: routerLinkStub, NodeChip: true } })
}

describe('JobLastRunSection', () => {
  // maintenance.md, Last run outcome: outcome, time, trigger and duration in the header; the count
  // line, the per-target table, the unlisted targets and the way to the audit entries.
  it('reads the run\'s header, counts, unlisted targets and audit link', () => {
    const tz = process.env.TZ
    process.env.TZ = 'Asia/Tokyo'
    onTestFinished(() => {
      if (tz === undefined) delete process.env.TZ
      else process.env.TZ = tz
    })
    const wrapper = mountSection({ job: makeJob({ lastRun: run }), run, pending: false })

    expect(wrapper.get('.lr-when').text()).toBe('2026-06-03 11:00 · Scheduled · 0:47')
    const when = wrapper.get('.lr-when time')
    expect(when.attributes('datetime')).toBe('2026-06-03T02:00:00.000Z')
    expect(when.attributes('title')).toBe('Jun 3, 2026, 11:00:00 AM GMT+9')
    expect(wrapper.get('.lr-summary').text()).toBe('42 checked · 2 refreshed · 39 skipped · 1 failed')
    expect(wrapper.get('.tgt-more').text()).toBe('40 more targets · digest current · no change')
    expect(wrapper.get('.lr-note').text()).toBe('Every run writes audit entries with actor, target, and result.')

    const link = wrapper.get('.lr-foot a')
    expect(link.text()).toBe('View audit entries')
    expect(link.attributes('href')).toContain('runId=run-7')
  })

  it('adds no unlisted line when the report lists every target', () => {
    const listed = { ...run, summary: { scanned: 2, updated: 1, skipped: 0, failed: 1 } }
    const wrapper = mountSection({ job: makeJob({ lastRun: listed }), run: listed, pending: false })

    expect(wrapper.find('.tgt-more').exists()).toBe(false)
  })

  it('says the job has not run, rather than loading, when it never ran', () => {
    const wrapper = mountSection({ job: makeJob({ lastRun: null }), run: undefined, pending: true })

    expect(wrapper.text()).toContain('No runs yet')
    expect(wrapper.text()).not.toContain('Loading')
  })
})
