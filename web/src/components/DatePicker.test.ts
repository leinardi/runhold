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
import { afterEach, describe, expect, it } from 'vitest'
import { mount } from '@vue/test-utils'
import { nextTick } from 'vue'
import { i18n } from '@/i18n'
import '@/test/inLocale'
import DatePicker from './DatePicker.vue'

function field(modelValue: Date | null = new Date(2026, 2, 5)) {
  const wrapper = mount(DatePicker, { props: { modelValue }, global: { plugins: [i18n] } })
  const input = wrapper.get('input')
  return { wrapper, input, shown: () => (input.element as HTMLInputElement).value }
}

async function switchTo(locale: 'en' | 'it') {
  i18n.global.locale.value = locale
  await nextTick()
}

describe('DatePicker in a changing language', () => {
  afterEach(() => switchTo('en'))

  it('shows a chosen date in the new language, and still hands on the same one', async () => {
    const { wrapper, input, shown } = field()
    expect(shown()).toBe('Mar 5, 2026')

    await switchTo('it')
    expect(shown()).toBe('5 mar 2026')
    expect(wrapper.emitted()).toEqual({})

    await input.trigger('blur')
    expect(wrapper.find('.dl-field-hint.err').exists()).toBe(false)
    expect(wrapper.emitted('change')?.[0]?.[1]).toBe('2026-03-05')
  })

  it('reads a date typed before the change as it was meant, then shows it in the new language', async () => {
    const { wrapper, input, shown } = field()
    await input.setValue('4/6/2026')
    await switchTo('it')
    expect(shown()).toBe('4/6/2026')

    await input.trigger('blur')
    expect(wrapper.emitted('change')?.[0]?.[1]).toBe('2026-04-06')
    expect(shown()).toBe('6 apr 2026')
  })

  it('keeps an unreadable entry with its error, worded in the new language', async () => {
    const { wrapper, input, shown } = field()
    await input.setValue('soon')
    await input.trigger('blur')
    await switchTo('it')
    expect(shown()).toBe('soon')
    expect(wrapper.get('.dl-field-hint.err').text()).toBe('Data non riconosciuta.')
    expect(wrapper.emitted('change')).toBeUndefined()
  })

  it('leaves an empty field empty', async () => {
    const { wrapper, shown } = field(null)
    await switchTo('it')
    expect(shown()).toBe('')
    expect(wrapper.emitted()).toEqual({})
  })

  it('heads the calendar with the names of the language', async () => {
    const { wrapper, input } = field()
    await switchTo('it')
    await input.trigger('focus')
    expect(wrapper.get('.dl-cal-title').text()).toBe('marzo 2026')
    expect(wrapper.findAll('th').map(th => th.text())).toEqual(['L', 'M', 'M', 'G', 'V', 'S', 'D'])
    // 1 March 2026 is a Sunday: the last day of an Italian week, the first of an English one.
    const firstWeek = () => wrapper.findAll('tbody tr')[0]!.findAll('td').map(td => td.text())
    expect(firstWeek().at(-1)).toBe('1')
    await switchTo('en')
    expect(firstWeek()[0]).toBe('1')
  })
})
