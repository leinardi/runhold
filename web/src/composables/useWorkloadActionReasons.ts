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

import { computed, type Ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { refreshGate } from '@/lib/refreshGate'
import { forceRefreshBlockedReason, forceRefreshEligible } from '@/lib/forceRefresh'
import { useActionGate } from '@/composables/useActionGate'
import { useSession } from '@/composables/useSession'
import { workloadActions } from '@/actions/actionDefs'
import type { useWorkloadDetailQueries } from '@/composables/useWorkloadDetailQueries'

/** Whether one action may be taken, and the sentence that says why not. */
export interface ActionState {
  disabled: boolean
  reason?: string
}

/** The states the action bar, the overflow menu, the shortcuts and the deep links all read. */
export interface WorkloadActionStates {
  logs: ActionState
  terminal: ActionState
  restart: ActionState
  refresh: ActionState
  inspect: ActionState
  forceRefresh: ActionState
  remove: ActionState
  stop: ActionState
  /** Force refresh is a Refresh-menu sub-action, offered only for the states it applies to. */
  forceRefreshOffered: boolean
  /** Stop is a container action, offered on a Compose or standalone workload only. */
  stopOffered: boolean
}

/**
 * Why each of the workload detail page's actions is available or not.
 *
 * This is one composable rather than a reason per button because the reasons are shared: six
 * actions are gated on the same reachability answer and four more on the same admin check, and an
 * operator told two different things about one blocked workload has been told nothing. Separated
 * from the handlers next door so that what an action *does* and whether it *may* are not read as
 * one thing — and so each file stays inside the per-file line ceiling.
 */
export function useWorkloadActionReasons(
  queries: ReturnType<typeof useWorkloadDetailQueries>,
  actionPending: Ref<boolean>,
) {
  const {
    isSwarm, containerIdentity, serviceId, workload, service,
    containerInstancesPending, soleInstance, confirmedOffline, reachabilityUnknown,
    isBlocked, reachability, rolloutState,
  } = queries

  const { t } = useI18n()
  const { isAdmin } = useSession()

  // Single source of truth for "why is this action blocked by reachability" text, shared by every
  // action gated on isBlocked (Logs, Terminal, Restart, Refresh, Force Refresh, Remove) so they can
  // never drift on whether a query failure (unknown) vs a confirmed offline agent gets reported to
  // the operator. Empty string when isBlocked is false. confirmedOffline is checked first: a query
  // failure elsewhere on the page is not grounds to walk back a confirmation the backend gave us.
  const blockedReason = computed(() => {
    if (!isBlocked.value) return ''
    if (confirmedOffline.value) return t('workloads.detail.actionReason.agentOffline')

    return reachabilityUnknown.value
      ? t('workloads.detail.actionReason.reachabilityUnknown')
      : t('workloads.detail.actionReason.agentOffline')
  })

  // The same answer in the words each action bar button uses for it: an offline agent says what it
  // takes away (the log stream, the terminal, the runtime actions). It is the first reason given,
  // ahead of anything about the workload's kind, because it is the one that will clear on its own.
  // An unconfirmed reachability keeps its own sentence.
  function offlineReason(kind: 'logs' | 'terminal' | 'runtime'): string {
    if (!confirmedOffline.value && reachabilityUnknown.value) return blockedReason.value
    if (kind === 'logs') return t('workloads.detail.actionReason.agentOfflineLogs')
    if (kind === 'terminal') return t('workloads.detail.actionReason.agentOfflineTerminal')

    return t('workloads.detail.actionReason.agentOfflineRuntime')
  }

  // Logs, Terminal and Inspect are container-scoped endpoints, so they need a target rather than a
  // service id: the Swarm service, or the sole backing container. Why they have none, in one place,
  // so the three can never disagree about it — a list that has not arrived yet is not evidence that
  // the workload has no single instance, and must not be reported as one.
  //
  // `instanceScoped` is the multi-instance copy, which differs per action: the instance rows carry
  // Logs and Terminal, but no Inspect, so Inspect has to send the operator to Container Detail.
  function runtimeTargetReason(instanceScoped: string): string | undefined {
    if (isSwarm.value) return undefined
    // An id that names neither kind resolves to no endpoint at all.
    if (!containerIdentity.value) return t('workloads.detail.actionReason.workloadLevelOnly')
    if (containerInstancesPending.value || !workload.value) {
      return t('workloads.detail.actionReason.notLoaded')
    }
    if (!soleInstance.value) return instanceScoped

    return undefined
  }

  const instanceActionTargetReason = computed(() =>
    runtimeTargetReason(t('workloads.detail.actionReason.useInstanceActions')),
  )
  const inspectTargetReason = computed(() =>
    runtimeTargetReason(t('workloads.detail.actionReason.inspectFromInstance')),
  )

  const logsDisabled = computed(() => !!instanceActionTargetReason.value || isBlocked.value)
  const logsReason = computed(
    () => (isBlocked.value ? offlineReason('logs') : instanceActionTargetReason.value),
  )
  const inspectDisabled = computed(() => !!inspectTargetReason.value)

  // A shell needs a running process to attach to, so the sole instance's own state gates the button
  // the same way the instance row's does.
  const soleInstanceStopped = computed(
    () => !!soleInstance.value && soleInstance.value.status !== 'running',
  )

  // Restart/remove dispatch to admin-only endpoints (server.go's adminRouter group) — gating
  // sourced from the shared action def (actions/actionDefs.ts) so the bar and the command palette
  // never drift on when a viewer is blocked.
  const actionGate = useActionGate(
    workloadActions,
    () => ({ serviceId: serviceId.value, name: service.value?.name ?? '' }),
    () => ({
      isBlocked: isBlocked.value,
      isAdmin: isAdmin.value,
      rolloutState: rolloutState.value,
      replicasRunning: workload.value?.replicasRunning ?? null,
    }),
  )
  // The shared def's answer for a workload with nothing running, so the bar, the card and the
  // palette agree on it. A sole stopped instance says so in its own words first.
  const { reasonCode: terminalCode } = actionGate('terminal')
  const noRunningTask = computed(() => terminalCode.value === 'noRunningTask')

  // Reachability before role, and the same order the instance rows use (InstancesSection's
  // terminalReason): the bar button and the row button are the same container on a sole-instance
  // workload, and the two must not explain one block two ways.
  const terminalDisabled = computed(
    () =>
      !!instanceActionTargetReason.value
      || isBlocked.value
      || !isAdmin.value
      || soleInstanceStopped.value
      || noRunningTask.value,
  )
  const terminalReason = computed(() => {
    if (isBlocked.value) return offlineReason('terminal')
    if (instanceActionTargetReason.value) return instanceActionTargetReason.value
    if (!isAdmin.value) return t('common.adminRequired')
    if (soleInstanceStopped.value) return t('workloads.instances.reason.notRunning')
    if (noRunningTask.value) return t('workloads.detail.actionReason.noRunningTask')

    return ''
  })

  // On a Compose or standalone workload, Restart, Stop and Remove act on the sole backing container
  // through its instance row's confirmation (InstancesSection); with several there is no single
  // target, and the reason sends the operator to the rows. A Swarm service has its service id.
  const { blocked: restartGateBlocked, reason: restartReason } = actionGate('restart', (code) => {
    if (code === 'controllerUnreachable') {
      return t('workloads.detail.actionReason.controllerUnreachable')
    }
    if (code === 'agentOffline') return offlineReason('runtime')
    if (instanceActionTargetReason.value) return instanceActionTargetReason.value
    if (code === 'adminOnly') return t('common.adminRequired')
    if (code === 'updateInFlight') return t('workloads.detail.actionReason.inFlight')
    if (code === 'updatePaused') return t('workloads.detail.actionReason.updatePaused')
    if (code === 'rollbackPaused') return t('workloads.detail.actionReason.rollbackPaused')

    return undefined
  })
  const restartBlocked = computed(
    () => !!instanceActionTargetReason.value || restartGateBlocked.value || actionPending.value,
  )

  const { blocked: removeGateBlocked, reason: removeReason } = actionGate('remove', (code) => {
    if (code === 'controllerUnreachable') {
      return t('workloads.detail.actionReason.controllerUnreachable')
    }
    if (code === 'agentOffline') return blockedReason.value
    if (instanceActionTargetReason.value) return instanceActionTargetReason.value
    if (code === 'adminOnly') return t('common.adminRequired')

    return undefined
  })
  const removeBlocked = computed(() => !!instanceActionTargetReason.value || removeGateBlocked.value)

  // Stop exists only for a container: a Swarm service has no stopped state to put it in. It shares
  // Restart's gate, and a container that is not running has nothing to stop.
  const stopBlocked = computed(() => restartBlocked.value || soleInstanceStopped.value)
  const stopReason = computed(() =>
    restartReason.value ?? (soleInstanceStopped.value ? t('workloads.instances.reason.notRunning') : undefined))

  // Force Refresh has no shared action-def entry (it is a Refresh-menu sub-action, not a top-level
  // workload action), so it reuses the same isBlocked/isAdmin/rollout gate the menu item's
  // :disabled already checks, surfaced here as one reason string for its title tooltip — mirrors
  // restartReason/removeReason so all four reachability-gated actions never disagree on why they
  // are disabled.
  const forceRefreshReasonKey = computed(() => forceRefreshBlockedReason({
    reachability: reachability.value,
    isAdmin: isAdmin.value,
    rolloutState: rolloutState.value,
  }))
  const forceRefreshReason = computed(() =>
    // eslint-disable-next-line @intlify/vue-i18n/no-dynamic-keys -- keys are the literal union in lib/forceRefresh.ts
    forceRefreshReasonKey.value ? t(forceRefreshReasonKey.value) : undefined,
  )

  // Whether the server's refusal is the major and nothing else. The state is read from the workload
  // projection rather than the service, so a Compose workload on major-available is told the same
  // thing a Swarm one is — service.value is null for every non-Swarm kind.
  const majorIsTheOnlyRefusal = computed(() =>
    // A kind with no refresh is refused for that before any policy (QA-98), as derive.go does, so
    // the major is never its reason.
    (workload.value?.type === 'swarm' || workload.value?.type === 'compose')
    && workload.value?.updateState === 'major-available'
    && !workload.value?.stale
    && workload.value?.imageState !== 'mixed',
  )

  // Which refresh operation this workload gets and whether it may be offered — the same gate the
  // workload card runs, so the two surfaces cannot disagree about a refusal or dispatch to different
  // endpoints. Everything after the gate is the Swarm update-state matrix, which has no Compose
  // analogue: a Compose refresh is refused by facts about the node, all of which the server already
  // stated.
  const gate = computed(() => (workload.value
    ? refreshGate({ workload: workload.value, isAdmin: isAdmin.value, rolloutState: rolloutState.value })
    : null))

  /** A Compose refresh runs the pinned plugin on a node; a Swarm one rewrites the service spec. */
  const isComposeRefresh = computed(() => gate.value?.kind === 'compose')

  // fallow-ignore-next-line complexity
  const refreshBlocked = computed(() => {
    // Nothing has been projected yet, so there is nothing to authorize. The action bar this gates is
    // not rendered either, but a deep link can reach the confirmation before the query resolves.
    if (!gate.value) return t('workloads.detail.actionReason.notLoaded')

    switch (gate.value.code) {
      case 'server':
        // The server refuses a major-available workload with a sentence of its own, and the matrix
        // copy says the same thing in the words every disabled-action tooltip uses
        // (ui/actions-and-edge-cases.md), so that one is shown instead. It is the matrix key the
        // plan calls refresh.blocked.majorAvailable, kept under actionReason where every sibling
        // reason lives.
        //
        // Only when the major really is the reason, though: derive.go refuses a mixed or stale
        // workload first, and those refusals clear on their own. Replacing one of them with "already
        // current" would tell an operator nothing is wrong while a node is unreachable.
        return majorIsTheOnlyRefusal.value
          ? t('workloads.detail.actionReason.majorAvailable')
          : gate.value.serverReason
      // refresh-digest dispatches to an admin-only endpoint (server.go's adminRouter group) —
      // without this check the button renders enabled for a viewer, who then gets a 403 on click.
      case 'adminOnly':
        return t('common.adminRequired')
      case 'inFlight':
        return t('workloads.detail.actionReason.inFlight')
      case 'updatePaused':
        return t('workloads.detail.actionReason.refreshUpdatePaused')
      case 'rollbackPaused':
        return t('workloads.detail.actionReason.refreshRollbackPaused')
      case 'noCommand':
        return t('workloads.detail.actionReason.refreshNoCommand')
      case 'unsupportedType':
        return t('workloads.detail.actionReason.workloadLevelOnly')
      default:
        break
    }

    if (isComposeRefresh.value) return null

    return swarmRefreshReason()
  })

  // The Swarm update-state matrix, reached only once the shared gate has had its say.
  // fallow-ignore-next-line complexity
  function swarmRefreshReason(): string | null {
    const state = service.value?.updateState
    if (!state) return t('workloads.detail.actionReason.noCheckYet')
    if (state === 'update-available') return null
    if (state === 'current') return t('workloads.detail.actionReason.alreadyCurrent')
    // Reachable when the two queries behind this page disagree — the workload projection fetched
    // before the release row was written, the service after, which is the straddle the scan run
    // that first detects a major produces. Without this case the state falls through to the
    // registry-error sentence and blames a registry that is working.
    if (state === 'major-available') return t('workloads.detail.actionReason.majorAvailable')
    if (state === 'auth-failed') return t('workloads.detail.actionReason.authFailed')
    // The pin's way out is an override only an admin can make. A viewer never reads it: the shared
    // gate answers the role first (QA-89), so this matrix only ever speaks to an admin.
    if (state === 'semver-pinned' || state === 'monitor') {
      return t('workloads.detail.actionReason.policyPin')
    }
    if (state === 'pinned') return t('workloads.detail.actionReason.digestPinned')

    return t('workloads.detail.actionReason.notOverrideEligible')
  }

  const refreshDisabled = computed(
    () => !!refreshBlocked.value || isBlocked.value || actionPending.value,
  )
  // A viewer's role first, as the card's gate answers it (QA-89): no reason after it is one a viewer
  // can act on. Then a kind with no refresh, as the server answers it (QA-98): no agent coming back
  // and no policy lifted would make one possible. Then offline, then a monitor-only policy — which
  // says why Runhold will not act whatever else is true of the workload — then whatever the gate
  // refused for.
  const refreshReason = computed(() => {
    if (gate.value?.code === 'adminOnly' || gate.value?.kind === null) return refreshBlocked.value ?? undefined
    if (isBlocked.value) return offlineReason('runtime')
    if (workload.value?.updateState === 'monitor') return t('workloads.detail.actionReason.monitorOnly')

    return refreshBlocked.value ?? undefined
  })

  const actionStates = computed((): WorkloadActionStates => ({
    logs: { disabled: logsDisabled.value, reason: logsReason.value },
    terminal: { disabled: terminalDisabled.value, reason: terminalReason.value },
    restart: { disabled: restartBlocked.value, reason: restartReason.value },
    refresh: { disabled: refreshDisabled.value, reason: refreshReason.value },
    inspect: { disabled: inspectDisabled.value, reason: inspectTargetReason.value },
    forceRefresh: {
      disabled: forceRefreshReasonKey.value !== null || actionPending.value,
      reason: forceRefreshReason.value,
    },
    remove: { disabled: removeBlocked.value, reason: removeReason.value },
    stop: { disabled: stopBlocked.value, reason: stopReason.value },
    stopOffered: !isSwarm.value,
    // The same predicate as the card overflow (lib/forceRefresh.ts), read off the projection both
    // surfaces render from, so the two never offer the override for different states.
    forceRefreshOffered: forceRefreshEligible(workload.value),
  }))

  return {
    actionStates,
    blockedReason,
    isComposeRefresh,
    logsDisabled,
    terminalDisabled,
    inspectDisabled,
    restartBlocked,
    removeBlocked,
    refreshBlocked,
    refreshDisabled,
  }
}
