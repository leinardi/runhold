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

import { afterEach, beforeEach, describe, it, expect } from 'vitest'
import { actionReasonText, actionRoute, workloadActions, containerActions, nodeActions } from './actionDefs'
import {
  recordProbeFailure,
  recordRestSuccess,
  streamConnected,
} from '@/composables/useConnectionState'

function findDef<T extends { id: string }>(defs: T[], id: string): T {
  const def = defs.find((d) => d.id === id)
  if (!def) throw new Error(`no action def with id ${id}`)
  return def
}

describe('actionRoute', () => {
  it('builds a ?confirm= route for confirm-kind defs', () => {
    const def = findDef(workloadActions, 'restart')
    expect(actionRoute('/workloads/svc-1', def)).toBe('/workloads/svc-1?confirm=restart')
  })

  it('builds a ?runtime= route for runtime-kind defs by default', () => {
    const def = findDef(workloadActions, 'logs')
    expect(actionRoute('/workloads/svc-1', def)).toBe('/workloads/svc-1?runtime=logs')
  })

  it('honors a custom queryParam for runtime-kind defs', () => {
    const def = findDef(nodeActions, 'prune-preview')
    expect(actionRoute('/nodes/node-1', def)).toBe('/nodes/node-1?preview=prune')
  })
})

describe('workloadActions', () => {
  const target = { serviceId: 'svc-1', name: 'api' }

  it('blocks restart and remove for a non-admin — both dispatch to an admin-only endpoint', () => {
    const restart = findDef(workloadActions, 'restart')
    const remove = findDef(workloadActions, 'remove')
    expect(restart.blockedReason(target, { isBlocked: false, isAdmin: false, rolloutState: null, replicasRunning: null })).toBe('adminOnly')
    expect(remove.blockedReason(target, { isBlocked: false, isAdmin: false, rolloutState: null, replicasRunning: null })).toBe('adminOnly')
  })

  it('blocks restart and remove on offline before admin, and allows an online admin', () => {
    const restart = findDef(workloadActions, 'restart')
    const remove = findDef(workloadActions, 'remove')
    expect(restart.blockedReason(target, { isBlocked: true, isAdmin: false, rolloutState: null, replicasRunning: null })).toBe('agentOffline')
    expect(remove.blockedReason(target, { isBlocked: true, isAdmin: true, rolloutState: null, replicasRunning: null })).toBe('agentOffline')
    expect(restart.blockedReason(target, { isBlocked: false, isAdmin: true, rolloutState: null, replicasRunning: null })).toBeUndefined()
  })

  // A rollout in flight owns the service, and a paused one is named for what has to happen to it:
  // it never finishes by waiting.
  it.each([
    ['updating', 'updateInFlight'],
    ['rollback_started', 'updateInFlight'],
    ['paused', 'updatePaused'],
    ['rollback_paused', 'rollbackPaused'],
  ] as const)('blocks restart while the rollout is %s', (rolloutState, reason) => {
    const restart = findDef(workloadActions, 'restart')
    expect(restart.blockedReason(target, { isBlocked: false, isAdmin: true, rolloutState, replicasRunning: null })).toBe(reason)
  })

  it('lets restart through once a rollout has finished, and leaves remove to its own gate', () => {
    const restart = findDef(workloadActions, 'restart')
    const remove = findDef(workloadActions, 'remove')
    expect(restart.blockedReason(target, { isBlocked: false, isAdmin: true, rolloutState: 'completed', replicasRunning: null })).toBeUndefined()
    expect(restart.blockedReason(target, { isBlocked: false, isAdmin: true, rolloutState: 'rollback_completed', replicasRunning: null })).toBeUndefined()
    expect(remove.blockedReason(target, { isBlocked: false, isAdmin: true, rolloutState: 'paused', replicasRunning: null })).toBeUndefined()
  })

  // Offline and role come first: they are what an operator can act on without touching the rollout.
  it('reports offline and role ahead of the rollout', () => {
    const restart = findDef(workloadActions, 'restart')
    expect(restart.blockedReason(target, { isBlocked: true, isAdmin: true, rolloutState: 'paused', replicasRunning: null })).toBe('agentOffline')
    expect(restart.blockedReason(target, { isBlocked: false, isAdmin: false, rolloutState: 'paused', replicasRunning: null })).toBe('adminOnly')
  })

  it('never blocks inspect', () => {
    const inspect = findDef(workloadActions, 'inspect')
    expect(inspect.blockedReason(target, { isBlocked: true, isAdmin: false, rolloutState: null, replicasRunning: null })).toBeUndefined()
  })

  it('blocks terminal on offline before admin', () => {
    const terminal = findDef(workloadActions, 'terminal')
    expect(terminal.blockedReason(target, { isBlocked: true, isAdmin: true, rolloutState: null, replicasRunning: null })).toBe('agentOffline')
    expect(terminal.blockedReason(target, { isBlocked: false, isAdmin: false, rolloutState: null, replicasRunning: null })).toBe('adminOnly')
    expect(terminal.blockedReason(target, { isBlocked: false, isAdmin: true, rolloutState: null, replicasRunning: null })).toBeUndefined()
  })

  // A shell attaches to a running task: with none the attempt can only fail. Only a reported zero
  // blocks — an unreported count is not evidence that nothing runs.
  it.each([
    [0, 'noRunningTask'],
    [1, undefined],
    [null, undefined],
  ] as const)('with %s running tasks, terminal is blocked by %s', (replicasRunning, reason) => {
    const terminal = findDef(workloadActions, 'terminal')
    expect(terminal.blockedReason(target, { isBlocked: false, isAdmin: true, rolloutState: null, replicasRunning })).toBe(reason)
  })

  it('reports offline and role ahead of no running task', () => {
    const terminal = findDef(workloadActions, 'terminal')
    expect(terminal.blockedReason(target, { isBlocked: true, isAdmin: true, rolloutState: null, replicasRunning: 0 })).toBe('agentOffline')
    expect(terminal.blockedReason(target, { isBlocked: false, isAdmin: false, rolloutState: null, replicasRunning: 0 })).toBe('adminOnly')
  })
})

