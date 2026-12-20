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
import { pluralForms, pluralRules } from './plurals'

const COUNTS = [0, 1, 2, 5, 11, 12, 21, 22, 25, 1_000_000]

describe('plural forms', () => {
  it.each<[string, number, number[]]>([
    ['en', 2, [1, 0, 1, 1, 1, 1, 1, 1, 1, 1]],
    ['it', 2, [1, 0, 1, 1, 1, 1, 1, 1, 1, 1]],
    ['fr', 2, [0, 0, 1, 1, 1, 1, 1, 1, 1, 1]],
    ['pl', 3, [2, 0, 1, 2, 2, 2, 2, 1, 2, 2]],
    ['cs', 3, [2, 0, 1, 2, 2, 2, 2, 2, 2, 2]],
    ['ru', 3, [2, 0, 1, 2, 2, 2, 0, 1, 2, 2]],
    ['uk', 3, [2, 0, 1, 2, 2, 2, 0, 1, 2, 2]],
    ['zh-CN', 1, [0, 0, 0, 0, 0, 0, 0, 0, 0, 0]],
  ])('%s takes the form each count needs', (locale, forms, expected) => {
    expect(pluralForms(locale)).toBe(forms)
    expect(COUNTS.map(count => pluralRules([locale])[locale]!(count, forms))).toEqual(expected)
  })

  it('reads a fraction in the last form, and never past the forms a message has', () => {
    expect(pluralRules(['ru']).ru!(1.5, 3)).toBe(2)
    expect(pluralRules(['ru']).ru!(5, 1)).toBe(0)
  })
})
