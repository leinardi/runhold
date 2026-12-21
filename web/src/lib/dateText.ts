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
/*
 * Dates as the pickers print and read them: the month and weekday names, the text of a date field,
 * and the parser that reads that text back. All of it follows the locale it is given, through Intl,
 * so a language needs no table of its own here. What a field shows must parse back to the same day
 * in every shipped language (dateText.test.ts).
 */

type DatePart = 'year' | 'month' | 'day'

interface DateReader {
  /** The order the locale writes a date in, when it is all numbers. */
  numericOrder: DatePart[]
  /** Month names, short and long, as they stand in a date and on their own: name to month index. */
  months: Map<string, number>
  /** Words the locale writes around the numbers ("de", "г", "年"), which carry no value. */
  fillers: Set<string>
}

const MONTHS_IN_YEAR = 12
const YEAR_DIGITS = 4
const CENTURY = 2000

const formatters = new Map<string, Intl.DateTimeFormat>()

function formatter(locale: string, options: Intl.DateTimeFormatOptions): Intl.DateTimeFormat {
  const key = `${locale} ${JSON.stringify(options)}`
  let found = formatters.get(key)
  if (!found) {
    found = new Intl.DateTimeFormat(locale, options)
    formatters.set(key, found)
  }
  return found
}

const FIELD_DATE: Intl.DateTimeFormatOptions = { year: 'numeric', month: 'short', day: 'numeric' }
const NUMERIC_DATE: Intl.DateTimeFormatOptions = { year: 'numeric', month: '2-digit', day: '2-digit' }

/** The most characters a locale's short date takes, over every month. */
function longestDate(locale: string): number {
  const named = formatter(locale, FIELD_DATE)
  return Math.max(...Array.from({ length: MONTHS_IN_YEAR }, (_, month) => named.format(new Date(CENTURY, month, 28)).length))
}

const fieldFormats = new Map<string, Intl.DateTimeFormatOptions>()

// A date field is as wide as the English date. A language whose short date is longer ("3 de jun.
// de 2026", "3 черв. 2026 р.") writes it in numbers instead, which the parser reads in its order.
function fieldFormat(locale: string): Intl.DateTimeFormatOptions {
  let found = fieldFormats.get(locale)
  if (!found) {
    found = longestDate(locale) > longestDate('en') ? NUMERIC_DATE : FIELD_DATE
    fieldFormats.set(locale, found)
  }
  return found
}

/** A date as a date field shows it: "Mar 5, 2026", "5 mar 2026", "05.03.2026". */
export function formatDate(value: Date | null, locale: string): string {
  return value ? formatter(locale, fieldFormat(locale)).format(value) : ''
}

/** A date and 24-hour time without the year, for a range's ends: "Mar 5, 14:05". */
export function formatDayTime(value: Date, locale: string): string {
  return formatter(locale, { month: 'short', day: 'numeric', hour: '2-digit', minute: '2-digit', hourCycle: 'h23' }).format(value)
}

/** The date a picker hands on, the same in every language: "2026-03-05". */
export function isoDate(value: Date | null): string {
  if (!value) return ''
  const pad = (n: number) => String(n).padStart(2, '0')
  return `${value.getFullYear()}-${pad(value.getMonth() + 1)}-${pad(value.getDate())}`
}

/** The heading of a month's calendar: "March 2026". */
export function monthName(month: Date, locale: string): string {
  return formatter(locale, { month: 'long', year: 'numeric' }).format(month)
}

// A table, since Firefox does not tell a locale's week through Intl. 0 is Sunday.
const SUNDAY_FIRST = new Set(['en', 'pt-BR'])

/** The day a language's calendar week starts on: 0 for Sunday, 1 for Monday. */
export function firstDayOfWeek(locale: string): number {
  return SUNDAY_FIRST.has(locale) ? 0 : 1
}

/** The calendar's column heads, from the language's first day of the week. */
export function daysForWeek(locale: string): string[] {
  const narrow = formatter(locale, { weekday: 'narrow', timeZone: 'UTC' })
  // 4 January 1970 was a Sunday.
  return Array.from({ length: 7 }, (_, index) => narrow.format(Date.UTC(1970, 0, 4 + (index + firstDayOfWeek(locale)) % 7)))
}

function normalizeWord(word: string, locale: string): string {
  return word.normalize('NFC').toLocaleLowerCase(locale)
}