describe('containerActions', () => {
  const target = { containerId: 'c-1', name: 'api.1.xyz' }

  it('blocks restart/stop/remove for a non-admin — all three dispatch to admin-only endpoints', () => {
    const restart = findDef(containerActions, 'restart')
    const stop = findDef(containerActions, 'stop')
    const remove = findDef(containerActions, 'remove')
    expect(restart.blockedReason(target, { isBlocked: false, isAdmin: false, isRunning: true, isLive: true, hasEnded: false, isPaused: false })).toBe('adminOnly')
    expect(stop.blockedReason(target, { isBlocked: false, isAdmin: false, isRunning: true, isLive: true, hasEnded: false, isPaused: false })).toBe('adminOnly')
    expect(remove.blockedReason(target, { isBlocked: false, isAdmin: false, isRunning: true, isLive: true, hasEnded: false, isPaused: false })).toBe('adminOnly')
  })

  it('blocks stop in priority order: offline, admin, already stopped', () => {
    const stop = findDef(containerActions, 'stop')
    expect(stop.blockedReason(target, { isBlocked: false, isAdmin: true, isRunning: true, isLive: true, hasEnded: false, isPaused: false })).toBeUndefined()
    expect(stop.blockedReason(target, { isBlocked: true, isAdmin: true, isRunning: true, isLive: true, hasEnded: false, isPaused: false })).toBe('agentOffline')
    expect(stop.blockedReason(target, { isBlocked: false, isAdmin: false, isRunning: true, isLive: true, hasEnded: false, isPaused: false })).toBe('adminOnly')
    expect(stop.blockedReason(target, { isBlocked: false, isAdmin: true, isRunning: false, isLive: false, hasEnded: true, isPaused: false })).toBe('alreadyStopped')
  })

  // A container that never started is not running, not already stopped.
  it('says a never-started container is not running', () => {
    const stop = findDef(containerActions, 'stop')
    expect(stop.blockedReason(target, { isBlocked: false, isAdmin: true, isRunning: false, isLive: false, hasEnded: false, isPaused: false })).toBe('notRunning')
  })

  // QA-197: docker stop stops a paused container, so only an ended one is already stopped.
  it('offers stop on a paused container', () => {
    const stop = findDef(containerActions, 'stop')
    expect(stop.blockedReason(target, { isBlocked: false, isAdmin: true, isRunning: false, isLive: true, hasEnded: false, isPaused: true })).toBeUndefined()
  })

  it('blocks terminal in priority order: offline, admin, running', () => {
    const terminal = findDef(containerActions, 'terminal')
    expect(terminal.blockedReason(target, { isBlocked: true, isAdmin: false, isRunning: false, isLive: false, hasEnded: true, isPaused: false })).toBe('agentOffline')
    expect(terminal.blockedReason(target, { isBlocked: false, isAdmin: false, isRunning: true, isLive: true, hasEnded: false, isPaused: false })).toBe('adminOnly')
    expect(terminal.blockedReason(target, { isBlocked: false, isAdmin: true, isRunning: false, isLive: false, hasEnded: true, isPaused: false })).toBe('notRunning')
    expect(terminal.blockedReason(target, { isBlocked: false, isAdmin: true, isRunning: true, isLive: true, hasEnded: false, isPaused: false })).toBeUndefined()
  })

  // QA-201: a paused container is live, so its Terminal says it is paused, not that it is not running.
  it('blocks terminal on a paused container as paused', () => {
    const terminal = findDef(containerActions, 'terminal')
    expect(terminal.blockedReason(target, { isBlocked: false, isAdmin: true, isRunning: false, isLive: true, hasEnded: false, isPaused: true })).toBe('paused')
  })
})

