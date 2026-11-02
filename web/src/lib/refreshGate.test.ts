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
import { refreshGate, type RefreshGateInput } from './refreshGate'
import type { Workload } from '@/api/workloads'

function gate(
  workload: Partial<Workload> & Pick<Workload, 'type'>,
  overrides: Partial<Omit<RefreshGateInput, 'workload'>> = {},
) {
  return refreshGate({
    workload: { refreshBlockedReason: null, ...workload },
    isAdmin: true,
    rolloutState: null,
    ...overrides,
  })
}

describe('refreshGate', () => {
  it('names the operation each kind gets', () => {
    expect(gate({ type: 'swarm' }).kind).toBe('swarm')
    expect(gate({ type: 'compose', refreshCommand: ['docker-compose'] }).kind).toBe('compose')
    expect(gate({ type: 'standalone' }).kind).toBeNull()
  })

  it('allows a Swarm refresh with nothing blocking it', () => {
    expect(gate({ type: 'swarm' })).toEqual({
      kind: 'swarm',
      blocked: false,
      code: null,
      serverReason: null,
    })
  })

  // The server is what would refuse the request, so its sentence is carried rather than restated —
  // otherwise the API and the UI would explain one refusal two different ways.
  it('carries the server reason verbatim and prefers it over every derived one but the role', () => {
    const decided = gate(
      { type: 'compose', refreshBlockedReason: 'The agent holds no registry credential for ghcr.io' },
      { rolloutState: 'updating' },
    )

    expect(decided.blocked).toBe(true)
    expect(decided.code).toBe('server')
    expect(decided.serverReason).toBe('The agent holds no registry credential for ghcr.io')
  })

  // Both refresh endpoints are in the admin router, so a viewer must never see an enabled button.
  it('blocks a viewer', () => {
    expect(gate({ type: 'swarm' }, { isAdmin: false }).code).toBe('adminOnly')
  })

  // QA-89: a pin's reason describes an override only an admin can make, so a viewer reads the role.
  it('names the role to a viewer on a pinned workload, before the server reason', () => {
    const decided = gate(
      { type: 'swarm', refreshBlockedReason: 'The image is semver-pinned; a refresh needs an explicit override' },
      { isAdmin: false },
    )

    expect(decided.code).toBe('adminOnly')
    expect(decided.serverReason).toBeNull()
  })

  it('blocks while a rollout is in flight, after the role check', () => {
    expect(gate({ type: 'swarm' }, { rolloutState: 'updating' }).code).toBe('inFlight')
    expect(gate({ type: 'swarm' }, { rolloutState: 'rollback_started' }).code).toBe('inFlight')
    expect(gate({ type: 'swarm' }, { isAdmin: false, rolloutState: 'updating' }).code).toBe('adminOnly')
  })

  // A paused rollout never finishes on its own, so it is not reported as one that will.
  it('names a paused update and a paused rollback apart from a moving rollout', () => {
    expect(gate({ type: 'swarm' }, { rolloutState: 'paused' }).code).toBe('updatePaused')
    expect(gate({ type: 'swarm' }, { rolloutState: 'rollback_paused' }).code).toBe('rollbackPaused')
  })

  it('lets a finished rollout through', () => {
    expect(gate({ type: 'swarm' }, { rolloutState: 'completed' }).blocked).toBe(false)
    expect(gate({ type: 'swarm' }, { rolloutState: 'rollback_completed' }).blocked).toBe(false)
  })

  // A kind with no refresh operation never gains one, so it is answered before the rollout.
  it('blocks a standalone container as an unsupported kind, before a rollout', () => {
    expect(gate({ type: 'standalone' }, { rolloutState: 'updating' }).code).toBe('unsupportedType')
  })

  // The confirmation for a Compose refresh is the command; without one there is nothing to show,
  // and a preflight that cannot say what will run must not offer to run it.
  it('blocks a Compose refresh whose node reported no command', () => {
    expect(gate({ type: 'compose' }).code).toBe('noCommand')
    expect(gate({ type: 'compose', refreshCommand: [] }).code).toBe('noCommand')
  })

  it('allows a Compose refresh once a command is reported', () => {
    expect(gate({ type: 'compose', refreshCommand: ['docker-compose', 'up'] })).toEqual({
      kind: 'compose',
      blocked: false,
      code: null,
      serverReason: null,
    })
  })
})
