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

import type { Workload } from '@/api/workloads'
import { rolloutHold } from './workloadStatus'

// Force refresh against policy — ONE definition for the card overflow and the detail overflow, so
// both surfaces offer the same action for the same reasons (ui/workloads.md § Progressive
// enrichment: hidden until a Semver-pinned or Monitor state is present; digest-only pinned is not
// override-eligible).
//
// Hidden rather than disabled where forcing provably does nothing: a digest-pinned reference has no
// other digest to move to, major-available is an IaC change, auth-failed cannot resolve a digest it
// never read, and mixed images have no single current digest to refresh from. Offering an override
// that no-ops invites an operator to bypass a policy for nothing.
const OVERRIDABLE_STATES = new Set(['semver-pinned', 'monitor'])

export function forceRefreshEligible(
  w: Pick<Workload, 'type' | 'updateState' | 'imageState'> | null | undefined,
): boolean {
  if (!w) return false

  return w.type === 'swarm' && OVERRIDABLE_STATES.has(w.updateState ?? '') && w.imageState !== 'mixed'
}

// The normalized reachability of the agents behind a workload. The detail page derives it from its
// own inputs (backend flag, failed tasks/nodes queries, each node's agent status); the card has only
// the projection's stale bit and passes 'offline' or 'reachable'.
export type Reachability = 'reachable' | 'degraded' | 'offline' | 'unknown'

export interface ForceRefreshBlockInput {
  reachability: Reachability
  isAdmin: boolean
  /** Docker's Swarm rollout state, verbatim: a moving rollout clears on its own, a paused one never does. */
  rolloutState: string | null | undefined
}

export type ForceRefreshBlockedKey =
  | 'workloads.detail.actionReason.agentOffline'
  | 'workloads.detail.actionReason.reachabilityUnknown'
  | 'workloads.detail.actionReason.adminOnlyAction'
  | 'workloads.detail.actionReason.inFlight'
  | 'workloads.detail.actionReason.refreshUpdatePaused'
  | 'workloads.detail.actionReason.refreshRollbackPaused'

// Why an eligible force refresh cannot run right now, as an i18n key, or null when it can.
// Reachability is checked first — an unreachable agent blocks the action for everyone. A degraded
// agent (connected, Docker unreachable) cannot run it either and reads as offline; unknown is only
// "unconfirmed" and must not claim the agent is offline. A paused rollout is named as Refresh digest
// names it (QA-128): waiting never clears it, so "wait for completion" would be wrong.
export function forceRefreshBlockedReason(input: ForceRefreshBlockInput): ForceRefreshBlockedKey | null {
  if (input.reachability === 'offline' || input.reachability === 'degraded') {
    return 'workloads.detail.actionReason.agentOffline'
  }
  if (input.reachability === 'unknown') return 'workloads.detail.actionReason.reachabilityUnknown'
  if (!input.isAdmin) return 'workloads.detail.actionReason.adminOnlyAction'

  switch (rolloutHold(input.rolloutState)) {
    case 'moving':
      return 'workloads.detail.actionReason.inFlight'
    case 'updatePaused':
      return 'workloads.detail.actionReason.refreshUpdatePaused'
    case 'rollbackPaused':
      return 'workloads.detail.actionReason.refreshRollbackPaused'
    default:
      return null
  }
}
