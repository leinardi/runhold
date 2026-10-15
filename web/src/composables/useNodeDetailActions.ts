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

import { computed, ref, toValue, type MaybeRefOrGetter, type Ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import { returnToList } from '@/router/listReturn'
import type { Node } from '@/api/nodes'
import { nodeKeys } from '@/api/nodes'
import { auditKeys } from '@/api/audit'
import { maintenanceKeys } from '@/api/maintenance'
import { pruneNode } from '@/api/mutations'
import { useDeepLinkActions } from '@/composables/useDeepLinkActions'
import { useMutateWithFeedback } from '@/composables/useMutateWithFeedback'
import { usePrunePreflight } from '@/composables/usePrunePreflight'
import { useSession } from '@/composables/useSession'

/**
 * What each node action does, and whether it may be taken at all.
 *
 * The prune preview and the prune run share one preflight: the confirmation's blast radius is the
 * same dry-run plan the preview card renders, so asking the agent twice for the same answer would
 * both cost a dispatch and let the two disagree.
 */
export function useNodeDetailActions(input: {
  nodeId: MaybeRefOrGetter<string>
  node: Ref<Node | undefined>
  isOffline: Ref<boolean>
}) {
  const { t } = useI18n()
  const router = useRouter()
  const { isAdmin } = useSession()
  const { watchQueryAction } = useDeepLinkActions()
  const mutateWithFeedback = useMutateWithFeedback()
  const id = computed(() => toValue(input.nodeId))

  // A prune preview is a dry run against the engine, not a disclosure: nothing asks the agent for
  // one until the operator does, from the card's own button, the action bar, or a ?preview=prune
  // link.
  const pruneRequested = ref(false)

  // Node-scoped prune preview dispatches to an admin-only endpoint (server.go's adminRouter
  // group) — these computeds, not a raw `isAdmin` read in a template.
  const pruneNotAdmin = computed(() => !isAdmin.value)
  const canPreviewPrune = computed(() => !!input.node.value && !input.isOffline.value && isAdmin.value)

  // Node-scoped prune preview — the single-node sibling of the prune job's own dry run
  // (ui/maintenance.md "Node detail's Prune preview"). The plan dispatches to the admin-only
  // POST /nodes/{id}/prune/plan, so it only runs once requested, and never for a viewer or an
  // unreachable agent.
  const preflight = usePrunePreflight(id, () => pruneRequested.value && canPreviewPrune.value)

  function runPrunePreview() {
    if (!canPreviewPrune.value) return
    pruneRequested.value = true
  }

  // Command palette deep link (?preview=prune) — runs the same preview the card's own button does
  // (command-search.md's "prune preview castor" example). It is gated on isAdmin too: a pasted or
  // bookmarked link must not trigger an admin-only dispatch for a viewer.
  watchQueryAction(
    'preview',
    (raw) => (raw === 'prune' ? 'prune' : null),
    () => !!input.node.value && isAdmin.value,
    () => {
      runPrunePreview()
    },
  )

  // Run prune — the node-scoped sibling of the prune job's manual trigger, behind the same
  // blast-radius confirmation.
  const showRunPruneConfirm = ref(false)
  const pruneRunning = ref(false)

  // Each reason names the action the operator is hovering, and the one that applies: an unreachable
  // agent, the admin role this action needs, or a prune already on its way.
  const runPruneDisabledReason = computed(() => {
    if (input.isOffline.value) return t('nodes.detail.action.actionsOfflineTitle')
    if (pruneNotAdmin.value) return t('nodes.detail.prune.adminOnly')

    return t('nodes.detail.prune.inProgress')
  })

  // The confirmation's blast radius is this node's dry-run plan, so one is fetched first unless the
  // cached plan is still fresh. A failed plan still opens the dialog, which then says the plan is
  // unknown — a failed preview must not stop an operator from acting on a full disk.
  async function openRunPrune() {
    if (!canPreviewPrune.value) return
    pruneRequested.value = true
    await preflight.ensurePlan()
    showRunPruneConfirm.value = true
  }

  async function confirmRunPrune(override: boolean) {
    showRunPruneConfirm.value = false
    await mutateWithFeedback({
      run: () => pruneNode(id.value, override),
      pending: pruneRunning,
      success: () => t('toast.node.pruneStarted', { name: input.node.value?.hostname ?? id.value }),
      successOptions: { actionLabel: t('common.action.viewInActivity'), actionTo: '/activity' },
      // The run lands in the same history as a scheduled prune, and the space it frees changes this
      // node's own telemetry — both are read from caches this page and the dashboard share.
      //
      // The run *list* is refreshed, not maintenanceKeys.all: the node's prune preview hangs off the
      // same prefix, and invalidating it here would re-dispatch a preview to the agent while the
      // real prune is still running, rendering a mid-prune snapshot as the plan.
      invalidate: () => [maintenanceKeys.runs(), maintenanceKeys.jobs(), auditKeys.all, nodeKeys.all],
      errorFallback: () => t('nodes.detail.prune.failed'),
    })
  }

  function openWorkload(workloadId: string) {
    router.push(`/workloads/${workloadId}`)
  }

  // A fresh list scoped to this node, not the containers list as it was last left.
  function viewContainers() {
    router.push({ path: '/containers', query: { node: id.value } })
  }

  function back() {
    void returnToList(router, 'nodes', '/nodes')
  }

  return {
    isAdmin,
    pruneRequested,
    pruneNotAdmin,
    pruneRunning,
    runPruneDisabledReason,
    runPrunePreview,
    openRunPrune,
    confirmRunPrune,
    showRunPruneConfirm,
    openWorkload,
    viewContainers,
    back,
    prunePlan: preflight.prunePlan,
    prunePlanAt: preflight.prunePlanAt,
    prunePending: preflight.prunePending,
    prunePlanErrored: preflight.prunePlanErrored,
    pruneErrorMsg: preflight.pruneErrorMsg,
    refetchPrunePlan: preflight.refetchPrunePlan,
    pruneWhatWillHappen: preflight.pruneWhatWillHappen,
  }
}
