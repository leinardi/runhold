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

import type { Component } from 'vue'
import { ScrollText, SquareTerminal, FileJson, RotateCcw, Trash2, Square, Search } from '@lucide/vue'
import { isUnreachable } from '@/composables/useConnectionState'
import { rolloutHold } from '@/lib/workloadStatus'

export type ActionKind = 'confirm' | 'runtime'

export type ActionReasonCode =
  | 'agentOffline'
  | 'adminOnly'
  | 'notRunning'
  | 'paused'
  | 'alreadyStopped'
  | 'controllerUnreachable'
  | 'updateInFlight'
  | 'updatePaused'
  | 'rollbackPaused'
  | 'noRunningTask'

// Shared catalog backing row/card action bars, detail-page action bars, and the command
// palette's Actions group (docs/design_system/features/ui/command-search.md). Each surface
// renders/gates itself from the same def instead of duplicating icon/label/blocking literals.
export interface ActionDef<TTarget, TCtx> {
  id: string
  // Suffixed onto each surface's own i18n namespace, e.g. `workloads.card.action.${labelKey}`
  // or `shell.commandPalette.action.${labelKey}` — surfaces keep their own copy, not a single
  // global string, since bar and palette phrasing differ ("Restart" vs "Restart {name}").
  labelKey: string
  icon: Component
  kind: ActionKind
  // kind: 'confirm' — deep-links to `?confirm=<confirmKey>`, opening the same confirmation
  // dialog the bar button opens; never executes directly (command-search.md Palette Safety).
  confirmKey?: string
  // kind: 'runtime' — deep-links to `?<queryParam>=<queryValue>` (default queryParam: 'runtime').
  queryParam?: string
  queryValue?: string
  danger?: boolean
  adminOnly?: boolean
  blockedReason: (target: TTarget, ctx: TCtx) => ActionReasonCode | undefined
}

// Translates a reason code into the sentence the action bar would show
// (shell.commandPalette.actionReason.*), for the surfaces that have no wording of their own: the
// command palette and a list row's letter shortcuts.
export function actionReasonText(code: ActionReasonCode | undefined, t: (key: string) => string): string | undefined {
  if (!code) return undefined
  // The role gate reads one way on every surface (QA-89).
  if (code === 'adminOnly') return t('common.adminRequired')
  // eslint-disable-next-line @intlify/vue-i18n/no-dynamic-keys
  return t(`shell.commandPalette.actionReason.${code}`)
}

export function actionRoute<TTarget, TCtx>(basePath: string, def: ActionDef<TTarget, TCtx>): string {
  if (def.kind === 'confirm') return `${basePath}?confirm=${encodeURIComponent(def.confirmKey!)}`
  const param = def.queryParam ?? 'runtime'
  return `${basePath}?${param}=${encodeURIComponent(def.queryValue!)}`
}

export interface WorkloadActionTarget {
  serviceId: string
  name: string
}

export interface WorkloadActionCtx {
  isBlocked: boolean
  isAdmin: boolean
  /** Docker's Swarm rollout state, verbatim; null when no rollout is reported. */
  rolloutState: string | null
  /** Running tasks or containers; null when not reported, which blocks nothing. */
  replicasRunning: number | null
}

// An unreachable controller blocks every action here, and it is checked first: nothing dispatches
// while the controller is not answering, so offering the action would produce a failed request and
// a confirmation dialog for a mutation that cannot happen. It is read from the shared connection
// state rather than threaded through each context, because it is a fact about the console, not
// about any one target (D7).
//
// Only unreachability does this. A paused event stream leaves every endpoint working, and
// disabling actions there would take the console away from the operator precisely when they are
// reacting to something.
function controllerReason(): ActionReasonCode | undefined {
  return isUnreachable.value ? 'controllerUnreachable' : undefined
}

// Restart/remove/refresh-digest all dispatch to admin-only endpoints (server.go's adminRouter
// group) — blockedReason must check isAdmin, or a viewer's candidate/deep link would open a
// confirmation whose Confirm click 403s.
function adminGatedOfflineReason(ctx: { isBlocked: boolean; isAdmin: boolean }): ActionReasonCode | undefined {
  const unreachable = controllerReason()
  if (unreachable) return unreachable
  if (ctx.isBlocked) return 'agentOffline'
  if (!ctx.isAdmin) return 'adminOnly'
  return undefined
}

// A rollout in flight owns the service: a restart would start a second mutation on top of it
// (workloads.md: "disabled while an update/rollback is in flight"). A paused one is named apart from
// a moving one, because it never clears by waiting — an update or a rollback has to be resolved.
function rolloutReason(rolloutState: string | null): ActionReasonCode | undefined {
  switch (rolloutHold(rolloutState)) {
    case 'moving':
      return 'updateInFlight'
    case 'updatePaused':
      return 'updatePaused'
    case 'rollbackPaused':
      return 'rollbackPaused'
    default:
      return undefined
  }
}

