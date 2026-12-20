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
import { inLocale } from '@/test/inLocale'
import { formatFixed, formatPercent, formatRounded } from './numberFormat'
import { formatBytes } from './pruneFormat'
import { formatCpuPercent, formatMemoryBinary, formatMemorySize, formatUsedOfTotal } from './statsFormat'

const NO_BREAK_SPACE = String.fromCharCode(160)

describe('numbers in the UI language', () => {
  // Halfway values: toFixed rounds the binary value, as the controller does, where Intl alone would
  // round the decimal one up.
  it.each<[number, string, string]>([
    [1150, '1.1 KB', '1,1 KB'],
    [1250, '1.3 KB', '1,3 KB'],
    [1450, '1.4 KB', '1,4 KB'],
    [8_350_000, '8.3 MB', '8,3 MB'],
    [999, '999 B', '999 B'],
    [999_950, '1000.0 KB', '1000,0 KB'],
  ])('rounds %i bytes as toFixed does', (bytes, english, italian) => {
    expect(formatBytes(bytes)).toBe(english)
    expect(inLocale('it', () => formatBytes(bytes))).toBe(italian)
  })

  it('writes fixed and rounded decimals ungrouped', () => {
    expect(formatFixed(12_345.678, 2)).toBe('12345.68')
    expect(formatRounded(2, 1)).toBe('2')
    expect(formatRounded(2.04, 1)).toBe('2')
    expect(inLocale('it', () => formatFixed(12_345.678, 2))).toBe('12345,68')
  })

  it('puts the percent sign where the language does', () => {
    expect(formatPercent(250.25)).toBe('250.3%')
    expect(formatPercent(12.3, 'de')).toBe(`12,3${NO_BREAK_SPACE}%`)
    expect(inLocale('it', () => formatCpuPercent(12.34))).toBe('12,3%')
  })

  it('writes memory and disk sizes with the decimal mark of the language', () => {
    const size = 1.5 * 1024 ** 3
    expect(formatMemoryBinary(size)).toBe('1.5 GiB')
    expect(inLocale('it', () => [formatMemoryBinary(2 * 1024 ** 3), formatMemorySize(2 * 1024 ** 3), formatMemorySize(size)]))
      .toEqual(['2,0 GiB', '2 GiB', '1,5 GiB'])
    expect(inLocale('it', () => formatUsedOfTotal(64_500_000_000, 120_000_000_000))).toEqual({ used: '64,5', total: '120 GB' })
  })

  it('can be told to write English, whatever the console speaks', () => {
    expect(inLocale('it', () => formatBytes(1500, 'en'))).toBe('1.5 KB')
  })
})