function words(text: string, locale: string): string[] {
  return (text.match(/[\p{L}\p{M}]+/gu) ?? []).map(word => normalizeWord(word, locale))
}

const readers = new Map<string, DateReader>()

function readerFor(locale: string): DateReader {
  const known = readers.get(locale)
  if (known) return known

  const months = new Map<string, number>()
  const fillers = new Set<string>()
  for (const style of ['short', 'long'] as const) {
    const inDate = formatter(locale, { ...FIELD_DATE, month: style })
    const alone = formatter(locale, { month: style })
    for (let month = 0; month < MONTHS_IN_YEAR; month++) {
      const day = new Date(CENTURY, month, 1)
      for (const part of inDate.formatToParts(day)) {
        if (part.type === 'month') for (const word of words(part.value, locale)) months.set(word, month)
        if (part.type === 'literal') for (const word of words(part.value, locale)) fillers.add(word)
      }
      for (const word of words(alone.format(day), locale)) months.set(word, month)
    }
  }
  // A language that writes its months as numbers ("3月") names none: the word is only a filler.
  if (new Set(months.values()).size < MONTHS_IN_YEAR) {
    for (const word of months.keys()) fillers.add(word)
    months.clear()
  }

  const numericOrder = formatter(locale, { year: 'numeric', month: 'numeric', day: 'numeric' })
    .formatToParts(new Date(CENTURY, 0, 1))
    .map(part => part.type)
    .filter((type): type is DatePart => type === 'year' || type === 'month' || type === 'day')
  const reader = { numericOrder, months, fillers }
  readers.set(locale, reader)
  return reader
}

/** The month a typed word names: its full or short name, or enough of one to tell it from the rest. */
function monthOf(word: string, months: Map<string, number>): number | null {
  const exact = months.get(word)
  if (exact !== undefined) return exact
  const found = new Set([...months].filter(([name]) => name.startsWith(word)).map(([, month]) => month))
  return found.size === 1 ? [...found][0]! : null
}

function validDate(year: number, month: number, day: number): Date | null {
  const date = new Date(year, month, day)
  if (date.getFullYear() !== year || date.getMonth() !== month || date.getDate() !== day) return null
  return date
}

function readNumeric(numbers: string[], order: DatePart[]): Date | null {
  const part = (type: DatePart) => numbers[order.indexOf(type)]!
  const year = part('year')
  // A short year only where it comes last: first, "26/3/5" could as well be a day.
  if (year.length !== YEAR_DIGITS && (year.length !== 2 || order[0] === 'year')) return null
  if (part('month').length > 2 || part('day').length > 2) return null
  return validDate(fullYear(year), Number(part('month')) - 1, Number(part('day')))
}

function readNamed(numbers: string[], month: number): Date | null {
  const year = numbers.find(number => number.length === YEAR_DIGITS)
  const day = numbers.find(number => number.length <= 2)
  return year && day ? validDate(Number(year), month, Number(day)) : null
}

function fullYear(year: string): number {
  return year.length === 2 ? CENTURY + Number(year) : Number(year)
}

/**
 * Reads typed text as a date, or null. Every language reads YYYY-MM-DD; beyond that the text is
 * read as the given locale writes dates: a month by its name, or numbers in the locale's own order,
 * so "5/3/2026" is 3 May in English and 5 March in Italian.
 */
export function parseDate(text: string, locale: string): Date | null {
  const trimmed = text.trim()
  const iso = /^(\d{4})-(\d{1,2})-(\d{1,2})$/.exec(trimmed)
  if (iso) return validDate(Number(iso[1]), Number(iso[2]) - 1, Number(iso[3]))
  // Only digits, letters and the marks a date is written with; "10:30" or "-5" is not one.
  if (!/^[\p{L}\p{M}\d\s.,/-]+$/u.test(trimmed) || /^[-/.,]/.test(trimmed)) return null

  const { numericOrder, months, fillers } = readerFor(locale)
  const numbers = trimmed.match(/\d+/g) ?? []
  const named = words(trimmed, locale).filter(word => !fillers.has(word))
  if (numbers.length === 3 && named.length === 0) return readNumeric(numbers, numericOrder)
  if (numbers.length !== 2 || named.length !== 1) return null

  const month = monthOf(named[0]!, months)
  return month === null ? null : readNamed(numbers, month)
}
