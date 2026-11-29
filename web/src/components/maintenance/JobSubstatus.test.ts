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

import { describe, it, expect, vi, beforeEach, afterEach, onTestFinished } from 'vitest'
import JobSubstatus from './JobSubstatus.vue'
import { makeJob, makeRun } from '@/test/fixtures'
import { mountWithI18n } from '@/test/mount'

const NOW = new Date('2026-06-03T14:00:00Z')

describe('JobSubstatus', () => {
  beforeEach(() => {
    vi.useFakeTimers()
    vi.setSystemTime(NOW)
  })

  afterEach(() => {
    vi.useRealTimers()
  })

  // maintenance.md, Job detail: schedule pill · cadence · next run · last-run outcome.
  // The cadence is the UTC schedule's; the last run is an instant, in the viewer's zone (QA-136).
  it('reads the cadence, the next run and the last run at its absolute time', () => {
    const tz = process.env.TZ
    process.env.TZ = 'Asia/Tokyo'
    onTestFinished(() => {
      if (tz === undefined) delete process.env.TZ
      else process.env.TZ = tz
    })
    const job = makeJob({
      schedule: '0 2 * * *',
      nextRun: '2026-06-04T02:00:00Z',
      lastRun: makeRun({ status: 'failed', startedAt: '2026-06-03T02:00:00Z' }),
    })
    const wrapper = mountWithI18n(JobSubstatus, { props: { job } })

    const parts = wrapper.findAll('.wl-substatus > *').map((el) => el.text())
    expect(parts).toEqual(['Enabled', '·', 'Daily · 02:00', '·', 'next in 12h', '·', 'Failed', 'last run 2026-06-03 11:00'])
    expect(wrapper.find('time').attributes('datetime')).toBe('2026-06-03T02:00:00.000Z')
  })

  it('says the schedule is paused for a disabled job', () => {
    const wrapper = mountWithI18n(JobSubstatus, { props: { job: makeJob({ enabled: false, nextRun: null }) } })

    expect(wrapper.text()).toContain('Disabled')
    expect(wrapper.text()).toContain('schedule paused')
    expect(wrapper.text()).not.toContain('last run')
  })
})
