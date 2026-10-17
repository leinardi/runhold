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
import type { Status } from './statusMap'

// Docker's rollout states that mean a rollout is moving, and those that mean it stopped mid-flight
// and waits on a human (rolloutState carries them verbatim). completed and rollback_completed are
// neither: they are where a rollout ends.
const ROLLOUT_MOVING = new Set(['updating', 'rollback_started'])
const ROLLOUT_PAUSED = new Set(['paused', 'rollback_paused'])

/** Whether Docker reports this rollout state as an update or a rollback still under way. */
export function isRolloutMoving(state: string | null | undefined): boolean {
  return ROLLOUT_MOVING.has(state ?? '')
}

/**
 * Whether Docker reports this rollout state as stopped mid-flight. A paused rollout never finishes
 * on its own: something has to resume it, roll it back or resolve the rollback.
 */
export function isRolloutPaused(state: string | null | undefined): boolean {
  return ROLLOUT_PAUSED.has(state ?? '')
}

/**
 * What a rollout in flight means for a mutation that would overlap it, as the gates name it: still
 * moving, an update paused, or a rollback paused — the two pauses are resolved differently, so they
 * are told apart. Null when no rollout is in flight.
 */
export type RolloutHold = 'moving' | 'updatePaused' | 'rollbackPaused'

export function rolloutHold(state: string | null | undefined): RolloutHold | null {
  if (isRolloutMoving(state)) return 'moving'
  if (!isRolloutPaused(state)) return null

  return state === 'rollback_paused' ? 'rollbackPaused' : 'updatePaused'
}

/**
 * The state a workload's badge shows: its rollout when one is in flight, its own status otherwise.
 *
 * A Swarm service mid-rollout has fewer replicas on the new spec than it wants, so its status alone
 * reads Pending, and one whose rollout paused reads whatever its replicas happen to be — neither says
 * what is going on. Failed still wins: the attention tiers rank it above any rollout
 * (ui/workloads.md § Sort), and the badge must agree with where the workload sorts.
 */
export function workloadBadgeStatus(workload: Pick<Workload, 'status' | 'rolloutState'>): Status {
  if (workload.status === 'failed') return 'failed'
  if (isRolloutMoving(workload.rolloutState)) return 'updating'
  if (isRolloutPaused(workload.rolloutState)) return 'update-paused'

  return workload.status
}
