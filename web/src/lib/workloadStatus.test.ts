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

import { describe, expect, it } from 'vitest'
import { isRolloutMoving, isRolloutPaused, rolloutHold, workloadBadgeStatus } from './workloadStatus'

describe('workloadBadgeStatus', () => {
  // Docker's rollout states verbatim, as rolloutState carries them, over the replica-derived status
  // a mid-rollout service would otherwise show.
  it.each([
    ['pending', 'updating', 'updating'],
    ['pending', 'rollback_started', 'updating'],
    ['running', 'paused', 'update-paused'],
    ['pending', 'rollback_paused', 'update-paused'],
    ['running', 'completed', 'running'],
    ['complete', null, 'complete'],
    ['exited', undefined, 'exited'],
    // A container-backed group someone stopped: the neutral badge, with no rollout to outrank it.
    ['stopped', null, 'stopped'],
    // The server's own reading of a paused rollout passes through unchanged.
    ['update-paused', 'paused', 'update-paused'],
    ['update-paused', 'rollback_paused', 'update-paused'],
  ] as const)('status %s with rollout %s badges %s', (status, rolloutState, want) => {
    expect(workloadBadgeStatus({ status, rolloutState })).toBe(want)
  })

  // QA-132: a service scaled to zero shows that, not an exit.
  it('shows a scaled-down service as scaled down', () => {
    expect(workloadBadgeStatus({ status: 'scaled-down', rolloutState: null })).toBe('scaled-down')
  })

  // Failed sorts above any rollout (ui/workloads.md § Sort), so the badge says failed too.
  it('keeps failed over a rollout in flight', () => {
    expect(workloadBadgeStatus({ status: 'failed', rolloutState: 'updating' })).toBe('failed')
  })
})

// One definition of "in flight", read by the badge, the action gates and the refresh gate alike.
describe('rollout state', () => {
  it.each([
    ['updating', true, false, 'moving'],
    ['rollback_started', true, false, 'moving'],
    ['paused', false, true, 'updatePaused'],
    ['rollback_paused', false, true, 'rollbackPaused'],
    ['completed', false, false, null],
    ['rollback_completed', false, false, null],
    [null, false, false, null],
    [undefined, false, false, null],
  ] as const)('%s: moving %s, paused %s, hold %s', (state, moving, paused, hold) => {
    expect(isRolloutMoving(state)).toBe(moving)
    expect(isRolloutPaused(state)).toBe(paused)
    expect(rolloutHold(state)).toBe(hold)
  })
})
