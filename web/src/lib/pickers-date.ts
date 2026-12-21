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

export interface DateRangeValue {
  from: Date | null
  to: Date | null
}

export interface RangePreset {
  key: string
  label: string
  getRange: () => DateRangeValue
  disabled?: boolean
}

// fallow-ignore-next-line complexity
export function toDate(value: Date | string | number | null | undefined): Date | null {
  if (value == null || value === '') return null
  if (value instanceof Date) return Number.isNaN(value.getTime()) ? null : new Date(value)
  const parsed = new Date(value)
  return Number.isNaN(parsed.getTime()) ? null : parsed
}

export function startOfDay(value: Date): Date {
  return new Date(value.getFullYear(), value.getMonth(), value.getDate())
}

function endOfDay(value: Date): Date {
  return new Date(value.getFullYear(), value.getMonth(), value.getDate(), 23, 59, 59, 999)
}

export function addDays(value: Date, days: number): Date {
  const next = new Date(value)
  next.setDate(next.getDate() + days)
  return next
}

export function addMonths(value: Date, months: number): Date {
  return new Date(value.getFullYear(), value.getMonth() + months, 1)
}

// fallow-ignore-next-line complexity
export function isSameDay(a: Date | null | undefined, b: Date | null | undefined): boolean {
  return Boolean(
    a && b && a.getFullYear() === b.getFullYear() && a.getMonth() === b.getMonth() && a.getDate() === b.getDate(),
  )
}

// fallow-ignore-next-line complexity
export function clampDate(value: Date, min?: Date | null, max?: Date | null): Date {
  if (min && value < min) return new Date(min)
  if (max && value > max) return new Date(max)
  return new Date(value)
}

export function monthGrid(month: Date, firstDayOfWeek: number): Date[][] {
  const first = new Date(month.getFullYear(), month.getMonth(), 1)
  const offset = (first.getDay() - firstDayOfWeek + 7) % 7
  const cursor = addDays(first, -offset)
  return Array.from({ length: 6 }, (_, week) => (
    Array.from({ length: 7 }, (_, day) => addDays(cursor, week * 7 + day))
  ))
}

const MINUTE = 60_000
const HOUR = 60 * MINUTE
const DAY = 24 * HOUR

const RELATIVE_PRESETS: Record<string, { ms: number; label: (t: Translate) => string }> = {
  '15m': { ms: 15 * MINUTE, label: t => t('pickers.range.presets.15m') },
  '1h': { ms: HOUR, label: t => t('pickers.range.presets.1h') },
  '6h': { ms: 6 * HOUR, label: t => t('pickers.range.presets.6h') },
  '24h': { ms: DAY, label: t => t('pickers.range.presets.24h') },
  '7d': { ms: 7 * DAY, label: t => t('pickers.range.presets.7d') },
  '30d': { ms: 30 * DAY, label: t => t('pickers.range.presets.30d') },
}

export function resolvePreset(t: Translate, preset: string | RangePreset): RangePreset {
  if (typeof preset !== 'string') return preset
  const relative = RELATIVE_PRESETS[preset]
  if (relative) {
    return {
      key: preset,
      label: relative.label(t),
      getRange: () => ({ from: new Date(Date.now() - relative.ms), to: new Date() }),
    }
  }
  if (preset === 'today') {
    return { key: preset, label: t('pickers.range.presets.today'), getRange: () => ({ from: startOfDay(new Date()), to: new Date() }) }
  }
  if (preset === 'yesterday') {
    return {
      key: preset,
      label: t('pickers.range.presets.yesterday'),
      getRange: () => {
        const yesterday = addDays(new Date(), -1)
        return { from: startOfDay(yesterday), to: endOfDay(yesterday) }
      },
    }
  }
  return { key: preset, label: preset, getRange: () => ({ from: null, to: null }) }
}

/** How long a chosen range is, in its two largest units. */
export function humanDuration(t: Translate, ms: number): string {
  const minutes = Math.max(0, Math.round(ms / MINUTE))
  if (minutes < 60) return t('pickers.range.length.minutes', { n: minutes })
  const hours = Math.floor(minutes / 60)
  if (hours < 48) {
    const m = minutes % 60
    return m ? t('pickers.range.length.hoursMinutes', { h: hours, m }) : t('pickers.range.length.hours', { n: hours })
  }
  const days = Math.floor(hours / 24)
  const h = hours % 24
  return h ? t('pickers.range.length.daysHours', { d: days, h }) : t('pickers.range.length.days', { n: days })
}
