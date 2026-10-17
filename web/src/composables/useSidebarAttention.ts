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

import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { useQuery } from '@tanstack/vue-query'
import { useProblems } from '@/composables/useProblems'
import { useMaintenanceAttention } from '@/composables/useMaintenanceAttention'
import { listWorkloads, workloadKeys } from '@/api/workloads'
import { isAuthRequired } from '@/composables/useConnectionState'

export function useSidebarAttention() {
  const { t } = useI18n()
  const { problems, count: problemCount } = useProblems()
  const { count: maintenanceCount, hasError: maintenanceHasError } = useMaintenanceAttention()

  // The Workloads badge is the server's own count over the whole matching set, not a tally of a
  // loaded page: the list is paginated, and counting what happens to be in hand is how a badge comes
  // to disagree with the chip the operator sees on landing. One row is requested because the counts
  // describe the set, not the page.
  const { data: workloadCounts } = useQuery({
    queryKey: workloadKeys.list({ limit: 1 }),
    queryFn: ({ signal }) => listWorkloads({ limit: 1 }, signal),
    staleTime: 30_000,
  })

  // docs/features/ui/navigation.md, Attention-count badges: exception-first, never inventory. Only
  // these three items carry one — Containers, Resources and Nodes are inventories, Activity is a log,
  // Settings is configuration.
  //
  // Severity follows the same rule everywhere: warn by default, promoted to error when a counted item
  // is itself at error severity.
  //
  // The Workloads count arrives as a bare number, but what it counts is not open to interpretation:
  // the server's needsAttention chip is a failed status or an active rollback, and both are danger
  // everywhere else in the console — StatusBadge renders them that way and the dashboard's own
  // problems projection calls them danger. A warn badge here beside an error badge on Dashboard for
  // the same failure would be the console disagreeing with itself.
  const attention = computed<Record<string, { count: number; error: boolean } | undefined>>(() => {
    const needsAttention = workloadCounts.value?.counts.needsAttention ?? 0

    return {
      dashboard: {
        count: problemCount.value,
        error: problems.value.some((problem) => problem.severity === 'danger'),
      },
      workloads: {
        count: needsAttention,
        error: needsAttention > 0,
      },
      maintenance: {
        count: maintenanceCount.value,
        error: maintenanceHasError.value,
      },
    }
  })

  function badgeFor(routeName: string): { count: number; error: boolean } | null {
    // Counts read before the sign-in was lost describe a session that is gone.
    if (isAuthRequired.value) return null

    const badge = attention.value[routeName]
    // Never a zero badge: the badge exists to say something is wrong, and a 0 says nothing.
    if (!badge || badge.count === 0) return null

    return badge
  }

  // The count belongs in the accessible name, or a screen reader reads the badge as a bare number
  // next to the destination and the operator has to guess what it counts.
  function linkLabel(item: { name: string; routeName: string }): string {
    const badge = badgeFor(item.routeName)
    // Still a name of its own: the rail hides the label from assistive technology with the text.
    if (!badge) return item.name

    // Pluralized: a screen reader reading "Workloads, 1 items need attention" is the kind of detail
    // that makes assistive output sound like a machine reading a template.
    return t(
      'shell.sidebar.attentionAria',
      { name: item.name, count: badge.count },
      badge.count,
    )
  }

  return { badgeFor, linkLabel }
}
