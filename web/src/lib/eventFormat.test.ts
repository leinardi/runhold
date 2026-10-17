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

import { afterEach, describe, it, expect, vi } from 'vitest'
import { fmtEventTime, eventKind } from './eventFormat'
import { datetimeFormats } from '@/i18n'
import { inUiLocale, useBrowserLocale } from '@/test/browserLocale'

describe('fmtEventTime', () => {
  it('returns a formatted time string', () => {
    const result = fmtEventTime('2024-06-01T14:30:00.000Z')
    expect(result).toMatch(/\d{1,2}:\d{2}/)
  })

  it('handles ISO strings with timezone', () => {
    const result = fmtEventTime('2024-01-15T08:05:00.000Z')
    expect(typeof result).toBe('string')
    expect(result.length).toBeGreaterThan(0)
  })

  describe('under a non-English browser locale', () => {
    afterEach(() => {
      vi.restoreAllMocks()
    })

    // A Japanese browser would write 14時30分-style times; the console keeps its own locale.
    it('spells the time in the UI locale', () => {
      useBrowserLocale('ja-JP')
      const iso = '2024-06-01T14:30:00.000Z'

      expect(fmtEventTime(iso)).toBe(inUiLocale(iso, datetimeFormats.en.time))
      expect(fmtEventTime(iso)).toMatch(/[AP]M$/)
    })
  })
})

describe('eventKind', () => {
  it('returns ok for success', () => {
    expect(eventKind('success')).toBe('ok')
  })

  it('returns danger for failure', () => {
    expect(eventKind('failure')).toBe('danger')
  })

  // `indeterminate` must not collapse into the same bucket as `partial`: one says the action
  // half-worked, the other says nobody knows whether it worked at all.
  it('returns unknown for indeterminate, distinct from warn', () => {
    expect(eventKind('indeterminate')).toBe('unknown')
    expect(eventKind('indeterminate')).not.toBe(eventKind('partial'))
  })

  it('returns warn for any other value', () => {
    expect(eventKind('partial')).toBe('warn')
    expect(eventKind('pending')).toBe('warn')
    expect(eventKind('')).toBe('warn')
    expect(eventKind('unknown')).toBe('warn')
  })
})