describe('nodeActions', () => {
  it('blocks prune-preview for a non-admin — dispatches to POST /nodes/{id}/prune/plan', () => {
    const preview = findDef(nodeActions, 'prune-preview')
    const target = { nodeId: 'node-1', hostname: 'castor' }
    expect(preview.blockedReason(target, { isOffline: false, isAdmin: false })).toBe('adminOnly')
  })

  it('blocks prune-preview on offline before admin, and allows an online admin', () => {
    const preview = findDef(nodeActions, 'prune-preview')
    const target = { nodeId: 'node-1', hostname: 'castor' }
    expect(preview.blockedReason(target, { isOffline: true, isAdmin: false })).toBe('agentOffline')
    expect(preview.blockedReason(target, { isOffline: false, isAdmin: true })).toBeUndefined()
  })
})

// D7: an unreachable controller is the one connection state that takes actions away, because it is
// the one where dispatching them would fail anyway. A paused event stream must not — that is when
// an operator most needs to act.
describe('actions while the controller is unreachable', () => {
  beforeEach(() => {
    recordRestSuccess()
    streamConnected.value = true
  })

  afterEach(() => {
    recordRestSuccess()
  })

  const workloadIds = ['restart', 'remove', 'logs', 'inspect', 'terminal']
  const containerIds = ['restart', 'stop', 'remove', 'logs']

  it.each(workloadIds)('blocks the workload %s action', (id) => {
    const def = findDef(workloadActions, id)
    const ctx = { isBlocked: false, isAdmin: true, isRunning: true, isLive: true, hasEnded: false, isPaused: false }

    expect(def.blockedReason({ serviceId: 'svc-1', name: 'api' } as never, ctx as never))
      .toBeUndefined()

    recordProbeFailure('network error')

    expect(def.blockedReason({ serviceId: 'svc-1', name: 'api' } as never, ctx as never))
      .toBe('controllerUnreachable')
  })

  it.each(containerIds)('blocks the container %s action', (id) => {
    const def = findDef(containerActions, id)
    const ctx = { isBlocked: false, isAdmin: true, isRunning: true, isLive: true, hasEnded: false, isPaused: false }

    recordProbeFailure('network error')

    expect(def.blockedReason({ containerId: 'ctr-1', name: 'api' } as never, ctx as never))
      .toBe('controllerUnreachable')
  })

  it('blocks the node prune preview, which posts a plan request like any other action', () => {
    const def = findDef(nodeActions, 'prune-preview')

    recordProbeFailure('network error')

    expect(def.blockedReason(
      { nodeId: 'node-1', hostname: 'castor' } as never,
      { isOffline: false, isAdmin: true } as never,
    )).toBe('controllerUnreachable')
  })

  it('leaves every action available while only the event stream is down', () => {
    streamConnected.value = false

    const def = findDef(workloadActions, 'restart')

    expect(def.blockedReason(
      { serviceId: 'svc-1', name: 'api' } as never,
      { isBlocked: false, isAdmin: true } as never,
    )).toBeUndefined()
  })

  // Unreachability is reported ahead of the other reasons: it is the one that explains why nothing
  // will happen, and "admin role required" would send a viewer to the wrong conclusion.
  it('outranks the admin and agent-offline reasons', () => {
    recordProbeFailure('network error')

    const def = findDef(workloadActions, 'restart')

    expect(def.blockedReason(
      { serviceId: 'svc-1', name: 'api' } as never,
      { isBlocked: true, isAdmin: false } as never,
    )).toBe('controllerUnreachable')
  })
})

// QA-89: the role gate reads one way on every surface, the palette and row letters included.
describe('actionReasonText', () => {
  const t = (key: string) => key

  it('maps the role gate to the one shared string', () => {
    expect(actionReasonText('adminOnly', t)).toBe('common.adminRequired')
  })

  it('keeps every other reason in the palette namespace', () => {
    expect(actionReasonText('agentOffline', t)).toBe('shell.commandPalette.actionReason.agentOffline')
    expect(actionReasonText(undefined, t)).toBeUndefined()
  })
})
