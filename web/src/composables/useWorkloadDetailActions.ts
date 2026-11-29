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
import { returnToList } from '@/router/listReturn'
import { useI18n } from 'vue-i18n'
import { agentReadKeys } from '@/api/agentReads'
import { auditKeys } from '@/api/audit'
import { serviceKeys } from '@/api/services'
import { workloadKeys } from '@/api/workloads'
import { deleteService, refreshDigest, refreshWorkloadDigest, restartService } from '@/api/mutations'
import { formatRelative } from '@/composables/useTimeFormat'
import { useCopyId } from '@/composables/useCopyId'
import { useDeepLinkActions } from '@/composables/useDeepLinkActions'
import { useMutateWithFeedback } from '@/composables/useMutateWithFeedback'
import { openRuntimePanel } from '@/composables/useRuntimePanel'
import type { RuntimeTab } from '@/lib/runtimePanelTarget'
import { taskLabel } from '@/lib/taskName'
import { useSession } from '@/composables/useSession'
import { useShortcutContext } from '@/composables/useShortcutContext'
import { useWorkloadActionReasons } from '@/composables/useWorkloadActionReasons'
import { workloadActions } from '@/actions/actionDefs'
import type { useWorkloadDetailQueries } from '@/composables/useWorkloadDetailQueries'
import type { Task } from '@/api/tasks'
import type { InstanceAction } from '@/components/detail/InstanceActionDialog.vue'

type ConfirmAction = 'refresh-digest' | 'restart' | 'remove'

/**
 * What the workload detail page's actions do: the confirmation surfaces they open, the mutations
 * they dispatch, the runtime panel they open, and the two triggers that are not clicks — the `?confirm=`
 * and `?runtime=` deep links, and the letter shortcuts.
 *
 * Whether an action may be taken at all is decided next door, in useWorkloadActionReasons, and
 * every trigger here reads that one answer: a shortcut that dispatched something the bar reports as
 * blocked would be a second, invisible action bar.
 */
