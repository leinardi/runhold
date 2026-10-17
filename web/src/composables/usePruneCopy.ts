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

import { useI18n } from 'vue-i18n'
import type { MaintenanceRun, PrunePolicy } from '@/api/maintenance'
import {
  PRUNE_CATEGORIES,
  aggregatePruneResult,
  formatBytes,
  totalReclaimed,
} from '@/lib/pruneFormat'

/**
 * The two sentences a prune preview is read through: what it would delete, and the policy that
 * decided so.
 *
 * They were built in `lib/pruneFormat.ts` out of English fragments, which is the one thing a
 * pure module cannot do here — the clause order and the words are the translator's, not the
 * formatter's. The numbers stay there: `formatBytes` mirrors the backend's own formatting and must
 * not drift from it.
 */
export function usePruneCopy() {
  const { t } = useI18n()

  // Written out rather than built from the category name: a key assembled at runtime is invisible
  // to the i18n lint, which is what keeps an unused or missing message from going unnoticed.
  // fallow-ignore-next-line complexity
  function categoryLabel(category: (typeof PRUNE_CATEGORIES)[number], policy: PrunePolicy | null | undefined): string {
    switch (category) {
      case 'containers': return t('maintenance.prune.blast.label.containers')
      case 'networks': return t('maintenance.prune.blast.label.networks')
      // A dangling-only policy deletes untagged layers, not every image no container uses: "unused"
      // would promise a sweep the run does not make.
      case 'images': return policy && !policy.allImages
        ? t('maintenance.prune.blast.label.danglingImages')
        : t('maintenance.prune.blast.label.images')
      case 'buildCache': return t('maintenance.prune.blast.label.buildCache')
      case 'volumes': return t('maintenance.prune.blast.label.volumes')
    }
  }

  /**
   * The dry run's headline, naming the blast radius before anything runs (maintenance.md §Dry run:
   * "Would delete 11 stopped containers, 34 dangling images, and 1.8 GB of build cache across
   * castor, pollux, and rhea · ~11.1 GB reclaimable · helios skipped: agent offline.").
   */
  // fallow-ignore-next-line complexity
  function pruneBlastHeadline(run: MaintenanceRun, policy: PrunePolicy | null | undefined): string {
    const targets = run.targets ?? []
    const totals = aggregatePruneResult(targets)
    const parts = PRUNE_CATEGORIES.filter(cat => totals[cat] && totals[cat].count > 0).map((cat) => {
      const entry = totals[cat]!

      return cat === 'buildCache'
        ? t('maintenance.prune.blast.buildCache', { size: formatBytes(entry.spaceReclaimed) })
        : t('maintenance.prune.blast.category', { count: entry.count, label: categoryLabel(cat, policy) })
    })

    const wouldNodes = targets.filter(target => target.result === 'would_prune').map(target => target.service)
    const skipped = targets
      .filter(target => target.result === 'failed' || target.result === 'skipped')
      .map(target => target.service)

    if (parts.length === 0) {
      return skipped.length > 0
        ? t('maintenance.prune.blast.nothingButSkipped', { nodes: skipped.join(', ') })
        : t('maintenance.prune.blast.nothingAnywhere')
    }

    let headline = t('maintenance.prune.blast.wouldDelete', { parts: parts.join(', ') })
    if (wouldNodes.length > 0) {
      headline = t('maintenance.prune.blast.acrossNodes', { headline, nodes: wouldNodes.join(', ') })
    }
    headline = t('maintenance.prune.blast.reclaimable', { headline, size: formatBytes(totalReclaimed(totals)) })
    if (skipped.length > 0) {
      headline = t('maintenance.prune.blast.skipped', { headline, nodes: skipped.join(', ') })
    }

    return headline
  }

  /**
   * The policy line under the headline — operators audit the filter, not just the outcome
   * (maintenance.md §10.6: label/age filters must be visible in the preview).
   */
  function prunePolicyNote(policy: PrunePolicy): string {
    return t('maintenance.prune.policy.note', {
      age: policy.until
        ? t('maintenance.prune.policy.ageAtLeast', { until: policy.until })
        : t('maintenance.prune.policy.noAgeFilter'),
      volumes: policy.volumes
        ? t('maintenance.prune.policy.volumesIncluded')
        : t('maintenance.prune.policy.volumesExcluded'),
      images: policy.allImages
        ? t('maintenance.prune.policy.allImages')
        : t('maintenance.prune.policy.danglingOnly'),
    })
  }

  return { pruneBlastHeadline, prunePolicyNote }
}
