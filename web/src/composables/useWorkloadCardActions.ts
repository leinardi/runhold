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

import { computed, ref, toValue, type MaybeRefOrGetter } from 'vue'
import { useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { actionRoute, workloadActions } from '@/actions/actionDefs'
import type { Workload } from '@/api/workloads'
import { serviceKeys } from '@/api/services'
import { containerKeys } from '@/api/containers'
import { taskKeys } from '@/api/tasks'
import { auditKeys } from '@/api/audit'
import { workloadKeys } from '@/api/workloads'
import { restartService, deleteService, refreshDigest, refreshWorkloadDigest } from '@/api/mutations'
import { refreshGate } from '@/lib/refreshGate'
import { isRolloutMoving, isRolloutPaused } from '@/lib/workloadStatus'
import { useMutateWithFeedback } from '@/composables/useMutateWithFeedback'
import { useSession } from '@/composables/useSession'

// The confirmation a card has open, at most one at a time.
export type WorkloadCardDialog = 'restart' | 'remove' | 'refresh' | 'forceRefresh' | 'composeRefresh'

const restartDef = workloadActions.find((def) => def.id === 'restart')!

// What a workload card's footer and overflow do. Every mutation here is confirmed first, exactly as
// the detail page confirms it: the card is one click from the same Swarm-wide rollout, and an
// operator scanning a grid of cards is the likeliest to click the wrong one.
export function useWorkloadCardActions(workloadSource: MaybeRefOrGetter<Workload>) {
  const { t } = useI18n()
  const router = useRouter()
  const mutateWithFeedback = useMutateWithFeedback()
  const { isAdmin } = useSession()

  const workload = computed(() => toValue(workloadSource))
  const dialog = ref<WorkloadCardDialog | null>(null)

  const isSwarm = computed(() => workload.value.type === 'swarm')

  // A Swarm workload's id is its service id, unchanged — that is what makes the existing service
  // endpoints reachable from here. The other kinds carry an encoded identity no service endpoint
  // understands, which is why their actions are held until the Compose work lands.
  const serviceId = computed(() => (isSwarm.value ? workload.value.id : ''))

  // A rollout moving or paused; Restart and Refresh digest read it through their gates instead.
  const inFlight = computed(() => isRolloutMoving(workload.value.rolloutState) || isRolloutPaused(workload.value.rolloutState))

  // Whether a refresh may be offered, and which operation it would be — decided by the shared gate so
  // the card and the detail page cannot disagree about it.
  const gate = computed(() => refreshGate({
    workload: workload.value,
    isAdmin: isAdmin.value,
    rolloutState: workload.value.rolloutState,
  }))

  function name() {
    return { name: workload.value.name }
  }

  function handleRestart(e: Event) {
    e.stopPropagation()
    // A container-backed workload's restart is its sole container's, which the detail page resolves.
    if (!isSwarm.value) return void router.push(actionRoute(`/workloads/${workload.value.id}`, restartDef))
    dialog.value = 'restart'
  }

  async function confirmRestart() {
    dialog.value = null
    await mutateWithFeedback({
      run: () => restartService(serviceId.value),
      success: () => t('toast.workload.restartStarted', name()),
      successOptions: { actionLabel: t('common.action.viewInActivity'), actionTo: '/activity' },
      invalidate: () => [serviceKeys.detail(serviceId.value), auditKeys.all],
      errorFallback: () => t('toast.workload.restartError', name()),
    })
  }

  async function confirmRemove(override: boolean) {
    dialog.value = null
    await mutateWithFeedback({
      run: () => deleteService(serviceId.value, override),
      success: () => t('toast.workload.removeSuccess', name()),
      successOptions: { actionLabel: t('common.action.viewInActivity'), actionTo: '/activity' },
      invalidate: () => [serviceKeys.all, containerKeys.all, taskKeys.all, auditKeys.all],
      errorFallback: () => t('toast.workload.removeError', name()),
    })
  }

  // force is the policy override, which is deliberately not gated on the refresh gate: the two policy
  // reasons it exists to override are reasons the gate reports as blocking, so consulting it here
  // would disable the override with the very policy it overrides.
  async function confirmRefresh(force: boolean) {
    dialog.value = null
    if (inFlight.value) return
    if (!force && gate.value.blocked) return

    await mutateWithFeedback({
      // Two operations behind one label. A Swarm refresh re-resolves the tag into the service spec
      // Docker then rolls out; a Compose one runs the pinned plugin on the node that owns the project,
      // and its id resolves on no service endpoint at all.
      run: () => (gate.value.kind === 'compose'
        ? refreshWorkloadDigest(workload.value.id)
        : refreshDigest(serviceId.value, force)),
      success: () => t('toast.workload.digestRefresh.success', name()),
      successOptions: { actionLabel: t('common.action.viewInActivity'), actionTo: '/activity' },
      invalidate: () => [
        ...(serviceId.value ? [serviceKeys.detail(serviceId.value)] : []),
        workloadKeys.all,
        auditKeys.all,
      ],
      errorFallback: () => t('toast.workload.digestRefresh.failed', name()),
    })
  }

  // Each kind of refresh has its own preflight: a Compose one shows the command that will run on the
  // operator's node, a Swarm one the digest change and the tasks it rolls.
  function handleRefreshDigest(e: Event) {
    e.stopPropagation()
    dialog.value = gate.value.kind === 'compose' ? 'composeRefresh' : 'refresh'
  }

  function handleForceRefresh(e: Event) {
    e.stopPropagation()
    dialog.value = 'forceRefresh'
  }

  return {
    dialog,
    isSwarm,
    serviceId,
    inFlight,
    gate,
    handleRestart,
    confirmRestart,
    confirmRemove,
    handleRefreshDigest,
    handleForceRefresh,
    confirmRefresh,
  }
}
