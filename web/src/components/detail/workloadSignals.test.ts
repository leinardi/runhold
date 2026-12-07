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
import type { Service } from '@/api/services'
import type { Task } from '@/api/tasks'
import { containerWorkloadSignals, swarmSignals, type SwarmSignalInput } from './workloadSignals'

// Echoes the key, and the named values after it, so a test can see what was interpolated.
const t = (key: string, named?: Record<string, unknown>) =>
  named ? `${key} ${Object.values(named).join(' ')}` : key

function input(service: Partial<Service>, overrides: Partial<SwarmSignalInput> = {}): SwarmSignalInput {
  return {
    blocked: false,
    confirmedOffline: false,
    reachabilityUnknown: false,
    updating: false,
    node: 'castor',
    failed: false,
    service: { serviceId: 's', name: 'traefik', imageRef: 'traefik:3', mode: 'replicated', ...service } as Service,
    tasks: [],
    logDriver: 'json-file',
    logReadable: true,
    ...overrides,
  }
}

describe('swarmSignals', () => {
  // QA-73: a job's task list is its retained history too. An attempt that failed before a retry
  // succeeded is history Swarm has told to shut down, and says nothing about how the job ended.
  it('reads a job whose retry succeeded as completed, despite the failed attempt it retains', () => {
    const task = (taskId: string, currentState: string, desiredState: string) =>
      ({ taskId, serviceId: 's', slot: 1, currentState, desiredState, image: 'traefik:3' }) as Task
    const titles = (tasks: Task[]) =>
      swarmSignals(input({ mode: 'replicated-job' }, { tasks }), t).map((s) => s.title)

    expect(titles([task('t2', 'complete', 'complete'), task('t1', 'failed', 'shutdown')]))
      .toContain('workloads.detail.signals.jobCompleted.title')
    expect(titles([task('t1', 'failed', 'shutdown')]))
      .not.toContain('workloads.detail.signals.jobCompleted.title')
  })

  // A moving rollout raises Update in progress; a paused one waits on an operator, so it does not.
  it('says Update in progress only while a rollout moves', () => {
    const titles = (overrides: Partial<SwarmSignalInput>) => swarmSignals(input({}, overrides), t).map((s) => s.title)

    expect(titles({ updating: true })).toContain('workloads.detail.signals.updating.title')
    expect(titles({ updating: false })).not.toContain('workloads.detail.signals.updating.title')
  })

  it('warns about a completed rollback with the update message', () => {
    expect(swarmSignals(input({ forensics: { rollback: true, rollbackPhase: 'completed', updateMsg: 'rolled back' } }), t))
      .toEqual([{ variant: 'warn', title: 'workloads.detail.signals.rollback.completed', body: 'rolled back' }])
  })

  it('treats a rollback still unfolding as a danger', () => {
    expect(swarmSignals(input({ forensics: { rollback: true, rollbackPhase: 'paused' } }), t)[0])
      .toMatchObject({ variant: 'danger', title: 'workloads.detail.signals.rollback.paused' })
  })

  it('says a registry auth failure rather than letting the state read as current', () => {
    expect(swarmSignals(input({ updateState: 'auth-failed', reason: 'denied' }), t))
      .toEqual([{ variant: 'danger', title: 'workloads.detail.signals.registryAuth.title', body: 'workloads.detail.signals.registryAuth.body denied' }])
  })

  it('names the unreachable node so the banner can lead with its last contact and link to it', () => {
    expect(swarmSignals(input({}, { blocked: true, confirmedOffline: true }), t)[0])
      .toMatchObject({ title: 'workloads.detail.signals.agentOffline.title', node: 'castor' })
  })

  it('orders the banners as the spec lists them', () => {
    const titles = swarmSignals(input(
      { updateState: 'auth-failed', forensics: { rollback: true, rollbackPhase: 'started' } },
      { blocked: true, confirmedOffline: true, logDriver: 'none', logReadable: false },
    ), t).map((signal) => signal.title)

    expect(titles).toEqual([
      'workloads.detail.signals.agentOffline.title',
      'workloads.detail.signals.rollback.detected',
      'workloads.detail.signals.registryAuth.title',
      'workloads.detail.signals.unsupportedLogDriver.title',
    ])
  })
})

describe('containerWorkloadSignals', () => {
  it('raises the agent and log-driver banners a Swarm service would', () => {
    const titles = containerWorkloadSignals(
      { blocked: true, node: 'helios', failed: false, running: 1, desired: 1, logDriver: 'none', logReadable: false },
      t,
    ).map((signal) => signal.title)

    expect(titles).toEqual(['workloads.detail.signals.agentOffline.title', 'workloads.detail.signals.unsupportedLogDriver.title'])
  })

  it('raises none for a healthy workload on a supported driver', () => {
    expect(containerWorkloadSignals({ blocked: false, node: 'castor', failed: false, running: 1, desired: 1, logDriver: 'json-file', logReadable: true }, t))
      .toEqual([])
  })

  // Dual logging: a forwarding driver still reads back from the engine's local cache.
  it('raises no log-driver banner for a forwarding driver that reads back', () => {
    expect(containerWorkloadSignals({ blocked: false, node: 'castor', failed: false, running: 1, desired: 1, logDriver: 'fluentd', logReadable: true }, t))
      .toEqual([])
  })
})
