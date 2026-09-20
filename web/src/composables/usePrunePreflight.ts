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

import { computed, toValue, type MaybeRefOrGetter } from 'vue'
import { useI18n } from 'vue-i18n'
import { useQuery } from '@tanstack/vue-query'
import { errorMessage } from '@/api/errors'
import { maintenanceKeys } from '@/api/maintenance'
import { prunePlanForNode } from '@/api/mutations'
import { usePruneCopy } from '@/composables/usePruneCopy'

// How long a node's dry-run plan is trusted as the blast radius of a real prune. Past this, "Run
// prune" asks the agent again before the confirmation opens: the plan describes the node at the
// moment it was taken, and a figure from an hour ago is not what the operator is about to delete.
const PRUNE_PLAN_TTL_MS = 5 * 60_000

/** One line of the run-prune confirmation's blast radius. */
interface PruneWhatWillHappenLine {
  kind: 'info' | 'warning' | 'destructive'
  text: string
}

/**
 * A node's prune preflight: the node-scoped dry-run plan (the single-node sibling of the prune
 * job's own dry run, ui/maintenance.md "Node detail's Prune preview") and the confirmation lines a
 * real prune of that node is described by.
 *
 * The plan dispatches to the admin-only POST /nodes/{id}/prune/plan (server.go's adminRouter
 * group), so the caller's `enabled` must already fold in the admin role and the agent's
 * reachability — the query never fires while it is false. `staleTime: Infinity` means re-showing
 * the preview only re-renders cached data: it never re-dispatches the underlying (audited) agent
 * action just from the user re-opening the same page view.
 *
 * `ensurePlan()` is the freshness contract a real prune confirms against: it reuses the cached plan
 * while it is younger than PRUNE_PLAN_TTL_MS and asks the agent again otherwise. It runs regardless
 * of `enabled`, so the caller gates it on the same role and reachability. A failed plan does not
 * throw; it lands in `prunePlanErrored`, and the confirmation says the plan is unknown.
 */
export function usePrunePreflight(nodeId: MaybeRefOrGetter<string>, enabled: MaybeRefOrGetter<boolean>) {
  const { t } = useI18n()
  const { prunePolicyNote } = usePruneCopy()

  const {
    data: prunePlan,
    isPending: prunePending,
    isError: prunePlanErrored,
    error: prunePlanError,
    dataUpdatedAt,
    refetch: refetchPrunePlan,
  } = useQuery({
    queryKey: computed(() => maintenanceKeys.nodePrunePlan(toValue(nodeId))),
    queryFn: () => prunePlanForNode(toValue(nodeId)),
    enabled: computed(() => toValue(enabled)),
    staleTime: Infinity,
    retry: false,
  })

  // When the plan on screen was taken, or null before the first one arrives.
  const prunePlanAt = computed(() => (prunePlan.value && dataUpdatedAt.value > 0 ? dataUpdatedAt.value : null))

  async function ensurePlan() {
    const takenAt = prunePlanAt.value
    if (takenAt !== null && !prunePlanErrored.value && Date.now() - takenAt < PRUNE_PLAN_TTL_MS) return
    // A plan the page's own query already started is joined rather than cancelled and re-sent:
    // each dispatch is an audited agent action.
    await refetchPrunePlan({ cancelRefetch: false })
  }

  const pruneErrorMsg = computed(() => errorMessage(prunePlanError.value, t('nodes.detail.pruneError')))

  // The plan is a preview and can be stale or absent — the card may never have loaded, or the node
  // may have changed since. Its absence disables nothing: the confirmation says so instead, because
  // refusing to prune because a preview failed would leave the operator with no way to act on a
  // full disk (ui/nodes.md). The plan *is* the target result, with the policy alongside it — one
  // flattened shape, the same one the prune job's own dry run reports per node.
  const pruneWhatWillHappen = computed(() => {
    const lines: PruneWhatWillHappenLine[] = []
    const target = prunePlan.value

    // A failed preview's detail is an error string, not a deletion plan; rendering it as the blast
    // radius would put "agent offline" where "what this will delete" belongs.
    const planned = target?.result !== 'failed' && !!target?.detail

    lines.push({
      kind: 'destructive',
      text: planned
        ? t('nodes.detail.prune.confirm.plan', { detail: target.detail })
        : t('nodes.detail.prune.confirm.planUnknown'),
    })

    if (target?.prunePolicy) {
      lines.push({ kind: 'info', text: prunePolicyNote(target.prunePolicy) })
    }

    lines.push({ kind: 'info', text: t('nodes.detail.prune.confirm.neverTouches') })
    lines.push({ kind: 'info', text: t('nodes.detail.prune.confirm.auditRecorded') })

    return lines
  })

  return {
    prunePlan,
    prunePlanAt,
    prunePending,
    prunePlanErrored,
    pruneErrorMsg,
    refetchPrunePlan,
    ensurePlan,
    pruneWhatWillHappen,
  }
}
