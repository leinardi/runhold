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
import { containerKeys } from '@/api/containers'
import { deleteContainer, restartContainer, stopContainer } from '@/api/mutations'
import { useActionGate } from '@/composables/useActionGate'
import { useCopyId } from '@/composables/useCopyId'
import { useDeepLinkActions } from '@/composables/useDeepLinkActions'
import { useMutateWithFeedback } from '@/composables/useMutateWithFeedback'
import { openRuntimePanel } from '@/composables/useRuntimePanel'
import type { RuntimeTab } from '@/lib/runtimePanelTarget'
import { useSession } from '@/composables/useSession'
import { useShortcutContext } from '@/composables/useShortcutContext'
import {
  containerActions,
  type ActionReasonCode,
  type ContainerActionCtx,
  type ContainerActionTarget,
} from '@/actions/actionDefs'
import type { ActionState } from '@/composables/useWorkloadActionReasons'
import type { useContainerDetailQueries } from '@/composables/useContainerDetailQueries'

/** The states the action bar, the overflow menu, the shortcuts and the deep links all read. */
export interface ContainerActionStates {
  logs: ActionState
  terminal: ActionState
  restart: ActionState
  stop: ActionState
  remove: ActionState
}

/**
 * Every action the container detail page offers: whether it may be taken, why not, and what it does.
 *
 * Each gate is sourced from the shared action def (actions/actionDefs.ts) rather than written out
 * here, so this page, the container card and the command palette cannot disagree about when a
 * viewer or an unreachable agent blocks something. The letter shortcuts and the `?confirm=` and
 * `?runtime=` deep links read the same states, so no trigger can dispatch what the bar refuses.
 */
