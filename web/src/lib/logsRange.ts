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

import type { DateRangeValue } from '@/lib/pickers'

type Translate = (key: string) => string

function shortDateTime(value: Date): string {
  return value.toLocaleString([], {
    day: 'numeric',
    hour: '2-digit',
    minute: '2-digit',
    month: 'short',
  })
}

// What the Logs stream header calls a committed range: a preset by its name, a custom window by its
// two ends, and no window at all as all time.
export function describeLogsRange(value: DateRangeValue | null, presetKey: string | null, t: Translate): string {
  if (!value?.from || !value.to) return t('drawer.range.allTime')
  const presetLabels: Record<string, string> = {
    '15m': t('drawer.range.preset15m'),
    '1h': t('drawer.range.preset1h'),
    '6h': t('drawer.range.preset6h'),
    '24h': t('drawer.range.preset24h'),
    '7d': t('drawer.range.preset7d'),
  }

  return presetKey && presetLabels[presetKey]
    ? presetLabels[presetKey]
    : `${shortDateTime(value.from)} -> ${shortDateTime(value.to)}`
}

// The since/until a Logs stream asks for. A relative preset followed live has no end: it means "from
// N ago, and keep following", and an until of the moment the stream started would have Docker close
// a followed stream as soon as it caught up. A custom window keeps its fixed end even while live,
// and with Live tail off every window is bounded.
export function logsWindow(
  range: DateRangeValue | null,
  presetKey: string | null,
  live: boolean,
): { since?: string; until?: string } {
  const window: { since?: string; until?: string } = {}
  if (range?.from) window.since = range.from.toISOString()
  if (range?.to && (!live || !presetKey)) window.until = range.to.toISOString()
  return window
}
