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
import { ref } from 'vue'
import { tokenizeJson, useJsonInspect } from './useJsonInspect'

describe('useJsonInspect', () => {
  it('reports no diff until both documents exist and differ', () => {
    const previous = ref<Record<string, unknown> | null>(null)
    const current = ref<Record<string, unknown> | null>({ a: 1 })
    const { hasDiff, diffLines } = useJsonInspect(previous, current)

    expect(hasDiff.value).toBe(false)
    expect(diffLines.value).toEqual([])

    previous.value = { a: 1 }
    expect(hasDiff.value).toBe(false)

    current.value = { a: 2 }
    expect(hasDiff.value).toBe(true)
    expect(diffLines.value).toEqual([
      { kind: 'context', text: '{' },
      { kind: 'removed', text: '-   "a": 1' },
      { kind: 'added', text: '+   "a": 2' },
      { kind: 'context', text: '}' },
    ])
  })

  it('classifies keys, strings, numbers, booleans and null', () => {
    expect(tokenizeJson('{"k": "v", "n": -1.5, "b": true, "z": null}')).toEqual([
      { text: '{', kind: 'plain' },
      { text: '"k":', kind: 'key' },
      { text: ' ', kind: 'plain' },
      { text: '"v"', kind: 'string' },
      { text: ', ', kind: 'plain' },
      { text: '"n":', kind: 'key' },
      { text: ' ', kind: 'plain' },
      { text: '-1.5', kind: 'number' },
      { text: ', ', kind: 'plain' },
      { text: '"b":', kind: 'key' },
      { text: ' ', kind: 'plain' },
      { text: 'true', kind: 'boolean' },
      { text: ', ', kind: 'plain' },
      { text: '"z":', kind: 'key' },
      { text: ' ', kind: 'plain' },
      { text: 'null', kind: 'null' },
      { text: '}', kind: 'plain' },
    ])
    expect(tokenizeJson('')).toEqual([])
  })
})
