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
import type { ComputedRef } from 'vue'
import { useNow } from '@vueuse/core'
import type { MaybeRefOrGetter } from 'vue'

type TimeInput = string | number | Date

/** What a missing timestamp renders as wherever one is formatted for reading. */
const MISSING = '—'

function isMissing(value: TimeInput | null | undefined): value is null | undefined | '' {
  return value == null || value === ''
}

/**
 * Absolute time contract: the viewer's locale date and time, or the date alone with dateOnly. A
 * missing value (null, undefined or an empty string) renders as an em dash; an unparseable one as
 * the browser's "Invalid Date".
 */
export function formatDateTime(dateVal: TimeInput | null | undefined, options: { dateOnly?: boolean } = {}): string {
  if (isMissing(dateVal)) return MISSING
  const date = new Date(dateVal)
  return options.dateOnly ? date.toLocaleDateString() : date.toLocaleString()
}

export function formatDateTimeWithZone(dateVal: string | number | Date): string {
  return new Date(dateVal).toLocaleString([], {
    year: 'numeric',
    month: 'short',
    day: 'numeric',
    hour: '2-digit',
    minute: '2-digit',
    second: '2-digit',
    timeZoneName: 'short',
  })
}

/**
 * Relative age contract: how long before baseTime the timestamp was, in the largest whole unit.
 * Under a minute it reads "just now" by default; with seconds it counts them instead ("45s ago"),
 * and a timestamp after baseTime then reads as a negative count. A missing timestamp renders as an
 * em dash.
 */
export function formatRelative(
  timestamp: TimeInput | null | undefined,
  baseTime: number | Date = Date.now(),
  options: { seconds?: boolean } = {},
): string {
  if (isMissing(timestamp)) return MISSING
  const diff = new Date(baseTime).getTime() - new Date(timestamp).getTime()
  const secs = Math.floor(diff / 1000)
  const mins = Math.floor(diff / 60_000)
  const hours = Math.floor(diff / 3_600_000)
  const days = Math.floor(diff / 86_400_000)
  if (options.seconds) {
    if (secs < 60) return `${secs}s ago`
  } else if (mins < 1) {
    return 'just now'
  }
  if (mins < 60) return `${mins}m ago`
  if (hours < 24) return `${hours}h ago`
  return `${days}d ago`
}

/**
 * Uptime contract: how long a process has been running since startedAt, as a bare unit count
 * ("45s", "3m", "2h", "5d"). Minutes are the smallest unit unless seconds is set.
 *
 * A missing startedAt renders as an em dash. A startedAt in the future (clock skew between the host
 * and the browser) renders as an em dash too by default; with future: 'minutes' it renders the
 * negative minute count instead ("-1m"), which is what the container card has always shown. An
 * unparseable startedAt renders as "NaNd", or "NaNm" with future: 'minutes'.
 */
export function formatUptime(
  startedAt: TimeInput | null | undefined,
  options: { seconds?: boolean; future?: 'dash' | 'minutes' } = {},
): string {
  if (isMissing(startedAt)) return MISSING
  const ms = Date.now() - new Date(startedAt).getTime()
  if (!(ms >= 0)) {
    if (options.future === 'minutes') return `${Math.floor(ms / 60_000)}m`
    if (ms < 0) return MISSING
  }
  const secs = Math.floor(ms / 1000)
  if (options.seconds && secs < 60) return `${secs}s`
  const mins = Math.floor(ms / 60_000)
  if (mins < 60) return `${mins}m`
  const hours = Math.floor(ms / 3_600_000)
  if (hours < 24) return `${hours}h`
  return `${Math.floor(ms / 86_400_000)}d`
}

export function useDateTime(dateVal: MaybeRefOrGetter<string | number | Date | null | undefined>): ComputedRef<string | null> {
  return computed(() => {
    const val = toValue(dateVal)
    if (!val) return null
    return formatDateTime(val)
  })
}

export function useRelativeTime(timestamp: MaybeRefOrGetter<string | number | Date | null | undefined>): ComputedRef<string | null> {
  const now = useNow({ interval: 60000 })
  return computed(() => {
    const val = toValue(timestamp)
    if (!val) return null
    return formatRelative(val, now.value)
  })
}
