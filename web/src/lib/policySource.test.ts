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
import { appT } from '@/test/i18n'
import { inLocale } from '@/test/inLocale'
import { matchesPolicySource, policySourceLabel } from './policySource'

describe('the source of an image policy', () => {
  it('is worded in the language of the console, and shown raw when unknown', () => {
    expect(policySourceLabel(appT, 'inferred')).toBe('inferred')
    inLocale('it', () => expect(policySourceLabel(appT, 'inferred')).toBe('dedotta'))
    expect(policySourceLabel(appT, 'registry')).toBe('registry')
    expect(policySourceLabel(appT, null)).toBe('—')
  })

  it('is found by the word the table shows', () => {
    inLocale('it', () => {
      expect(matchesPolicySource(appT, 'label', 'etich')).toBe(true)
      expect(matchesPolicySource(appT, 'config', 'etich')).toBe(false)
    })
    expect(matchesPolicySource(appT, null, '—')).toBe(false)
  })
})
