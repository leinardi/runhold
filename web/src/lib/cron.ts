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

import type { Translate } from '@/lib/translate'

const STEP = /^\*\/\d+$/

// Best-effort human description of a 5-field standard cron expression. Falls back to the raw
// expression for anything beyond the common daily/hourly/interval shapes. A time of day is the
// schedule's zone's (maintenance.timezone), and is marked with it when the job names one, so it
// never reads as the viewer's local time beside run times that are (QA-205).
// fallow-ignore-next-line complexity
export function describeCron(t: Translate, locale: string, expr: string, zone?: string | null): string {
  const fields = expr.trim().split(/\s+/)
  if (fields.length !== 5) return expr

  const [minute, hour, dom, month, dow] = fields as [string, string, string, string, string]

  if (dom === '*' && month === '*' && dow === '*') {
    if (/^\d+$/.test(minute) && /^\d+$/.test(hour)) {
      return t('maintenance.schedule.daily', { time: clock(hour, minute, zone) })
    }
    if (STEP.test(minute) && hour === '*') {
      const n = Number(minute.slice(2))
      return t('maintenance.schedule.everyMinutes', { n }, n)
    }
    if (minute === '0' && STEP.test(hour)) {
      const n = Number(hour.slice(2))
      return t('maintenance.schedule.everyHours', { n }, n)
    }
  }

  if (/^\d+$/.test(minute) && /^\d+$/.test(hour) && dom === '*' && month === '*' && /^[0-6]$/.test(dow)) {
    return t('maintenance.schedule.weekly', { day: weekday(Number(dow), locale), time: clock(hour, minute, zone) })
  }

  return expr
}

// Cron counts the week from Sunday as 0; 4 January 1970 was one.
function weekday(day: number, locale: string): string {
  return new Intl.DateTimeFormat(locale, { weekday: 'short', timeZone: 'UTC' }).format(Date.UTC(1970, 0, 4 + day))
}

function clock(hour: string, minute: string, zone?: string | null): string {
  const time = `${hour.padStart(2, '0')}:${minute.padStart(2, '0')}`
  return zone ? `${time} ${zone}` : time
}