export function useContainerDetailActions(
  queries: ReturnType<typeof useContainerDetailQueries>,
  containerId: MaybeRefOrGetter<string>,
) {
  const { container, isOffline, isRunning, isLive, hasEnded } = queries

  const id = computed(() => toValue(containerId))
  const router = useRouter()
  const { t } = useI18n()
  const { isAdmin } = useSession()
  const copyId = useCopyId()
  const mutateWithFeedback = useMutateWithFeedback()
  const { watchConfirmAction, watchRuntimeAction } = useDeepLinkActions()

  const showRestartConfirm = ref(false)
  const showStopConfirm = ref(false)
  const showRemoveConfirm = ref(false)
  const actionPending = ref(false)

  // This container in the runtime panel, on the tab the trigger asked for.
  function openRuntime(tab: RuntimeTab) {
    const current = container.value
    if (!current) return

    openRuntimePanel({
      kind: 'runtime',
      targetType: 'container',
      targetId: current.containerId,
      title: current.name,
      subtitle: current.imageRef,
      tab,
    })
  }

  function actionCtx(): ContainerActionCtx {
    return { isBlocked: isOffline.value, isAdmin: isAdmin.value, isRunning: isRunning.value, isLive: isLive.value, hasEnded: hasEnded.value, isPaused: container.value?.status.toLowerCase() === 'paused' }
  }

  function actionTarget(): ContainerActionTarget {
    return { containerId: id.value, name: container.value?.name ?? '' }
  }

  // Sourced from the shared def like every other action here, so the terminal cannot be offered on
  // this page while the palette and the card refuse it.
  const actionGate = useActionGate(containerActions, actionTarget, actionCtx)
  const { blocked: terminalDisabled, reason: terminalReason } = actionGate('terminal', (code) => {
    if (code === 'controllerUnreachable') {
      return t('containers.detail.actionReason.controllerUnreachable')
    }
    if (code === 'agentOffline') return t('containers.detail.actionReason.agentOffline')
    if (code === 'adminOnly') return t('common.adminRequired')
    if (code === 'paused') return t('containers.detail.actionReason.paused')

    return t('containers.detail.actionReason.notRunning')
  })

  // Restart/stop/remove dispatch to admin-only endpoints (server.go's adminRouter group) — gating
  // sourced from the shared action def so the bar and the command palette never drift on when a
  // viewer is blocked. One mapper, so the three always say why in the same words (QA-88).
  function mutationReason(code: ActionReasonCode | undefined): string | undefined {
    if (code === 'controllerUnreachable') {
      return t('containers.detail.actionReason.controllerUnreachable')
    }
    if (code === 'agentOffline') return t('containers.detail.actionReason.agentOffline')
    if (code === 'adminOnly') return t('common.adminRequired')

    return undefined
  }

  const { blocked: restartGateBlocked, reason: restartReason } = actionGate('restart', mutationReason)
  const restartBlocked = computed(() => restartGateBlocked.value || actionPending.value)

  // A stopped container's Stop says why it is unavailable, as Terminal beside it does (QA-161); one
  // that never started is not running rather than already stopped.
  const { blocked: stopGateBlocked, reason: stopReason } = actionGate('stop', (code) => {
    if (code === 'alreadyStopped') return t('containers.detail.actionReason.alreadyStopped')
    if (code === 'notRunning') return t('containers.detail.actionReason.notRunning')

    return mutationReason(code)
  })
  const stopBlocked = computed(() => stopGateBlocked.value || actionPending.value)

  // The protect label is deliberately not part of this. Since v0.6 an admin may override it, with an
  // audited prune.protect_override event, and the decision belongs in the preflight where they can
  // read what they are overriding. A viewer is already blocked by the shared remove gate.
  const { blocked: removeBlocked, reason: removeReason } = actionGate('remove', mutationReason)

  const actionStates = computed((): ContainerActionStates => ({
    logs: { disabled: isOffline.value, reason: t('containers.detail.actionReason.agentOffline') },
    terminal: { disabled: terminalDisabled.value, reason: terminalReason.value },
    restart: { disabled: restartBlocked.value, reason: restartReason.value },
    stop: { disabled: stopBlocked.value, reason: stopReason.value },
    remove: { disabled: removeBlocked.value, reason: removeReason.value },
  }))

  // The name a toast gives the container, read when the toast is shown.
  function toastName() {
    return { name: container.value?.name ?? id.value }
  }

  async function confirmRestart() {
    showRestartConfirm.value = false
    await mutateWithFeedback({
      run: () => restartContainer(id.value),
      pending: actionPending,
      success: () => t('toast.container.restartStarted', toastName()),
      successOptions: { actionLabel: t('common.action.viewInActivity'), actionTo: '/activity' },
      invalidate: () => [containerKeys.detail(id.value)],
      errorFallback: () => t('toast.container.restartError', toastName()),
    })
  }

  async function handleStop() {
    showStopConfirm.value = false
    await mutateWithFeedback({
      run: () => stopContainer(id.value),
      pending: actionPending,
      success: () => t('toast.container.stopSuccess', toastName()),
      invalidate: () => [containerKeys.detail(id.value)],
      errorFallback: () => t('toast.container.stopError', toastName()),
    })
  }

  async function handleRemove(override: boolean) {
    showRemoveConfirm.value = false
    await mutateWithFeedback({
      run: () => deleteContainer(id.value, override),
      pending: actionPending,
      success: () => t('toast.container.removeSuccess', toastName()),
      invalidate: () => [containerKeys.all],
      // Back to the list as it was left, not a reset one.
      after: () => returnToList(router, 'containers', '/containers'),
      errorFallback: () => t('toast.container.removeError', toastName()),
    })
  }

  async function handleCopyId() {
    if (!container.value) return
    await copyId(container.value.containerId, t('detail.copied'))
  }

  function openTaskDrawer(taskId: string) {
    openRuntimePanel({ kind: 'runtime', targetType: 'task', targetId: taskId, title: taskId, tab: 'inspect' })
  }

  // Command palette / notifier deep links (?confirm=…) — open the same confirmation surface as the
  // action bar buttons, never execute directly (command-search.md). Every confirm action on this
  // page (restart/stop/remove) dispatches to an admin-only endpoint (server.go's adminRouter group),
  // so the whole watch is gated on isAdmin — a pasted or bookmarked link must not open a
  // confirmation a viewer's Confirm click would just 403 on.
  watchConfirmAction(['restart', 'stop', 'remove'], () => !!container.value && isAdmin.value, (action) => {
    if (action === 'restart' && !isOffline.value) showRestartConfirm.value = true
    if (action === 'stop' && !isOffline.value && isLive.value) showStopConfirm.value = true
    if (action === 'remove') showRemoveConfirm.value = true
  })

  // Command palette deep link (?runtime=…) — opens the same panel tab the action bar buttons open.
  watchRuntimeAction(() => !!container.value, (tab) => {
    if (tab === 'terminal' && terminalDisabled.value) return
    if (tab === 'logs' && isOffline.value) return
    openRuntime(tab)
  })

  // The letter shortcuts for this container (docs/features/ui/keyboard-shortcuts.md). Bound rather
  // than registered once: an action that is blocked — agent offline, viewer role, a stopped
  // container — is left out entirely, and that changes while the page is open.
  //
  // R and X open their confirmation rather than dispatching. A keystroke is easy to fire by
  // accident, and these restart and delete things; the deep-link path already treats a non-pointer
  // trigger this way (command-search.md), and a shortcut is the same kind of trigger. There is no
  // letter for Stop: keyboard-shortcuts.md defines six, and none of them is stop.
  useShortcutContext().bindActions(() => ({
    entityType: 'container',
    defs: containerActions,
    actions: {
      ...(isOffline.value ? {} : { L: () => openRuntime('logs') }),
      ...(terminalDisabled.value ? {} : { T: () => openRuntime('terminal') }),
      I: () => openRuntime('inspect'),
      ...(restartBlocked.value ? {} : { R: () => { showRestartConfirm.value = true } }),
      ...(removeBlocked.value ? {} : { X: () => { showRemoveConfirm.value = true } }),
    },
  }))

  return {
    actionStates,
    showRestartConfirm,
    showStopConfirm,
    showRemoveConfirm,
    openRuntime,
    openTaskDrawer,
    confirmRestart,
    handleStop,
    handleRemove,
    handleCopyId,
  }
}
