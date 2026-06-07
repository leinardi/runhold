import { computed, toValue } from 'vue'
import type { ComputedRef } from 'vue'
import { useNow } from '@vueuse/core'
import type { MaybeRefOrGetter } from 'vue'

export function formatDateTime(dateVal: string | number | Date): string {
  return new Date(dateVal).toLocaleString()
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
