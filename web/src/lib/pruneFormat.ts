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
import { formatFixed, uiLocale } from '@/lib/numberFormat'
import { joinClauses } from '@/lib/punctuation'
import type { Translate } from '@/lib/translate'
import { unitLabels } from '@/lib/units'

const BYTES_UNIT = 1000

// Mirrors internal/maintenance/prune.go formatBytes — decimal (base-1000) units, one decimal
// place above the base unit, so the UI and the backend-formatted TargetResult.detail strings
// never disagree on the same number. Only the decimal mark and the unit are the language's.
export function formatBytes(bytesCount: number, locale: string = uiLocale()): string {
  const units = unitLabels(locale).decimal
  if (bytesCount < BYTES_UNIT) return `${bytesCount} ${units[0]}`
  let value = bytesCount
  let unit = 0
  while (value >= BYTES_UNIT * BYTES_UNIT && unit < units.length - 2) {
    value /= BYTES_UNIT
    unit++
  }
  return `${formatFixed(value / BYTES_UNIT, 1, locale)} ${units[unit + 1]}`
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

// One category of a prune outcome: what it counted and what that frees. A key per category, since
// each message names its own.
function categoryResult(t: Translate, cat: (typeof PRUNE_CATEGORIES)[number], count: number, size: string): string {
  switch (cat) {
    case 'containers': return t('maintenance.prune.result.containers', { count, size })
    case 'networks': return t('maintenance.prune.result.networks', { count, size })
    case 'images': return t('maintenance.prune.result.images', { count, size })
    case 'buildCache': return t('maintenance.prune.result.buildCache', { count, size })
    case 'volumes': return t('maintenance.prune.result.volumes', { count, size })
  }
}

// The per-category summary of a prune outcome, worded from its numbers in the UI's language. The
// controller's own sentence for the same numbers is TargetResult.detail, which is English.
export function formatPruneResultDetail(t: Translate, result: PruneResult | undefined): string {
  const parts = PRUNE_CATEGORIES.filter(cat => result?.[cat]).map((cat) => {
    const entry = result![cat]!
    const part = categoryResult(t, cat, entry.count, formatBytes(entry.spaceReclaimed))
    const kept = entry.protectedSkipped
    return kept ? t('maintenance.prune.result.withProtected', { result: part, n: kept }, kept) : part
  })
  return parts.length ? joinClauses(parts) : t('maintenance.prune.result.nothing')
}
