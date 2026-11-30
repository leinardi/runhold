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

import { afterEach, beforeEach, describe, expect, it } from 'vitest'
import ContainerTimingSection from './ContainerTimingSection.vue'
import { mountWithI18n } from '@/test/mount'
import { makeContainer } from '@/test/fixtures'

// QA-80: a container's lifecycle times read in the viewer's timezone, to the second, like every
// other absolute time; they used to be bare UTC stamps with no UTC label.
describe('ContainerTimingSection', () => {
  let savedTz: string | undefined

  beforeEach(() => {
    savedTz = process.env.TZ
    process.env.TZ = 'Asia/Tokyo'
  })

  afterEach(() => {
    process.env.TZ = savedTz
  })

  it('shows created, started and finished in local time, to the second', () => {
    const wrapper = mountWithI18n(ContainerTimingSection, {
      props: {
        container: makeContainer({ status: 'exited', createdAt: '2026-06-01T09:14:03Z', startedAt: '2026-06-01T09:14:05Z' }),
        finishedAt: '2026-06-01T10:00:07Z',
      },
    })

    const text = wrapper.text()
    // Tokyo is UTC+9 all year.
    expect(text).toContain('6:14:03 PM')
    expect(text).toContain('6:14:05 PM')
    expect(text).toContain('7:00:07 PM')
    expect(text).not.toContain('09:14:03')
  })

  // QA-196: a paused container is live, so it reads its uptime, as its card does, not "Finished —".
  it.each(['paused', 'restarting'])('shows a %s container its uptime', (status) => {
    const wrapper = mountWithI18n(ContainerTimingSection, {
      props: {
        container: makeContainer({ status, startedAt: new Date(Date.now() - 3_600_000).toISOString() }),
        finishedAt: null,
      },
    })

    const text = wrapper.text()
    expect(text).toContain('Uptime')
    expect(text).not.toContain('Finished')
  })
})
