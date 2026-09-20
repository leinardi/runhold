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

import type { PruneResult, TargetResult } from '@/api/maintenance'

const BYTES_UNIT = 1000
const UNITS = ['B', 'KB', 'MB', 'GB', 'TB', 'PB', 'EB']

// Mirrors internal/maintenance/prune.go formatBytes — decimal (base-1000) units, one decimal
// place above the base unit, so the UI and the backend-formatted TargetResult.detail strings
// never disagree on the same number.
export function formatBytes(bytesCount: number): string {
  if (bytesCount < BYTES_UNIT) return `${bytesCount} B`
  let value = bytesCount
  let unit = 0
  while (value >= BYTES_UNIT * BYTES_UNIT && unit < UNITS.length - 1) {
    value /= BYTES_UNIT
    unit++
  }
  return `${(value / BYTES_UNIT).toFixed(1)} ${UNITS[unit + 1]}`
}

export const PRUNE_CATEGORIES = ['containers', 'networks', 'images', 'buildCache', 'volumes'] as const

// Sums per-category counts/bytes/protected-skips across every target that reports a prune
// outcome — the cluster-wide numbers behind the dry-run blast-radius headline.
export function aggregatePruneResult(targets: TargetResult[]): PruneResult {
  const agg: PruneResult = {}
  for (const target of targets) {
    const source = target.prune
    if (!source) continue
    for (const cat of PRUNE_CATEGORIES) {
      const part = source[cat]
      if (!part) continue
      const current = agg[cat] ?? { count: 0, spaceReclaimed: 0, protectedSkipped: 0 }
      agg[cat] = {
        count: current.count + part.count,
        spaceReclaimed: current.spaceReclaimed + part.spaceReclaimed,
        protectedSkipped: (current.protectedSkipped ?? 0) + (part.protectedSkipped ?? 0),
      }
    }
  }
  return agg
}

export function totalReclaimed(result: PruneResult): number {
  return PRUNE_CATEGORIES.reduce((sum, cat) => sum + (result[cat]?.spaceReclaimed ?? 0), 0)
}

// The backend's own short labels, not UI copy: formatPruneResultDetail below reproduces a string
// the controller writes, so it is in the controller's words and is deliberately not translated.
const SHORT_CATEGORY_LABEL: Record<(typeof PRUNE_CATEGORIES)[number], string> = {
  containers: 'containers',
  networks: 'networks',
  images: 'images',
  buildCache: 'build cache',
  volumes: 'volumes',
}

// Mirrors internal/maintenance/prune.go formatPruneDetail — the human-readable per-category
// summary carried on TargetResult.detail. Used by demo mode, where fixture data provides the
// structured PruneResult but not always its own pre-authored detail string.
export function formatPruneResultDetail(result: PruneResult | undefined): string {
  const parts = PRUNE_CATEGORIES.filter(cat => result?.[cat]).map((cat) => {
    const entry = result![cat]!
    let part = `${SHORT_CATEGORY_LABEL[cat]}: ${entry.count} (${formatBytes(entry.spaceReclaimed)})`
    if (entry.protectedSkipped) part += `, ${entry.protectedSkipped} protected skipped`
    return part
  })
  return parts.length ? parts.join('; ') : 'nothing to prune'
}
