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
import { flushPromises } from '@vue/test-utils'
import LogsBody from './LogsBody.vue'
import { mountWithI18n } from '@/test/mount'

const CONTENT = 1000

function mountBody(highlight = '', prefix = '') {
  const wrapper = mountWithI18n(LogsBody, {
    props: {
      lines: [{ line: { line: 'hello' }, seq: 0 }, { line: { line: 'world' }, seq: 1 }],
      newestFirst: false,
      live: true,
      wrap: false,
      searching: false,
      highlight,
      streamHeader: 'header',
      truncated: false,
      truncatedNote: '',
      loading: false,
      error: null,
      ended: false,
      endCode: null,
      endMessage: null,
      endReason: null,
      formatLogLinePrefix: () => prefix,
      followsOpen: true,
    },
  })
  const view = wrapper.get('.logs-view').element as HTMLElement
  Object.defineProperty(view, 'scrollHeight', { configurable: true, get: () => CONTENT })
  Object.defineProperty(view, 'clientHeight', { configurable: true, get: () => 200 })

  return { wrapper, view }
}

describe('LogsBody', () => {
  // The end line lands at the live edge like a line does, so a pinned view has to show it.
  it('snaps a pinned live view to the stream end line', async () => {
    const { wrapper, view } = mountBody()
    view.scrollTop = 0

    await wrapper.setProps({ ended: true })
    await flushPromises()

    expect(wrapper.text()).toContain('stream ended')
    expect(view.scrollTop).toBe(CONTENT)
  })

  // QA-174: a window with no lines ends cleanly at once; the view must say so rather than wait.
  it('says a stream that ended with no lines has ended, not that it is waiting', async () => {
    const { wrapper } = mountBody()
    await wrapper.setProps({ lines: [] })
    expect(wrapper.text()).toContain('Waiting for log lines')

    await wrapper.setProps({ ended: true })

    expect(wrapper.text()).toContain('The stream ended without any log lines.')
    expect(wrapper.text()).not.toContain('Waiting for log lines')

    // A search that matches nothing still says so: the lines may be there, only filtered out.
    await wrapper.setProps({ searching: true })
    expect(wrapper.text()).toContain('No log lines match your search.')
  })

  // Nothing reports when the history has all arrived, so an empty view claims only that no line has
  // come yet. It names the window, since a quiet container is the usual reason, and promises new
  // lines only when the stream follows without an end.
  it.each([
    ['Last 15 minutes', true, 'No log lines received yet for “Last 15 minutes”. New lines appear here as they are written.'],
    ['Last 15 minutes', false, 'No log lines received yet for “Last 15 minutes”.'],
    [null, true, 'Waiting for log lines…'],
    [null, false, 'No log lines received yet.'],
  ])('says an empty view for range %s, following %s, without claiming more', async (rangeLabel, followsOpen, text) => {
    const { wrapper } = mountBody()
    await wrapper.setProps({ lines: [], rangeLabel, followsOpen })

    expect(wrapper.get('.logs-empty').text()).toBe(text)
  })

  it('marks the search where it matches each line', () => {
    const { wrapper } = mountBody('LO')

    expect(wrapper.findAll('.ln mark.hl').map((mark) => mark.text())).toEqual(['lo'])
    expect(wrapper.findAll('.ln').map((line) => line.text())).toEqual(expect.arrayContaining(['hello', 'world']))
  })

  // QA-117: the search keeps a line for a match in its prefix, so the prefix carries the mark too,
  // including a match that runs from the prefix into the line.
  it('marks a match in the timestamp prefix', () => {
    const { wrapper } = mountBody('09:14', '2026-06-01T09:14:03Z ')

    expect(wrapper.findAll('.ln mark.hl').map((mark) => mark.text())).toEqual(['09:14', '09:14'])
    expect(wrapper.findAll('.ln').map((line) => line.text())).toContain('2026-06-01T09:14:03Z hello')
  })

  it('marks a match that spans the prefix and the line', () => {
    const { wrapper } = mountBody('03Z he', '2026-06-01T09:14:03Z ')

    expect(wrapper.findAll('.ln mark.hl').map((mark) => mark.text())).toEqual(['03Z he'])
  })
})