export function useWorkloadDetailActions(
  queries: ReturnType<typeof useWorkloadDetailQueries>,
  workloadId: MaybeRefOrGetter<string>,
) {
  const { isSwarm, serviceId, workload, service, tasks, containerInstancesPending, soleInstance, inFlight } = queries

  const id = computed(() => toValue(workloadId))
  const router = useRouter()
  const { t } = useI18n()
  const { isAdmin } = useSession()
  const copyId = useCopyId()
  const mutateWithFeedback = useMutateWithFeedback()
  const { watchConfirmAction, watchRuntimeAction } = useDeepLinkActions()

  const showRestartConfirm = ref(false)
  const showRemoveConfirm = ref(false)
  const showRefreshConfirm = ref(false)
  const showComposeRefresh = ref(false)
  const showForceRefreshConfirm = ref(false)
  const actionPending = ref(false)

  const reasons = useWorkloadActionReasons(queries, actionPending)
  const {
    actionStates, blockedReason, isComposeRefresh,
    logsDisabled, terminalDisabled, inspectDisabled,
    restartBlocked, removeBlocked, refreshBlocked, refreshDisabled,
  } = reasons

  // An instance's logs, terminal and inspect are the container's, not the service's: the panel is
  // opened against that container id rather than the workload. The instance rows emit only 'logs'
  // and 'terminal'; 'inspect' arrives from the action bar of a sole-instance workload, which has the
  // same container to show.
  function openInstanceRuntime(payload: { containerId: string; name: string; tab: RuntimeTab }) {
    openRuntimePanel({
      kind: 'runtime',
      targetType: 'container',
      targetId: payload.containerId,
      title: payload.name,
      tab: payload.tab,
    })
  }

  function openRuntime(tab: RuntimeTab) {
    // A container-backed workload with exactly one instance has a runtime target after all, and it
    // is that container — the service panel would have nothing to open. Null for a Swarm workload
    // by construction, so the service path below is untouched.
    const one = soleInstance.value

    if (one) {
      openInstanceRuntime({ containerId: one.containerId, name: one.name.replace(/^\//, ''), tab })

      return
    }

    const current = service.value
    if (!current) return

    openRuntimePanel({
      kind: 'runtime',
      targetType: 'service',
      targetId: current.serviceId,
      title: current.name,
      subtitle: current.imageRef,
      tab,
    })
  }

  // Which confirmation the Refresh digest button opens. Both are dangerous-action preflights; they
  // differ in what they can honestly state, because the two operations differ.
  function openRefreshConfirm() {
    if (isComposeRefresh.value) {
      showComposeRefresh.value = true

      return
    }

    showRefreshConfirm.value = true
  }

  // A task row opens its container's page when it has one, and the task inspector when it does not
  // (a task that never got a container, or whose container is gone).
  function openTaskInstance(task: Task) {
    if (task.containerId) {
      router.push({ name: 'container-detail', params: { containerId: task.containerId } })

      return
    }
    openRuntimePanel({
      kind: 'runtime',
      targetType: 'task',
      targetId: task.taskId,
      title: taskLabel(service.value?.name ?? '', task),
      tab: 'inspect',
    })
  }

  // The name a restart or remove toast gives the service, read when the toast is shown.
  function serviceToastName() {
    return { name: service.value?.name ?? serviceId.value }
  }

  async function handleRestart() {
    if (inFlight.value) return
    await mutateWithFeedback({
      run: () => restartService(serviceId.value),
      pending: actionPending,
      success: () => t('toast.workload.restartStarted', serviceToastName()),
      successOptions: { actionLabel: t('common.action.viewInActivity'), actionTo: '/activity' },
      invalidate: () => [
        serviceKeys.detail(serviceId.value),
        serviceKeys.timeline(serviceId.value),
        auditKeys.all,
      ],
      errorFallback: () => t('toast.workload.restartError', serviceToastName()),
    })
  }

  async function confirmRestart() {
    showRestartConfirm.value = false
    await handleRestart()
  }

  // A Compose or standalone workload's Restart, Stop and Remove are its sole container's: the
  // action bar hands them to that instance's row (InstancesSection), whose confirmation states the
  // Compose recreation warning and offers the protect-label override, so neither is restated here.
  const instanceRequest = ref<{ action: InstanceAction; seq: number } | null>(null)

  function requestInstanceAction(action: InstanceAction) {
    instanceRequest.value = { action, seq: (instanceRequest.value?.seq ?? 0) + 1 }
  }

  // Restart always confirms, from the bar, the keyboard or a deep link (workloads.md: a dangerous
  // action); a Swarm one names the rolling task recreation before it starts.
  function restartWorkload() {
    if (soleInstance.value) requestInstanceAction('restart')
    else showRestartConfirm.value = true
  }

  function removeWorkload() {
    if (soleInstance.value) requestInstanceAction('remove')
    else showRemoveConfirm.value = true
  }

  function stopWorkload() {
    if (soleInstance.value) requestInstanceAction('stop')
  }

  async function handleRemove(override: boolean) {
    showRemoveConfirm.value = false
    await mutateWithFeedback({
      run: () => deleteService(serviceId.value, override),
      pending: actionPending,
      success: () => t('toast.workload.removeSuccess', serviceToastName()),
      invalidate: () => [serviceKeys.all],
      // Back to the list as it was left: the removed workload's row is gone from it, and the
      // operator's search and filters are not.
      after: () => returnToList(router, 'workloads', '/workloads'),
      errorFallback: () => t('toast.workload.removeError', serviceToastName()),
    })
  }

  const refreshName = computed(() => workload.value?.name ?? service.value?.name ?? id.value)

  async function handleRefreshDigest(override = false) {
    if (override) {
      showForceRefreshConfirm.value = false
    } else {
      showRefreshConfirm.value = false
    }
    if (inFlight.value) return
    await mutateWithFeedback({
      // Two operations behind one label: a Swarm refresh re-resolves the tag into the service spec
      // Docker then rolls out, a Compose one runs the pinned plugin on the node that owns the
      // project. A Compose workload's id resolves on no service endpoint, so the branch is not
      // cosmetic.
      run: () => (isComposeRefresh.value
        ? refreshWorkloadDigest(id.value)
        : refreshDigest(serviceId.value, override)),
      pending: actionPending,
      success: () => t('toast.workload.digestRefresh.success', { name: refreshName.value }),
      successOptions: { actionLabel: t('common.action.viewInActivity'), actionTo: '/activity' },
      invalidate: () => [
        // The inspect too: a Swarm refresh rewrites the image in the spec, which is the one kind of
        // change an inspect document reflects. Restart and remove leave the spec alone and do not.
        ...(serviceId.value
          ? [
              serviceKeys.detail(serviceId.value),
              serviceKeys.timeline(serviceId.value),
              agentReadKeys.inspectService(serviceId.value),
            ]
          : []),
        workloadKeys.detail(id.value),
        auditKeys.all,
      ],
      errorFallback: () => t('toast.workload.digestRefresh.failed', { name: refreshName.value }),
    })
  }

  // The Compose confirmation is a separate surface from the Swarm one: what it shows is the exact
  // command the node will run, which the Swarm dialog has no analogue for.
  async function confirmComposeRefresh() {
    showComposeRefresh.value = false
    await handleRefreshDigest(false)
  }

  // The name, as the spec and the prototype offer it: the service's, or a standalone container's.
  // The workload ID is opaque, and the card's overflow already copies it (QA-193).
  async function handleCopyName() {
    const current = workload.value
    if (!current) return
    await copyId(current.name, current.type === 'standalone'
      ? t('toast.workload.containerNameCopied')
      : t('toast.workload.serviceNameCopied'))
  }

  // runhold.prune.protect is the label the backend enforces (internal/labels); any other spelling
  // matches nothing, and the preflight would call a protected service unprotected.
  const isProtected = computed(() => service.value?.labels?.['runhold.prune.protect'] === 'true')
  // The override is admin-only server-side, so only an admin is offered the switch.
  const offersRemoveOverride = computed(() => isProtected.value && isAdmin.value)

  // What the remove preflight names: the tasks desired running with a container, and when the most
  // recent task started. Retention keeps shutdown and replaced tasks for seven days, and counting
  // those would overstate the blast radius beside a node list that names the current ones only.
  const removeTaskCount = computed(() =>
    tasks.value.filter(tk => tk.desiredState === 'running' && tk.containerId).length)

  const removeLastSeen = computed<string | null>(() => {
    const ts = tasks.value.reduce<string | null>(
      (best, tk) => (tk.startedAt && (!best || tk.startedAt > best) ? tk.startedAt : best),
      null,
    )

    return ts ? formatRelative(ts) : null
  })

  // Command palette / notifier deep links (?confirm=…) — open the same confirmation surface as the
  // action bar buttons, never execute directly (command-search.md). Every confirm action on this
  // page (restart/remove/refresh-digest) dispatches to an admin-only endpoint (server.go's
  // adminRouter group), so the whole watch is gated on isAdmin — a pasted or bookmarked link must
  // not open a confirmation a viewer's Confirm click would just 403 on.
  //
  // A deep-linked action opens the same confirmation the action bar would, or nothing at all when
  // that action is unavailable — it never silently degrades into a different one.
  function openDeepLinkedConfirm(action: ConfirmAction) {
    if (action === 'refresh-digest') {
      if (!refreshBlocked.value && !queries.isBlocked.value) openRefreshConfirm()

      return
    }

    if (!service.value) {
      if (action === 'restart' && !restartBlocked.value) requestInstanceAction('restart')
      if (action === 'remove' && !removeBlocked.value) requestInstanceAction('remove')

      return
    }

    if (action === 'restart' && !restartBlocked.value) showRestartConfirm.value = true
    if (action === 'remove') showRemoveConfirm.value = true
  }

  // Ready when everything the handler above reads has arrived: the projection always, and the
  // service as well for a Swarm workload, whose restart, remove and refresh all still read it.
  // Waiting on the service unconditionally would leave a Compose workload's refresh link doing
  // nothing forever, since no service is coming; not waiting on it at all is worse than it looks —
  // the two queries race, and a link that fires first opens nothing while useDeepLinkActions strips
  // the param regardless, so the action is lost with no retry and a reload cannot repeat it.
  watchConfirmAction<ConfirmAction>(
    ['refresh-digest', 'restart', 'remove'],
    () => !!workload.value && (isSwarm.value ? !!service.value : !containerInstancesPending.value) && isAdmin.value,
    openDeepLinkedConfirm,
  )

  // Command palette deep link (?runtime=…) — opens the same panel tab the action bar buttons open.
  //
  // Readiness is per kind, because what the panel opens on differs: a Swarm workload waits for its
  // service, a container-backed one for the list that names its sole instance. Waiting on the
  // service for both left the link permanently unready on a Compose or standalone workload, so it
  // never fired and `?runtime=` sat in the URL doing nothing. Firing early is the opposite hazard: a
  // link that runs is consumed whether or not a guard below turns it away, so both kinds also wait
  // on the projection, which is where the stale flag those guards read comes from.
  watchRuntimeAction(
    () => !!workload.value && (isSwarm.value ? !!service.value : !containerInstancesPending.value),
    (tab) => {
      if (tab === 'terminal' && terminalDisabled.value) return
      if (tab === 'logs' && logsDisabled.value) return
      if (tab === 'inspect' && inspectDisabled.value) return
      openRuntime(tab)
    },
  )

  // The letter shortcuts for this workload (docs/features/ui/keyboard-shortcuts.md). Bound rather
  // than registered once: an action that is blocked — agent offline, viewer role, a refresh already
  // in flight — is left out entirely, and that changes while the page is open, so the binding is
  // re-made whenever the gating does.
  //
  // R, D and X open their confirmation rather than dispatching. A keystroke is easy to fire by
  // accident, and these three restart, re-resolve and delete things; the deep-link path already
  // treats a non-pointer trigger this way (command-search.md: the palette opens the confirmation, it
  // never executes), and the shortcut is the same kind of trigger.
  useShortcutContext().bindActions(() => ({
    entityType: 'workload',
    defs: workloadActions,
    actions: {
      ...(logsDisabled.value ? {} : { L: () => openRuntime('logs') }),
      ...(terminalDisabled.value ? {} : { T: () => openRuntime('terminal') }),
      ...(inspectDisabled.value ? {} : { I: () => openRuntime('inspect') }),
      ...(restartBlocked.value ? {} : { R: restartWorkload }),
      ...(refreshDisabled.value ? {} : { D: openRefreshConfirm }),
      ...(removeBlocked.value ? {} : { X: removeWorkload }),
    },
  }))

  return {
    actionStates,
    blockedReason,
    showRestartConfirm,
    showRemoveConfirm,
    showRefreshConfirm,
    showComposeRefresh,
    showForceRefreshConfirm,
    isProtected,
    offersRemoveOverride,
    removeTaskCount,
    removeLastSeen,
    openRuntime,
    openInstanceRuntime,
    openRefreshConfirm,
    openTaskInstance,
    handleRestart,
    confirmRestart,
    instanceRequest,
    restartWorkload,
    removeWorkload,
    stopWorkload,
    handleRemove,
    handleRefreshDigest,
    confirmComposeRefresh,
    handleCopyName,
  }
}
