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
import RangePicker from './RangePicker.vue'
import { mountWithI18n } from '@/test/mount'

const MOUNTED_AT = new Date('2026-12-02T10:00:00Z')

function button(text: string): HTMLButtonElement {
  const found = [...document.body.querySelectorAll<HTMLButtonElement>('button')]
    .find((candidate) => candidate.textContent?.trim().startsWith(text))
  if (!found) throw new Error(`no button "${text}"`)

  return found
}

describe('RangePicker', () => {
  beforeEach(() => {
    vi.useFakeTimers({ toFake: ['Date', 'setInterval', 'clearInterval'] })
    vi.setSystemTime(MOUNTED_AT)
  })

  afterEach(() => {
    vi.useRealTimers()
    document.body.innerHTML = ''
  })

  // A relative preset ends at the moment it is picked, which is always after the picker rendered:
  // checked against the current time, it is accepted however long the picker sat mounted.
  it('accepts a relative preset picked long after it rendered, with notAfterNow', async () => {
    const wrapper = mountWithI18n(RangePicker, {
      props: { notAfterNow: true, presets: ['1h'] },
      attach: true,
    })
    vi.setSystemTime(new Date(MOUNTED_AT.getTime() + 5 * 60_000))

    await wrapper.get('.dl-range-trigger').trigger('click')
    button('Last 1 hour').click()
    await flushPromises()

    expect(document.body.querySelector('.dl-range-msg.err')).toBeNull()
    button('Apply').click()
    await flushPromises()

    const [value, preset] = wrapper.emitted('change')?.[0] ?? []
    expect(preset).toBe('1h')
    expect((value as { to: Date }).to).toEqual(new Date(MOUNTED_AT.getTime() + 5 * 60_000))
    wrapper.unmount()
  })

  // An end that was too late becomes valid as the clock passes it, with the picker left open and
  // the draft untouched.
  it('enables Apply once the current time passes the end, with notAfterNow', async () => {
    const wrapper = mountWithI18n(RangePicker, {
      props: {
        notAfterNow: true,
        modelValue: { from: new Date(MOUNTED_AT.getTime() - 60 * 60_000), to: new Date(MOUNTED_AT.getTime() + 60_000) },
      },
      attach: true,
    })

    await wrapper.get('.dl-range-trigger').trigger('click')
    expect(button('Apply').disabled).toBe(true)

    vi.advanceTimersByTime(2 * 60_000)
    await flushPromises()

    expect(button('Apply').disabled).toBe(false)
    button('Apply').click()
    await flushPromises()
    expect(wrapper.emitted('change')).toHaveLength(1)
    wrapper.unmount()
  })

  it('still refuses an end after the current time, with notAfterNow', async () => {
    const wrapper = mountWithI18n(RangePicker, {
      props: {
        notAfterNow: true,
        modelValue: { from: MOUNTED_AT, to: new Date(MOUNTED_AT.getTime() + 60 * 60_000) },
      },
      attach: true,
    })

    await wrapper.get('.dl-range-trigger').trigger('click')

    expect(button('Apply').disabled).toBe(true)
    expect(wrapper.emitted('change')).toBeUndefined()
    wrapper.unmount()
  })

  // The draft keeps the old start while the field shows the refused text, so applying would restart
  // the stream with dates the operator no longer sees.
  it('refuses Apply while a field shows a date it could not read', async () => {
    const wrapper = mountWithI18n(RangePicker, {
      props: {
        modelValue: { from: new Date(MOUNTED_AT.getTime() - 60 * 60_000), to: MOUNTED_AT },
      },
      attach: true,
    })
    await wrapper.get('.dl-range-trigger').trigger('click')
    const start = document.body.querySelector<HTMLInputElement>('.dl-range-row input')
    if (!start) throw new Error('no start field')
    expect(button('Apply').disabled).toBe(false)

    start.value = 'not a date'
    start.dispatchEvent(new Event('input'))
    start.dispatchEvent(new Event('blur'))
    await flushPromises()

    expect(button('Apply').disabled).toBe(true)
    button('Apply').click()
    await flushPromises()
    expect(wrapper.emitted('change')).toBeUndefined()

    start.value = 'Dec 1, 2026'
    start.dispatchEvent(new Event('input'))
    start.dispatchEvent(new Event('blur'))
    await flushPromises()

    expect(button('Apply').disabled).toBe(false)
    wrapper.unmount()
  })

  // Recording the refusal renders the picker again, which hands the time field an equal time as a
  // new object; that must not restore the old text and clear the error.
  it('keeps a refused time on screen with Apply off', async () => {
    const wrapper = mountWithI18n(RangePicker, {
      props: {
        modelValue: { from: new Date(MOUNTED_AT.getTime() - 60 * 60_000), to: MOUNTED_AT },
      },
      attach: true,
    })
    await wrapper.get('.dl-range-trigger').trigger('click')
    const time = document.body.querySelectorAll<HTMLInputElement>('.dl-range-row input')[1]
    if (!time) throw new Error('no start time field')

    time.value = '99:99'
    time.dispatchEvent(new Event('input'))
    time.dispatchEvent(new Event('blur'))
    await flushPromises()

    expect(time.value).toBe('99:99')
    expect(button('Apply').disabled).toBe(true)
    wrapper.unmount()
  })

  it('lets a preset replace a refused entry', async () => {
    const wrapper = mountWithI18n(RangePicker, {
      props: {
        modelValue: { from: new Date(MOUNTED_AT.getTime() - 60 * 60_000), to: MOUNTED_AT },
        presets: ['6h'],
      },
      attach: true,
    })
    await wrapper.get('.dl-range-trigger').trigger('click')
    const start = document.body.querySelector<HTMLInputElement>('.dl-range-row input')
    if (!start) throw new Error('no start field')

    start.value = 'not a date'
    start.dispatchEvent(new Event('input'))
    start.dispatchEvent(new Event('blur'))
    await flushPromises()
    expect(button('Apply').disabled).toBe(true)

    button('Last 6 hours').click()
    await flushPromises()

    expect(start.value).not.toBe('not a date')
    expect(button('Apply').disabled).toBe(false)
    wrapper.unmount()
  })

  it('refuses Apply while a field shows a date outside its bounds', async () => {
    const wrapper = mountWithI18n(RangePicker, {
      props: {
        modelValue: { from: new Date(MOUNTED_AT.getTime() - 60 * 60_000), to: MOUNTED_AT },
      },
      attach: true,
    })
    await wrapper.get('.dl-range-trigger').trigger('click')
    const start = document.body.querySelector<HTMLInputElement>('.dl-range-row input')
    if (!start) throw new Error('no start field')

    start.value = 'Dec 25, 2026'
    start.dispatchEvent(new Event('input'))
    start.dispatchEvent(new Event('blur'))
    await flushPromises()

    expect(start.value).toBe('Dec 25, 2026')
    expect(button('Apply').disabled).toBe(true)
    wrapper.unmount()
  })
})
