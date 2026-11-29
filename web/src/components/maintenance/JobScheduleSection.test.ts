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
import JobScheduleSection from './JobScheduleSection.vue'
import { makeJob } from '@/test/fixtures'
import { mountWithI18n } from '@/test/mount'

function kv(wrapper: ReturnType<typeof mountWithI18n>): Record<string, string> {
  const keys = wrapper.findAll('.kv .k')
  const values = wrapper.findAll('.kv .v')
  return Object.fromEntries(keys.map((k, i) => [k.text(), values[i]!.text().replace(/\s+/g, ' ')]))
}

describe('JobScheduleSection', () => {
  // maintenance.md, Schedule: cadence, next run (absolute), overlap, on-failure and config source.
  it('reads the schedule, the failure behaviour and the config key', () => {
    const wrapper = mountWithI18n(JobScheduleSection, {
      props: { job: makeJob({ schedule: '0 2 * * *', nextRun: '2026-06-04T02:00:00Z', notifyOnFailure: true }) },
    })

    expect(kv(wrapper)).toMatchObject({
      'Cadence': '0 2 * * * — Daily · 02:00',
      'Next run': '2026-06-04 02:00 UTC',
      'Overlap': 'Skip if the previous run is still active',
      'On failure': 'Notify and record in Activity',
    })
    // The config key, never the file's path.
    expect(wrapper.get('.source button').text()).toBe('maintenance.digest_refresh')
    expect(wrapper.get('.source .note').text()).toBe('UI editing disabled — this file is the source of truth.')
  })

  // QA-170: on a phone a one-line cut hid the end of every value; each one wraps, as Scope & targets
  // does.
  it('wraps every value rather than cutting it to one line', () => {
    const wrapper = mountWithI18n(JobScheduleSection, { props: { job: makeJob() } })
    const values = wrapper.findAll('.kv .v')

    expect(values.length).toBeGreaterThan(0)
    expect(values.every((value) => value.classes().includes('wrap'))).toBe(true)
  })

  it('records a failure without notifying when the job does not notify', () => {
    const wrapper = mountWithI18n(JobScheduleSection, { props: { job: makeJob({ notifyOnFailure: false }) } })

    expect(kv(wrapper)['On failure']).toBe('Record in Activity')
  })

  it('says a disabled job\'s next run is paused', () => {
    const wrapper = mountWithI18n(JobScheduleSection, { props: { job: makeJob({ enabled: false, nextRun: null }) } })

    expect(kv(wrapper)['Next run']).toBe('paused — job disabled')
  })
})
