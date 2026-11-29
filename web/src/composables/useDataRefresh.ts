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

import { computed, onScopeDispose, ref } from 'vue'
import { useEventListener, useIntervalFn } from '@vueuse/core'
import { useI18n } from 'vue-i18n'
import { useQueryClient, type QueryClient } from '@tanstack/vue-query'
import { errorMessage } from '@/api/errors'
import { useToast } from '@/composables/useToast'

const CLOCK_TICK_MS = 20_000

/** When the cache last held a successful read, or null when nothing has loaded yet. */
function lastSuccess(queryClient: QueryClient): number | null {
  const stamps = queryClient.getQueryCache().getAll()
    .filter(query => query.state.status === 'success' && query.state.dataUpdatedAt > 0)
    .map(query => query.state.dataUpdatedAt)

  return stamps.length > 0 ? Math.max(...stamps) : null
}

/**
 * The top bar's manual refresh and the freshness it reports (navigation.md, Refresh).
 *
 * The freshness is the time of the last refresh that succeeded, starting at the first read that
 * did: a console that never loaded anything has no age to show, and a refresh whose reads failed
 * leaves the data exactly as old as it was. invalidateQueries resolves whether its refetches
 * succeeded or not, so the outcome is read back from the cache afterwards.
 */
export function useDataRefresh() {
  const { t } = useI18n()
  const queryClient = useQueryClient()
  const toast = useToast()

  const refreshing = ref(false)
  const lastRefresh = ref<number | null>(lastSuccess(queryClient))
  const clock = ref(Date.now())

  const unsubscribe = queryClient.getQueryCache().subscribe((event) => {
    if (lastRefresh.value !== null || event.type !== 'updated' || event.action.type !== 'success') return
    lastRefresh.value = Date.now()
    clock.value = lastRefresh.value
  })
  onScopeDispose(unsubscribe)

  const { pause: pauseClock, resume: resumeClock } = useIntervalFn(() => {
    clock.value = Date.now()
  }, CLOCK_TICK_MS)

  useEventListener(document, 'visibilitychange', () => {
    if (document.hidden) {
      pauseClock()
    } else {
      clock.value = Date.now()
      resumeClock()
    }
  })

  // One freshness answer for the refresh tooltip and the popover's Cached data line, never two;
  // null until something has loaded.
  const freshness = computed<string | null>(() => {
    if (lastRefresh.value === null) return null
    const s = Math.max(0, Math.round((clock.value - lastRefresh.value) / 1000))
    if (s < 45) return t('connection.freshness.justNow')

    const m = Math.round(s / 60)
    if (m < 60) return t('connection.freshness.minutes', { n: m })

    return t('connection.freshness.hours', { n: Math.round(m / 60) })
  })

  async function refresh(): Promise<void> {
    if (refreshing.value) return
    refreshing.value = true
    const startedAt = Date.now()
    try {
      await queryClient.invalidateQueries()
      const active = queryClient.getQueryCache().findAll({ type: 'active' })
      const failed = active.filter(query => query.state.status === 'error' && query.state.errorUpdatedAt >= startedAt)
      if (failed.length > 0) {
        toast.error(t('toast.data.refreshFailed'), {
          description: t('toast.data.refreshFailedDetail', {
            failed: failed.length,
            total: active.length,
            reason: errorMessage(failed[0]?.state.error, t('toast.data.refreshFailedUnknown')),
          }),
        })
        return
      }
      lastRefresh.value = Date.now()
      clock.value = lastRefresh.value
      toast.success(t('toast.data.refreshed'), { description: t('toast.data.inSync') })
    } finally {
      refreshing.value = false
    }
  }

  return { refreshing, freshness, refresh }
}
