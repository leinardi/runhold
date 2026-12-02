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

import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises } from '@vue/test-utils'
import LogsTab from './LogsTab.vue'
import { mountWithI18n } from '@/test/mount'

const MOUNTED_AT = new Date('2026-12-02T10:00:00Z')
const LATER = new Date(MOUNTED_AT.getTime() + 5 * 60_000)

const BASE_PROPS = {
  logsLive: true,
  logsLoading: false,
  logsError: null,
  logsEnded: false,
  logsEndCode: null,
  logsEndMessage: null,
  logsEndReason: null,
  logsStreamHeader: 'header',
  logsTruncated: false,
  logsTruncatedNote: '',
  logsCapLabel: '1000 line cap',
  shownLogLines: [],
  formatLogLinePrefix: () => '',
  downloadName: 'logs.txt',
  logsLineCap: '1000',
  logsShowTimestamps: false,
  logsWrap: false,
  logsSearch: '',
  logsOrder: 'oldest' as const,
}

function button(text: string): HTMLButtonElement {
  const found = [...document.body.querySelectorAll<HTMLButtonElement>('button')]
    .find((candidate) => candidate.textContent?.trim().startsWith(text))
  if (!found) throw new Error(`no button "${text}"`)

  return found
}

describe('LogsTab', () => {
  beforeEach(() => {
    vi.useFakeTimers({ toFake: ['Date'] })
    vi.setSystemTime(MOUNTED_AT)
  })

  afterEach(() => {
    vi.useRealTimers()
    document.body.innerHTML = ''
  })

  // The range picker refused every preset with "End is after the latest allowed date." once the
  // tab had been open a moment: its latest allowed end was the render time, and a preset ends at
  // the time it is picked.
  // The picker shows the range the panel kept, which is what the stream and the empty view use.
  it.each([
    ['a preset', { logsRange: { from: new Date('2026-12-02T09:00:00Z'), to: MOUNTED_AT }, logsRangePreset: '1h' }, 'Last 1 hour'],
    ['all time', { logsRange: null, logsRangePreset: null }, 'Select range…'],
  ])('shows the kept range for %s', (_, range, label) => {
    const wrapper = mountWithI18n(LogsTab, { props: { ...BASE_PROPS, ...range }, attach: true })

    expect(wrapper.get('.logs-rangepick').text()).toContain(label)
    wrapper.unmount()
  })

  it('accepts a range preset picked after the tab rendered', async () => {
    const wrapper = mountWithI18n(LogsTab, {
      props: {
        logsLive: true,
        logsLoading: false,
        logsError: null,
        logsEnded: false,
        logsEndCode: null,
        logsEndMessage: null,
        logsEndReason: null,
        logsStreamHeader: 'header',
        logsTruncated: false,
        logsTruncatedNote: '',
        logsCapLabel: '1000 line cap',
        shownLogLines: [],
        formatLogLinePrefix: () => '',
        downloadName: 'logs.txt',
        logsLineCap: '1000',
        logsShowTimestamps: false,
        logsWrap: false,
        logsSearch: '',
        logsOrder: 'oldest',
      },
      attach: true,
    })
    vi.setSystemTime(LATER)

    await wrapper.get('.logs-rangepick').trigger('click')
    button('Last 24 hours').click()
    await flushPromises()
    button('Apply').click()
    await flushPromises()

    const [value, preset] = wrapper.emitted('rangeChange')?.[0] ?? []
    expect(preset).toBe('24h')
    expect((value as { to: Date }).to).toEqual(LATER)
    wrapper.unmount()
  })
})