export const workloadActions: ActionDef<WorkloadActionTarget, WorkloadActionCtx>[] = [
  {
    id: 'restart',
    labelKey: 'restart',
    icon: RotateCcw,
    kind: 'confirm',
    confirmKey: 'restart',
    danger: true,
    adminOnly: true,
    blockedReason: (_target, ctx) => adminGatedOfflineReason(ctx) ?? rolloutReason(ctx.rolloutState),
  },
  {
    id: 'remove',
    labelKey: 'remove',
    icon: Trash2,
    kind: 'confirm',
    confirmKey: 'remove',
    danger: true,
    adminOnly: true,
    blockedReason: (_target, ctx) => adminGatedOfflineReason(ctx),
  },
  {
    id: 'logs',
    labelKey: 'logs',
    icon: ScrollText,
    kind: 'runtime',
    queryValue: 'logs',
    blockedReason: (_target, ctx) => controllerReason() ?? (ctx.isBlocked ? 'agentOffline' : undefined),
  },
  {
    id: 'inspect',
    labelKey: 'inspect',
    icon: FileJson,
    kind: 'runtime',
    queryValue: 'inspect',
    blockedReason: () => controllerReason(),
  },
  {
    id: 'terminal',
    labelKey: 'terminal',
    icon: SquareTerminal,
    kind: 'runtime',
    queryValue: 'terminal',
    adminOnly: true,
    blockedReason: (_target, ctx) => {
      const unreachable = controllerReason()
      if (unreachable) return unreachable
      if (ctx.isBlocked) return 'agentOffline'
      if (!ctx.isAdmin) return 'adminOnly'
      // A shell attaches to a running task. With none, the attempt can only fail, and the failure
      // would read as a property of the image rather than of the workload's state.
      if (ctx.replicasRunning === 0) return 'noRunningTask'
      return undefined
    },
  },
]

export interface ContainerActionTarget {
  containerId: string
  name: string
}

export interface ContainerActionCtx {
  isBlocked: boolean
  isAdmin: boolean
  isRunning: boolean
  /** Running, restarting or paused: Stop applies to it (lib/containerStatus.ts isLiveContainer). */
  isLive: boolean
  /** Ran and ended (lib/containerStatus.ts hasContainerEnded): Stop reads already stopped. */
  hasEnded: boolean
  /** Paused: live, but a shell cannot attach until it is unpaused. */
  isPaused: boolean
}

export const containerActions: ActionDef<ContainerActionTarget, ContainerActionCtx>[] = [
  {
    id: 'restart',
    labelKey: 'restart',
    icon: RotateCcw,
    kind: 'confirm',
    confirmKey: 'restart',
    danger: true,
    adminOnly: true,
    blockedReason: (_target, ctx) => adminGatedOfflineReason(ctx),
  },
  {
    id: 'stop',
    labelKey: 'stop',
    icon: Square,
    kind: 'confirm',
    confirmKey: 'stop',
    danger: true,
    adminOnly: true,
    blockedReason: (_target, ctx) => {
      const reason = adminGatedOfflineReason(ctx)
      if (reason) return reason
      if (!ctx.isLive) return ctx.hasEnded ? 'alreadyStopped' : 'notRunning'
      return undefined
    },
  },
  {
    id: 'remove',
    labelKey: 'remove',
    icon: Trash2,
    kind: 'confirm',
    confirmKey: 'remove',
    danger: true,
    adminOnly: true,
    blockedReason: (_target, ctx) => adminGatedOfflineReason(ctx),
  },
  {
    id: 'logs',
    labelKey: 'logs',
    icon: ScrollText,
    kind: 'runtime',
    queryValue: 'logs',
    blockedReason: (_target, ctx) => controllerReason() ?? (ctx.isBlocked ? 'agentOffline' : undefined),
  },
  {
    id: 'inspect',
    labelKey: 'inspect',
    icon: FileJson,
    kind: 'runtime',
    queryValue: 'inspect',
    blockedReason: () => controllerReason(),
  },
  {
    id: 'terminal',
    labelKey: 'terminal',
    icon: SquareTerminal,
    kind: 'runtime',
    queryValue: 'terminal',
    adminOnly: true,
    blockedReason: (_target, ctx) => {
      const unreachable = controllerReason()
      if (unreachable) return unreachable
      if (ctx.isBlocked) return 'agentOffline'
      if (!ctx.isAdmin) return 'adminOnly'
      // A paused container is live (QA-201), so "not running" would misstate it: say what it is.
      if (!ctx.isRunning) return ctx.isPaused ? 'paused' : 'notRunning'
      return undefined
    },
  },
]

export interface NodeActionTarget {
  nodeId: string
  hostname: string
}

export interface NodeActionCtx {
  isOffline: boolean
  isAdmin: boolean
}

export const nodeActions: ActionDef<NodeActionTarget, NodeActionCtx>[] = [
  {
    id: 'prune-preview',
    labelKey: 'prunePreview',
    icon: Search,
    kind: 'runtime',
    queryParam: 'preview',
    queryValue: 'prune',
    // Node-scoped prune preview dispatches to POST /nodes/{id}/prune/plan — admin-only
    // (server.go's adminRouter group).
    adminOnly: true,
    blockedReason: (_target, ctx) => {
      const unreachable = controllerReason()
      if (unreachable) return unreachable
      if (ctx.isOffline) return 'agentOffline'
      if (!ctx.isAdmin) return 'adminOnly'
      return undefined
    },
  },
]
