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

function setup() {
  const value = ref<number | null>(4)
  const onEmpty = vi.fn()
  const onParsed = vi.fn()
  const input = effectScope().run(() => useParsedInput({
    source: () => value.value,
    format: (current) => current === null ? '' : `#${current}`,
    parse: (text) => /^\d+$/.test(text.trim()) ? Number(text) : null,
    onEmpty,
    onParsed,
  }))!
  return { value, onEmpty, onParsed, input }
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

  it('show replaces the text and clears an earlier parse error', () => {
    const { input } = setup()
    input.parseError.value = true

    input.show(9)

    expect(input.parseError.value).toBe(false)
    expect(input.text.value).toBe('#9')
  })
})
