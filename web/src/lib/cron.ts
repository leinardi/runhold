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

// Best-effort human description of a 5-field standard cron expression. Falls back to the raw
// expression for anything beyond the common daily/hourly/interval shapes. A time of day is the
// schedule's zone's (maintenance.timezone), and is marked with it when the job names one, so it
// never reads as the viewer's local time beside run times that are (QA-205).
// fallow-ignore-next-line complexity
export function describeCron(expr: string, zone?: string | null): string {
  const fields = expr.trim().split(/\s+/)
  if (fields.length !== 5) return expr

  const [minute, hour, dom, month, dow] = fields as [string, string, string, string, string]

  if (dom === '*' && month === '*' && dow === '*') {
    if (/^\d+$/.test(minute) && /^\d+$/.test(hour)) {
      return `Daily · ${clock(hour, minute, zone)}`
    }
    if (minute.startsWith('*/') && hour === '*') {
      return `Every ${minute.slice(2)} minutes`
    }
    if (minute === '0' && hour.startsWith('*/')) {
      return `Every ${hour.slice(2)}h`
    }
  }

  if (/^\d+$/.test(minute) && /^\d+$/.test(hour) && dom === '*' && month === '*' && /^\d+$/.test(dow)) {
    const days = ['Sun', 'Mon', 'Tue', 'Wed', 'Thu', 'Fri', 'Sat']
    const dayName = days[Number(dow)] ?? dow
    return `Weekly · ${dayName} ${clock(hour, minute, zone)}`
  }

  return expr
}

function clock(hour: string, minute: string, zone?: string | null): string {
  const time = `${hour.padStart(2, '0')}:${minute.padStart(2, '0')}`
  return zone ? `${time} ${zone}` : time
}
