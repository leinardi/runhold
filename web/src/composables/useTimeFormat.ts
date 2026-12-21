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

import { computed, toValue } from 'vue'
import type { ComputedRef, Ref } from 'vue'
import { useIntervalFn, useNow } from '@vueuse/core'
import type { MaybeRefOrGetter } from 'vue'
import { coarseUptime, durationMinutes } from '@/lib/duration'
import { formatDateAs } from '@/lib/dateFormat'
import { i18n } from '@/i18n'

type TimeInput = string | number | Date

/** What a missing timestamp renders as wherever one is formatted for reading. */
const MISSING = '—'

function isMissing(value: TimeInput | null | undefined): value is null | undefined | '' {
  return value == null || value === ''
}

/**
 * Absolute time contract: the date and time to the second, in the viewer's timezone and the UI's
 * locale (never the browser's). A missing value (null, undefined or an empty string) renders as an
 * em dash; an unparseable one as "Invalid Date".
 */
export function formatDateTime(dateVal: TimeInput | null | undefined): string {
  if (isMissing(dateVal)) return MISSING
  return formatDateAs(dateVal, 'dateTime')
}

/**
 * Calendar date contract: the UTC date as YYYY-MM-DD. The date is stated, not localized, so it reads
 * the same in every timezone and locale — a local date would move it a day for a viewer far enough
 * from UTC. A missing value renders as an em dash; an unparseable
 * one as "Invalid Date", as formatDateTime does, rather than letting toISOString throw.
 */
export function formatUtcDate(dateVal: TimeInput | null | undefined): string {
  if (isMissing(dateVal)) return MISSING
  const date = new Date(dateVal)
  if (Number.isNaN(date.getTime())) return String(date)
  return date.toISOString().slice(0, 10)
}

/**
 * Schedule time contract: the UTC date and time to the minute as YYYY-MM-DD HH:MM, for a time a UTC
 * cron schedule yields, printed with its UTC marker beside it. A missing value renders as an em
 * dash; an unparseable one as "Invalid Date", as formatUtcDate does.
 */
export function formatUtcStamp(dateVal: TimeInput | null | undefined): string {
  if (isMissing(dateVal)) return MISSING
  const date = new Date(dateVal)
  if (Number.isNaN(date.getTime())) return String(date)
  return date.toISOString().slice(0, 16).replace('T', ' ')
}

/**
 * Record time contract: the date and time to the minute as YYYY-MM-DD HH:MM in the viewer's
 * timezone, for run records, which are scanned and compared down a column rather than read as an
 * age. A run happened at an instant, so it reads in local time like every other time the console
 * prints (activity-settings.md); only what a UTC schedule yields is stated in UTC. A missing value
 * renders as an em dash; an unparseable one as "Invalid Date", as formatUtcStamp does.
 */
export function formatLocalStamp(dateVal: TimeInput | null | undefined): string {
  if (isMissing(dateVal)) return MISSING
  const date = new Date(dateVal)
  if (Number.isNaN(date.getTime())) return String(date)
  const pad = (n: number) => String(n).padStart(2, '0')
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())} ${pad(date.getHours())}:${pad(date.getMinutes())}`
}

export function formatDateTimeWithZone(dateVal: string | number | Date): string {
  return formatDateAs(dateVal, 'withZone')
}

// A time still to come, as a schedule reads it: "in 12h". Rounded to the nearest unit, so a run due
// in 11h55m reads "in 12h" — the hour it is due in — rather than an hour that has nearly passed.
function formatAhead(ms: number): string {
  const { t } = i18n.global
  const mins = Math.round(ms / 60_000)
  if (mins < 60) return t('common.ahead.minutes', { n: mins })
  const hours = Math.round(ms / 3_600_000)
  if (hours < 24) return t('common.ahead.hours', { n: hours })
  return t('common.ahead.days', { n: Math.round(ms / 86_400_000) })
}

/**
 * Relative age contract: how long before baseTime the timestamp was, in the largest whole unit.
 * Under a minute it reads "now" by default, as CLDR (Intl.RelativeTimeFormat) words a zero offset; with seconds it counts them instead ("45s ago"),
 * still "now" under one second, and a timestamp after baseTime then reads as a negative count. Without seconds, a timestamp a
 * minute or more after baseTime reads as the time still to come ("in 12h"). Every wording is the UI's
 * language (common.ago, as formatAhead reads common.ahead). A missing timestamp renders as an em
 * dash.
 */
export function formatRelative(
  timestamp: TimeInput | null | undefined,
  baseTime: number | Date = Date.now(),
  options: { seconds?: boolean } = {},
): string {
  if (isMissing(timestamp)) return MISSING
  const { t } = i18n.global
  const diff = new Date(baseTime).getTime() - new Date(timestamp).getTime()
  const secs = Math.floor(diff / 1000)
  const mins = Math.floor(diff / 60_000)
  const hours = Math.floor(diff / 3_600_000)
  const days = Math.floor(diff / 86_400_000)
  if (options.seconds) {
    if (secs === 0) return t('common.ago.now')
    if (secs < 60) return t('common.ago.seconds', { n: secs })
  } else if (diff <= -60_000) {
    return formatAhead(-diff)
  } else if (mins < 1) {
    return t('common.ago.now')
  }
  if (mins < 60) return t('common.ago.minutes', { n: mins })
  if (hours < 24) return t('common.ago.hours', { n: hours })
  return t('common.ago.days', { n: days })
}

/**
 * Uptime contract: how long a process has been running since startedAt, as a bare unit count
 * ("45s", "3m", "2h", "5d"). Minutes are the smallest unit unless seconds is set.
 *
 * The age is taken at `now`, the current time unless given: a view that shows it live passes its
 * ticking clock (useNowTick), or the age stays what it was when the view last rendered.
 *
 * A missing startedAt renders as an em dash. A startedAt in the future (clock skew between the host
 * and the browser) renders as an em dash too by default; with future: 'minutes' it renders the
 * negative minute count instead ("-1m"), which is what the container card has always shown. An
 * unparseable startedAt renders as "NaNd", or "NaNm" with future: 'minutes'.
 */
export function formatUptime(
  startedAt: TimeInput | null | undefined,
  options: { seconds?: boolean; future?: 'dash' | 'minutes'; now?: number | Date } = {},
): string {
  if (isMissing(startedAt)) return MISSING
  const ms = new Date(options.now ?? Date.now()).getTime() - new Date(startedAt).getTime()
  if (!(ms >= 0)) {
    if (options.future === 'minutes') return durationMinutes(Math.floor(ms / 60_000))
    if (ms < 0) return MISSING
  }

  return coarseUptime(ms, { seconds: options.seconds })
}

export function useDateTime(dateVal: MaybeRefOrGetter<string | number | Date | null | undefined>): ComputedRef<string | null> {
  return computed(() => {
    const val = toValue(dateVal)
    if (!val) return null
    return formatDateTime(val)
  })
}

/**
 * The current time, ticking at the smallest unit an age is counted in: an age counted in seconds has
 * to move every second, or it reads one stale for a minute.
 */
export function useNowTick(options: { seconds?: boolean } = {}): Ref<Date> {
  return useNow({ scheduler: (cb) => useIntervalFn(cb, options.seconds ? 1000 : 60000) })
}

export function useRelativeTime(
  timestamp: MaybeRefOrGetter<string | number | Date | null | undefined>,
  options: { seconds?: boolean } = {},
): ComputedRef<string | null> {
  const now = useNowTick(options)
  return computed(() => {
    const val = toValue(timestamp)
    if (!val) return null
    return formatRelative(val, now.value, options)
  })
}
