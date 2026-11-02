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
import { forceRefreshBlockedReason, forceRefreshEligible, type Reachability } from './forceRefresh'
import type { Workload } from '@/api/workloads'

type W = Pick<Workload, 'type' | 'updateState' | 'imageState'>

const swarm = (updateState: string | null, imageState: W['imageState'] = 'uniform'): W =>
  ({ type: 'swarm', updateState, imageState }) as W

describe('forceRefreshEligible', () => {
  it('offers the override for semver-pinned and monitor Swarm workloads', () => {
    expect(forceRefreshEligible(swarm('semver-pinned'))).toBe(true)
    expect(forceRefreshEligible(swarm('monitor'))).toBe(true)
  })

  // runhold.update=disabled outranks a semver-pinned tag and reads monitor, so the override that
  // lifts the label stays on offer for it.
  it('offers the override for a disabled label on a pinned tag', () => {
    expect(forceRefreshEligible(swarm('monitor'))).toBe(true)
  })

  it.each(['pinned', 'major-available', 'auth-failed', 'update-available', 'current', null])(
    'hides it for %s',
    (state) => {
      expect(forceRefreshEligible(swarm(state))).toBe(false)
    },
  )

  it('hides it for mixed images', () => {
    expect(forceRefreshEligible(swarm('monitor', 'mixed'))).toBe(false)
  })

  it('hides it for non-Swarm kinds and missing workloads', () => {
    expect(forceRefreshEligible({ type: 'compose', updateState: 'monitor', imageState: 'uniform' } as W)).toBe(false)
    expect(forceRefreshEligible(undefined)).toBe(false)
  })
})

describe('forceRefreshBlockedReason', () => {
  const base = { isAdmin: true, rolloutState: null }

  it.each<[Reachability, string | null]>([
    ['reachable', null],
    ['offline', 'workloads.detail.actionReason.agentOffline'],
    ['degraded', 'workloads.detail.actionReason.agentOffline'],
    ['unknown', 'workloads.detail.actionReason.reachabilityUnknown'],
  ])('reachability %s → %s', (reachability, key) => {
    expect(forceRefreshBlockedReason({ ...base, reachability })).toBe(key)
  })

  it('reports reachability before role and rollout', () => {
    expect(forceRefreshBlockedReason({ reachability: 'unknown', isAdmin: false, rolloutState: 'updating' }))
      .toBe('workloads.detail.actionReason.reachabilityUnknown')
  })

  it('reports admin-only before the rollout', () => {
    expect(forceRefreshBlockedReason({ reachability: 'reachable', isAdmin: false, rolloutState: 'updating' }))
      .toBe('workloads.detail.actionReason.adminOnlyAction')
  })

  // QA-128: a moving rollout clears on its own; a paused one never does, so it is never told to wait.
  it.each([
    ['updating', 'workloads.detail.actionReason.inFlight'],
    ['rollback_started', 'workloads.detail.actionReason.inFlight'],
    ['paused', 'workloads.detail.actionReason.refreshUpdatePaused'],
    ['rollback_paused', 'workloads.detail.actionReason.refreshRollbackPaused'],
    ['completed', null],
    [null, null],
  ])('a %s rollout → %s', (rolloutState, key) => {
    expect(forceRefreshBlockedReason({ reachability: 'reachable', isAdmin: true, rolloutState })).toBe(key)
  })
})
