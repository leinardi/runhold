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
import { describeLogsRange, logsWindow } from './logsRange'
import { datetimeFormats } from '@/i18n'
import { inUiLocale, useBrowserLocale } from '@/test/browserLocale'

const t = (key: string) => `<${key}>`

describe('describeLogsRange', () => {
  const from = new Date('2026-01-01T00:00:00Z')
  const to = new Date('2026-01-01T01:00:00Z')

  it('names a preset', () => {
    expect(describeLogsRange({ from, to }, '1h', t)).toBe('<drawer.range.preset1h>')
  })

  it('calls no window all time', () => {
    expect(describeLogsRange(null, null, t)).toBe('<drawer.range.allTime>')
    expect(describeLogsRange({ from, to: null }, '1h', t)).toBe('<drawer.range.allTime>')
  })

  it('names a custom window by its two ends', () => {
    expect(describeLogsRange({ from, to }, null, t)).toMatch(/^[^<]+ -> [^<]+$/)
  })

  describe('under a non-English browser locale', () => {
    afterEach(() => {
      vi.restoreAllMocks()
    })

    it('spells both ends in the UI locale', () => {
      useBrowserLocale('it-IT')
      const octFrom = new Date('2026-10-16T08:00:00Z')
      const octTo = new Date('2026-10-16T09:30:00Z')
      const short = datetimeFormats.en.short

      expect(describeLogsRange({ from: octFrom, to: octTo }, null, t))
        .toBe(`${inUiLocale(octFrom, short)} -> ${inUiLocale(octTo, short)}`)
      expect(describeLogsRange({ from: octFrom, to: octTo }, null, t)).not.toContain('ott')
    })
  })
})

describe('logsWindow', () => {
  const from = new Date('2026-01-01T00:00:00Z')
  const to = new Date('2026-01-01T01:00:00Z')
  const since = from.toISOString()
  const until = to.toISOString()

  it('follows a live relative preset with no end', () => {
    expect(logsWindow({ from, to }, '15m', true)).toEqual({ since })
  })

  it('bounds a relative preset when Live tail is off', () => {
    expect(logsWindow({ from, to }, '15m', false)).toEqual({ since, until })
  })

  it('keeps a custom window bounded even while live', () => {
    expect(logsWindow({ from, to }, null, true)).toEqual({ since, until })
    expect(logsWindow({ from, to }, null, false)).toEqual({ since, until })
  })

  it('sends neither for all time', () => {
    expect(logsWindow(null, null, true)).toEqual({})
    expect(logsWindow(null, null, false)).toEqual({})
  })
})
