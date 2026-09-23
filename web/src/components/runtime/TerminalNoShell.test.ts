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

import { describe, expect, it } from 'vitest'
import { mount } from '@vue/test-utils'
import TerminalNoShell from './TerminalNoShell.vue'
import { makeTestI18n } from '@/test/i18n'

function mountNoShell(props: { tried?: { path: string; found: boolean }[]; message: string }) {
  return mount(TerminalNoShell, { props, global: { plugins: [makeTestI18n()] } })
}

describe('TerminalNoShell', () => {
  it('lists each probed path in order, marked shell not found', () => {
    const wrapper = mountNoShell({
      tried: [
        { path: '/bin/bash', found: false },
        { path: '/bin/sh', found: false },
      ],
      message: 'tried /bin/bash, /bin/sh',
    })

    const rows = wrapper.findAll('.probe-list li')
    expect(rows.map((row) => row.find('.p').text())).toEqual(['/bin/bash', '/bin/sh'])
    expect(rows.map((row) => row.find('.r').text())).toEqual(['shell not found', 'shell not found'])
    expect(wrapper.text()).toContain('This is an image property')
    expect(wrapper.text()).not.toContain('tried /bin/bash, /bin/sh')
  })

  it('shows the raw message when there is no probe trace', () => {
    const wrapper = mountNoShell({ message: 'tried /bin/bash: no shell found' })

    expect(wrapper.find('.probe-list').exists()).toBe(false)
    expect(wrapper.find('.ns-message').text()).toBe('tried /bin/bash: no shell found')
  })

  it('emits the trimmed recovery command and ignores an empty one', async () => {
    const wrapper = mountNoShell({ message: 'x' })

    await wrapper.find('form.sess-recover').trigger('submit')
    expect(wrapper.emitted('attach')).toBeUndefined()

    await wrapper.find('#sess-cmd-recover').setValue(' /app/debug ')
    await wrapper.find('form.sess-recover').trigger('submit')
    expect(wrapper.emitted('attach')).toEqual([['/app/debug']])
  })
})
