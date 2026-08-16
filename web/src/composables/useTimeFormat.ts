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

export function formatDateTime(dateVal: string | number | Date): string {
  return new Date(dateVal).toLocaleString()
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

export function formatRelative(timestamp: number | string | Date, baseTime: number | Date = Date.now()): string {
  const diff = new Date(baseTime).getTime() - new Date(timestamp).getTime()
  const mins = Math.floor(diff / 60_000)
  const hours = Math.floor(diff / 3_600_000)
  const days = Math.floor(diff / 86_400_000)
  if (mins < 1) return 'just now'
  if (mins < 60) return `${mins}m ago`
  if (hours < 24) return `${hours}h ago`
  return `${days}d ago`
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
