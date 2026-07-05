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

import type { MaintenanceRun, PrunePolicy, PruneResult, TargetResult } from '@/api/maintenance'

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

const PRUNE_CATEGORIES = ['containers', 'networks', 'images', 'buildCache', 'volumes'] as const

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

function totalReclaimed(result: PruneResult): number {
  return PRUNE_CATEGORIES.reduce((sum, cat) => sum + (result[cat]?.spaceReclaimed ?? 0), 0)
}

const CATEGORY_LABEL: Record<(typeof PRUNE_CATEGORIES)[number], string> = {
  containers: 'stopped containers',
  networks: 'unused networks',
  images: 'unused images',
  buildCache: 'build cache',
  volumes: 'unused volumes',
}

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

// The dry-run preflight's headline — names the blast radius precisely before anything runs
// (maintenance.md §Dry run: "Would delete 11 stopped containers, 34 dangling images, and
// 1.8 GB of build cache across castor, pollux, and rhea · ~11.1 GB reclaimable · helios
// skipped: agent offline.").
export function pruneBlastHeadline(run: MaintenanceRun): string {
  const targets = run.targets ?? []
  const agg = aggregatePruneResult(targets)
  const parts = PRUNE_CATEGORIES.filter(cat => agg[cat] && agg[cat]!.count > 0).map((cat) => {
    const cnt = agg[cat]!
    return cat === 'buildCache' ? `${formatBytes(cnt.spaceReclaimed)} of build cache` : `${cnt.count} ${CATEGORY_LABEL[cat]}`
  })

  const wouldNodes = targets.filter(t => t.result === 'would_prune').map(t => t.service)
  const unreachable = targets.filter(t => t.result === 'failed' || t.result === 'skipped').map(t => t.service)

  if (parts.length === 0) {
    return unreachable.length > 0
      ? `Nothing to prune · ${unreachable.join(', ')} skipped: agent offline`
      : 'Nothing to prune on any targeted node.'
  }

  let headline = `Would delete ${parts.join(', ') || 'nothing'}`
  if (wouldNodes.length > 0) headline += ` across ${wouldNodes.join(', ')}`
  headline += ` · ~${formatBytes(totalReclaimed(agg))} reclaimable`
  if (unreachable.length > 0) headline += ` · ${unreachable.join(', ')} skipped: agent offline`
  return headline
}

// The policy line under the headline — operators audit the filter, not just the outcome
// (maintenance.md §10.6: label/age filters must be visible in the preview).
export function prunePolicyNote(policy: PrunePolicy): string {
  const age = policy.until ? `unused ≥ ${policy.until}` : 'no age filter'
  const volumes = policy.volumes ? 'named volumes included' : 'named volumes excluded'
  const images = policy.allImages ? 'all unused images' : 'dangling images only'
  return `Policy: only objects ${age} · ${volumes} · ${images}`
}
