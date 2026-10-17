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

function mountBody(highlight = '') {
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
      formatLogLinePrefix: () => '',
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

  it('marks the search where it matches each line', () => {
    const { wrapper } = mountBody('LO')

    expect(wrapper.findAll('.ln mark.hl').map((mark) => mark.text())).toEqual(['lo'])
    expect(wrapper.findAll('.ln').map((line) => line.text())).toEqual(expect.arrayContaining(['hello', 'world']))
  })
})
