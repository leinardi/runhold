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

import { type Ref } from 'vue'
import { useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import {
  actionReasonText,
  actionRoute,
  containerActions,
  workloadActions,
  type ActionDef,
  type ContainerActionCtx,
  type ContainerActionTarget,
  type WorkloadActionCtx,
  type WorkloadActionTarget,
} from '@/actions/actionDefs'
import type { Container } from '@/api/containers'
import type { Workload } from '@/api/workloads'
import { containerStatus, hasContainerEnded, isLiveContainer } from '@/lib/containerStatus'
import { useSession } from './useSession'
import {
  SHORTCUT_ACTION_IDS,
  SHORTCUT_ACTION_KEYS,
  useShortcutContext,
  type ShortcutActionKey,
  type ShortcutEntityType,
} from './useShortcutContext'
import { useToast } from './useToast'

/** One row as its letter actions see it: the catalog target, its gate context, and its detail page. */
export interface RowActionTarget<TTarget, TCtx> {
  target: TTarget
  ctx: TCtx
  path: string
  /**
   * The row's own blocks beyond the catalog gate, by action id, in the surface's words — the rules
   * the detail page applies to the action before it would open anything.
   */
  reasons?: Partial<Record<string, string>>
}

/** The letter actions a list's focused row offers. */
export interface RowActions<TTarget, TCtx> {
  entityType: ShortcutEntityType
  defs: readonly ActionDef<TTarget, TCtx>[]
  /** The row behind an id, or null when the list no longer has it. */
  resolve: (id: string) => RowActionTarget<TTarget, TCtx> | null
}

/**
 * Binds L/T/I/R/X to the focused row (docs/features/ui/keyboard-shortcuts.md: "when a row or detail
 * view is focused"), from the catalog defs and gates the action bars and the command palette read.
 *
 * Each letter goes where the palette's command for it goes: the row's detail page with the panel or
 * the confirmation already open (`?runtime=`, `?confirm=`). A keystroke never restarts or removes
 * anything by itself. That page drops a deep link it would refuse without a word, so every rule it
 * would refuse on is checked here first — the catalog gate, then the row's own `reasons`.
 *
 * Unlike a detail page, a blocked letter stays bound and says why when pressed. The row it applies to
 * changes with every j/k, so a letter that silently came and went would read as a key that sometimes
 * does nothing.
 */
export function useRowShortcuts<TTarget, TCtx>(actions: RowActions<TTarget, TCtx>, focusedId: Ref<string | null>) {
  const router = useRouter()
  const { t } = useI18n()
  const toast = useToast()

  function letter(def: ActionDef<TTarget, TCtx>, row: RowActionTarget<TTarget, TCtx>) {
    return () => {
      // Reachability first, as the action bars order it: it is the block that clears on its own.
      const code = def.blockedReason(row.target, row.ctx)
      const unreachable = code === 'agentOffline' || code === 'controllerUnreachable'
      const reason = (unreachable ? undefined : row.reasons?.[def.id]) ?? actionReasonText(code, t)
      if (reason) {
        toast.error(reason)

        return
      }
      void router.push(actionRoute(row.path, def))
    }
  }

  function letters(row: RowActionTarget<TTarget, TCtx>): Partial<Record<ShortcutActionKey, () => void>> {
    const bound: Partial<Record<ShortcutActionKey, () => void>> = {}
    for (const key of SHORTCUT_ACTION_KEYS) {
      const def = actions.defs.find((candidate) => candidate.id === SHORTCUT_ACTION_IDS[key])
      if (def) bound[key] = letter(def, row)
    }

    return bound
  }

  useShortcutContext().bindActions(() => {
    const row = focusedId.value === null ? null : actions.resolve(focusedId.value)

    return { entityType: actions.entityType, defs: actions.defs, actions: row ? letters(row) : {} }
  })
}

// What the workload detail page refuses for a Compose or standalone workload before anything opens
// (useWorkloadActionReasons): with several containers there is no single target, and the instance
// rows are where each is acted on; with one, a stopped container has no shell to attach to.
function containerBackedReasons(workload: Workload, t: (key: string) => string): Partial<Record<string, string>> {
  if (workload.type === 'swarm') return {}
  if (workload.replicasDesired !== 1) {
    const instanceScoped = t('workloads.detail.actionReason.useInstanceActions')

    return {
      logs: instanceScoped,
      terminal: instanceScoped,
      restart: instanceScoped,
      remove: instanceScoped,
      inspect: t('workloads.detail.actionReason.inspectFromInstance'),
    }
  }

  return workload.status === 'running' ? {} : { terminal: t('workloads.instances.reason.notRunning') }
}

/** A workload card's letters: the gate the card, the detail page and the palette share. */
export function useWorkloadRowActions(
  workloads: () => readonly Workload[],
): RowActions<WorkloadActionTarget, WorkloadActionCtx> {
  const { isAdmin } = useSession()
  const { t } = useI18n()

  return {
    entityType: 'workload',
    defs: workloadActions,
    resolve: (id) => {
      const workload = workloads().find((candidate) => candidate.id === id)
      if (!workload) return null

      return {
        target: { serviceId: workload.type === 'swarm' ? workload.id : '', name: workload.name },
        ctx: {
          isBlocked: workload.stale,
          isAdmin: isAdmin.value,
          rolloutState: workload.rolloutState ?? null,
          replicasRunning: workload.replicasRunning ?? null,
        },
        path: `/workloads/${workload.id}`,
        reasons: containerBackedReasons(workload, t),
      }
    },
  }
}

/** A container card's letters, gated on its node's agent as the card's own buttons are. */
export function useContainerRowActions(
  containers: () => readonly Container[],
  isStale: (container: Container) => boolean,
): RowActions<ContainerActionTarget, ContainerActionCtx> {
  const { isAdmin } = useSession()

  return {
    entityType: 'container',
    defs: containerActions,
    resolve: (id) => {
      const container = containers().find((candidate) => candidate.containerId === id)
      if (!container) return null

      return {
        target: { containerId: container.containerId, name: container.name },
        ctx: { isBlocked: isStale(container), isAdmin: isAdmin.value, isRunning: containerStatus(container) === 'running', isLive: isLiveContainer(containerStatus(container)), hasEnded: hasContainerEnded(containerStatus(container)), isPaused: containerStatus(container) === 'paused' },
        path: `/containers/${container.containerId}`,
      }
    },
  }
}
