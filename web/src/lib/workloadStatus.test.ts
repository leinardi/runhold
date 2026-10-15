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
import { workloadBadgeStatus } from './workloadStatus'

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
  ] as const)('status %s with rollout %s badges %s', (status, rolloutState, want) => {
    expect(workloadBadgeStatus({ status, rolloutState })).toBe(want)
  })

  // Failed sorts above any rollout (ui/workloads.md § Sort), so the badge says failed too.
  it('keeps failed over a rollout in flight', () => {
    expect(workloadBadgeStatus({ status: 'failed', rolloutState: 'updating' })).toBe('failed')
  })
})
