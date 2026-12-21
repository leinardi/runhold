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
import { effectScope, nextTick, ref } from 'vue'
import { useParsedInput } from './useParsedInput'

const MARK: Record<string, string> = { en: '#', it: '@' }

function setup() {
  const value = ref<number | null>(4)
  const locale = ref('en')
  const onEmpty = vi.fn()
  const onParsed = vi.fn()
  const input = effectScope().run(() => useParsedInput({
    source: () => value.value,
    // Each language writes and reads its own mark.
    format: (current, lang) => current === null ? '' : `${MARK[lang]}${current}`,
    same: (a, b) => a === b,
    parse: (text, lang) => {
      const digits = text.trim().replace(MARK[lang]!, '')
      return /^\d+$/.test(digits) ? Number(digits) : null
    },
    locale: () => locale.value,
    onEmpty,
    onParsed,
  }))!
  return { value, locale, onEmpty, onParsed, input }
}

describe('useParsedInput', () => {
  it('shows the committed value and follows it', async () => {
    const { value, input } = setup()
    expect(input.text.value).toBe('#4')

    value.value = 7
    await nextTick()
    expect(input.text.value).toBe('#7')
  })

  it('clears on empty text, flags text it cannot read, and hands on text it can', () => {
    const { onEmpty, onParsed, input } = setup()

    input.text.value = '  '
    input.parseTyped()
    expect(onEmpty).toHaveBeenCalledOnce()

    input.text.value = 'nope'
    input.parseTyped()
    expect(input.parseError.value).toBe(true)
    expect(input.text.value).toBe('nope')
    expect(onParsed).not.toHaveBeenCalled()

    input.text.value = '12'
    input.parseTyped()
    expect(onParsed).toHaveBeenCalledWith(12)
  })

  it('rewrites what it displayed when the language changes, and hands nothing on', async () => {
    const { locale, input, onEmpty, onParsed } = setup()
    locale.value = 'it'
    await nextTick()
    expect(input.text.value).toBe('@4')
    expect(onEmpty).not.toHaveBeenCalled()
    expect(onParsed).not.toHaveBeenCalled()

    input.parseTyped()
    expect(onParsed).toHaveBeenCalledWith(4)
  })

  it('keeps an entry being typed, and reads it by the language it was typed in', async () => {
    const { locale, input, onParsed } = setup()
    input.text.value = '#12'
    locale.value = 'it'
    await nextTick()
    expect(input.text.value).toBe('#12')

    input.parseTyped()
    expect(onParsed).toHaveBeenCalledWith(12)
    input.show(12)
    expect(input.text.value).toBe('@12')
  })

  it('reads an entry edited after the change by the new language', async () => {
    const { locale, input, onParsed } = setup()
    input.text.value = '#1'
    locale.value = 'it'
    await nextTick()
    input.text.value = '@13'
    input.parseTyped()
    expect(onParsed).toHaveBeenCalledWith(13)
  })

  it('keeps an entry it could not read, with its error, and an empty field empty', async () => {
    const { value, locale, input } = setup()
    input.text.value = 'nope'
    input.parseTyped()
    locale.value = 'it'
    await nextTick()
    expect(input.text.value).toBe('nope')
    expect(input.parseError.value).toBe(true)

    value.value = null
    await nextTick()
    locale.value = 'en'
    await nextTick()
    expect(input.text.value).toBe('')
  })

  it('show replaces the text and clears an earlier parse error', () => {
    const { input } = setup()
    input.parseError.value = true

    input.show(9)

    expect(input.parseError.value).toBe(false)
    expect(input.text.value).toBe('#9')
  })
})
