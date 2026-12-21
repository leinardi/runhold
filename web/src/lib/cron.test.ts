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
import { describeCron } from './cron'

function worded(locale: 'en' | 'it', expr: string, zone?: string): string {
  return inLocale(locale, () => describeCron(appT, locale, expr, zone))
}

describe('describeCron', () => {
  it.each([
    ['0 4 * * *', 'Daily · 04:00', 'Ogni giorno · 04:00'],
    ['*/15 * * * *', 'Every 15 minutes', 'Ogni 15 minuti'],
    ['*/1 * * * *', 'Every 1 minute', 'Ogni minuto'],
    ['0 */6 * * *', 'Every 6h', 'Ogni 6 ore'],
    ['30 3 * * 0', 'Weekly · Sun 03:30', 'Ogni settimana · dom 03:30'],
    ['30 3 * * 6', 'Weekly · Sat 03:30', 'Ogni settimana · sab 03:30'],
  ])('words %s in the language of the console', (expr, en, it) => {
    expect(worded('en', expr)).toBe(en)
    expect(worded('it', expr)).toBe(it)
  })

  it('marks a time of day with the zone of the schedule', () => {
    expect(worded('en', '0 4 * * *', 'Europe/Berlin')).toBe('Daily · 04:00 Europe/Berlin')
  })

  it('shows an expression it cannot word as it is', () => {
    for (const expr of ['0 4 1 * *', '*/5,30 * * * *', '0 4 * * 7', '@daily']) expect(worded('en', expr)).toBe(expr)
  })
})
