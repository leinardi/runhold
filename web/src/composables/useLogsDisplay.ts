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

import { computed, ref, type MaybeRefOrGetter } from 'vue'
import { useI18n } from 'vue-i18n'
import type { LogLine } from '@/api/logs'
import { useLogLineFormat } from '@/composables/useLogLineFormat'
import { useLogsOrder } from '@/composables/useLogsOrder'
import { logTime, mergeByTime, type LogTime } from '@/lib/logMerge'

/**
 * A received line and its arrival number. The number is the line's identity for rendering: two
 * lines with the same text and timestamp are still two lines, and a line keeps its key when the cap,
 * the search or the order changes which lines are around it.
 */
export interface ShownLogLine {
  line: LogLine
  seq: number
  /** The line's time, parsed once on arrival, by which it is merged in. */
  time: LogTime | null
}

/**
 * The Logs tab's display state: the received lines, and how many of them are shown and how. The
 * stream that feeds them stays with the panel; this is what the operator sets about the view —
 * line cap, timestamps, wrap, search and order — and what follows from it.
 */
export function useLogsDisplay(options: { title: MaybeRefOrGetter<string> }) {
  const { t } = useI18n()

  const lineCap = ref('1000')
  const showTimestamps = ref(true)
  const wrap = ref(false)
  const search = ref('')
  const lines = ref<ShownLogLine[]>([])
  const order = useLogsOrder()

  // Never reset, so a line from a restarted stream can never share a key with one it replaced.
  let nextSeq = 0

  const { formatLogLine, formatLogLinePrefix } = useLogLineFormat({ title: options.title, showTimestamps })

  // Merged in by time, not appended: an aggregate service stream interleaves its tasks' chunks. The
  // cap applies to the merged lines, so it keeps the newest by time rather than by arrival.
  function appendLines(batch: LogLine[]) {
    const arrived = batch.map((line) => ({ line, seq: nextSeq++, time: logTime(line.ts) }))
    lines.value = mergeByTime(lines.value, arrived, (shown) => shown.time)
  }

  function clearLines() {
    lines.value = []
  }

  const visibleLines = computed(() => {
    if (lineCap.value === 'all') return lines.value
    const cap = Number(lineCap.value)
    return Number.isFinite(cap) ? lines.value.slice(-cap) : lines.value
  })

  const filteredLines = computed(() => {
    const query = search.value.trim().toLowerCase()
    if (!query) return visibleLines.value
    return visibleLines.value.filter(({ line }) => formatLogLine(line).toLowerCase().includes(query))
  })

  // The order is display-only: the lines are received, capped and searched oldest first, and only
  // turned around to be shown — so the cap keeps the newest lines whichever way they run.
  const shownLines = computed(() => (
    order.value === 'newest' ? [...filteredLines.value].reverse() : filteredLines.value
  ))

  const orderLabel = computed(() => (
    order.value === 'newest' ? t('drawer.logs.orderNewest') : t('drawer.logs.orderOldest')
  ))

  const capLabel = computed(() => (
    lineCap.value === 'all'
      ? t('drawer.logs.capAll')
      : t('drawer.logs.capLines', { count: lineCap.value }, Number(lineCap.value))
  ))

  // True when the engine may hold more history than the selected tail retrieved — nudges the user
  // toward "All" or a wider range instead of assuming a quiet container.
  const truncated = computed(() => (
    lineCap.value !== 'all' && lines.value.length >= Number(lineCap.value)
  ))

  return {
    lineCap,
    showTimestamps,
    wrap,
    search,
    order,
    shownLines,
    orderLabel,
    capLabel,
    truncated,
    formatLogLinePrefix,
    appendLines,
    clearLines,
  }
}
