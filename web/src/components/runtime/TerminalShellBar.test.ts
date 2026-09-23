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

import { describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import TerminalShellBar from './TerminalShellBar.vue'
import { makeTestI18n } from '@/test/i18n'

type Props = InstanceType<typeof TerminalShellBar>['$props']

function mountBar(props: Partial<Props> = {}) {
  return mount(TerminalShellBar, {
    props: { shell: '/bin/bash', custom: false, attach: vi.fn().mockResolvedValue(true), ...props },
    global: { plugins: [makeTestI18n()] },
  })
}

function button(wrapper: ReturnType<typeof mountBar>, label: string) {
  return wrapper.findAll('button').find((b) => b.text().includes(label))
}

describe('TerminalShellBar', () => {
  it('falls back to a plain title when there is no probe trace', () => {
    const wrapper = mountBar({ shell: '/bin/ash', custom: true })

    expect(wrapper.find('.sess-shell').attributes('title')).toBe('/bin/ash (custom)')
  })

  it('offers Use auto-detected only on a custom session', () => {
    expect(button(mountBar(), 'Use auto-detected')).toBeUndefined()
    expect(button(mountBar({ custom: true }), 'Use auto-detected')).toBeTruthy()
  })

  it('opens the override row prefilled with the current shell and names it in the hint', async () => {
    const wrapper = mountBar()

    await button(wrapper, 'Override')!.trigger('click')

    expect((wrapper.find('#sess-cmd').element as HTMLInputElement).value).toBe('/bin/bash')
    expect(wrapper.find('.sess-override .hint').text()).toContain('instead of /bin/bash')
  })

  it('closes the row once the attach succeeded', async () => {
    const attach = vi.fn().mockResolvedValue(true)
    const wrapper = mountBar({ attach })

    await button(wrapper, 'Override')!.trigger('click')
    await wrapper.find('#sess-cmd').setValue('  /bin/sh  ')
    await wrapper.find('form.sess-override').trigger('submit')
    await flushPromises()

    expect(attach).toHaveBeenCalledWith('/bin/sh')
    expect(wrapper.find('form.sess-override').exists()).toBe(false)
  })

  it('keeps the row and the draft when the attach did not happen', async () => {
    const attach = vi.fn().mockResolvedValue(false)
    const wrapper = mountBar({ attach })

    await button(wrapper, 'Override')!.trigger('click')
    await wrapper.find('#sess-cmd').setValue('/bin/zsh')
    await wrapper.find('form.sess-override').trigger('submit')
    await flushPromises()

    expect((wrapper.find('#sess-cmd').element as HTMLInputElement).value).toBe('/bin/zsh')
  })

  it('does not attach an empty command', async () => {
    const attach = vi.fn().mockResolvedValue(true)
    const wrapper = mountBar({ attach })

    await button(wrapper, 'Override')!.trigger('click')
    await wrapper.find('#sess-cmd').setValue('   ')
    await wrapper.find('form.sess-override').trigger('submit')

    expect(attach).not.toHaveBeenCalled()
  })

  it('locks every action while something else is ending the session', () => {
    const wrapper = mountBar({ custom: true, busy: true })

    expect(button(wrapper, 'Change command')!.attributes('disabled')).toBeDefined()
    expect(button(wrapper, 'Use auto-detected')!.attributes('disabled')).toBeDefined()
  })

  it('restarts with no command from Use auto-detected', async () => {
    const attach = vi.fn().mockResolvedValue(true)
    const wrapper = mountBar({ custom: true, attach })

    await button(wrapper, 'Use auto-detected')!.trigger('click')

    expect(attach).toHaveBeenCalledWith(undefined)
  })
})
