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
import { datetimeFormats } from '@/i18n'
import { daysForWeek, formatDate, formatDayTime, isoDate, monthName, parseDate } from './dateText'

const MARCH_5 = new Date(2026, 2, 5, 14, 5)
const MARCH_5_DAY = new Date(2026, 2, 5)

describe('a date as a field shows it', () => {
  it('reads as each language writes it', () => {
    expect(formatDate(MARCH_5, 'en')).toBe('Mar 5, 2026')
    expect(formatDate(MARCH_5, 'it')).toBe('5 mar 2026')
    expect(formatDate(null, 'en')).toBe('')
  })

  // The field is as wide as the English date: a longer short date is written in numbers.
  it('writes a date in numbers where the short form is longer than English', () => {
    expect(formatDate(MARCH_5, 'pt-BR')).toBe('05/03/2026')
    expect(formatDate(MARCH_5, 'ru')).toBe('05.03.2026')
    expect(formatDate(MARCH_5, 'uk')).toBe('05.03.2026')
    expect(formatDate(MARCH_5, 'pl')).toBe('5 mar 2026')
  })

  it.each(Object.keys(datetimeFormats))('fits the field in %s, whatever the month', (locale) => {
    const longest = (tag: string) => Math.max(...Array.from({ length: 12 }, (_, month) => formatDate(new Date(2000, month, 28), tag).length))
    expect(longest(locale)).toBeLessThanOrEqual(longest('en'))
    expect(formatDayTime(MARCH_5, 'en')).toBe('Mar 5, 14:05')
    expect(formatDayTime(new Date(2026, 2, 5, 0, 5), 'en')).toBe('Mar 5, 00:05')
    expect(monthName(MARCH_5, 'en')).toBe('March 2026')
    expect(monthName(MARCH_5, 'it')).toBe('marzo 2026')
  })

  it('names the weekdays from the first day asked for', () => {
    expect(daysForWeek('en')).toEqual(['S', 'M', 'T', 'W', 'T', 'F', 'S'])
    expect(daysForWeek('it')).toEqual(['L', 'M', 'M', 'G', 'V', 'S', 'D'])
  })

  it('is handed on as the same ISO date in every language', () => {
    expect(isoDate(MARCH_5)).toBe('2026-03-05')
    expect(isoDate(null)).toBe('')
  })
})

describe.each(Object.keys(datetimeFormats))('typed dates in %s', (locale) => {
  it('reads back every date a field shows', () => {
    const lost: string[] = []
    for (let day = new Date(2024, 0, 1); day.getFullYear() < 2026; day = new Date(day.getFullYear(), day.getMonth(), day.getDate() + 1)) {
      const shown = formatDate(day, locale)
      if (parseDate(shown, locale)?.getTime() !== day.getTime()) lost.push(shown)
    }
    expect(lost).toEqual([])
  })

  it('reads YYYY-MM-DD, and refuses what is no date', () => {
    expect(parseDate('2026-03-05', locale)).toEqual(MARCH_5_DAY)
    for (const text of ['', '2026-13-01', '2026-02-30', 'nope', '10:30', '5', '-5/3/2026', '5/3', '1/2/3/2026']) {
      expect(parseDate(text, locale), text).toBeNull()
    }
  })
})

// The same digits are another day in another language, so an order that is not the locale's own is
// refused where it can be told, never guessed at.
describe('dates typed in numbers', () => {
  it('reads them in the order of the language', () => {
    expect(isoDate(parseDate('3/5/2026', 'en'))).toBe('2026-03-05')
    expect(isoDate(parseDate('3/5/26', 'en'))).toBe('2026-03-05')
    expect(isoDate(parseDate('5/3/2026', 'it'))).toBe('2026-03-05')
    expect(isoDate(parseDate('5.3.2026', 'it'))).toBe('2026-03-05')
    expect(parseDate('25/3/2026', 'en')).toBeNull()
    expect(parseDate('3/25/2026', 'it')).toBeNull()
  })

  it.each(['zh-CN', 'sv'])('reads the year first, and only first, in %s', (locale) => {
    expect(isoDate(parseDate('2026/2/1', locale))).toBe('2026-02-01')
    expect(parseDate('1/2/2026', locale)).toBeNull()
    expect(parseDate('26/2/1', locale)).toBeNull()
  })
})

describe('dates typed with a month name', () => {
  it('reads a full or shortened name, in either order', () => {
    for (const text of ['Mar 5, 2026', 'March 5 2026', '5 March 2026', 'mar 5 2026']) {
      expect(isoDate(parseDate(text, 'en')), text).toBe('2026-03-05')
    }
    expect(isoDate(parseDate('Sept 5, 2026', 'en'))).toBe('2026-09-05')
    expect(isoDate(parseDate('5 marzo 2026', 'it'))).toBe('2026-03-05')
    // Two letters are enough where they name one month only.
    expect(isoDate(parseDate('5 fe 2026', 'it'))).toBe('2026-02-05')
  })

  it('refuses a name of another language, or one too short to tell', () => {
    expect(parseDate('5 gennaio 2026', 'en')).toBeNull()
    expect(parseDate('Jan 5, 2026', 'it')).toBeNull()
    expect(parseDate('Ju 5, 2026', 'en')).toBeNull()
  })
})
