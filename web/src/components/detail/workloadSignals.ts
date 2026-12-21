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

import type { Service } from '@/api/services'
import type { Task } from '@/api/tasks'
import { isCurrentTask } from '@/lib/statusMap'
import { controllerText } from '@/lib/controllerText'

export interface DetailSignal {
  variant: 'danger' | 'warn' | 'info' | 'ok'
  title: string
  body: string
  /** The controller's own words, when the body says them in another language. */
  original?: string
  /** The node whose agent is unreachable: the signal leads with its last contact and links to it. */
  node?: string
}

export interface SwarmSignalInput {
  blocked: boolean
  confirmedOffline: boolean
  reachabilityUnknown: boolean
  /**
   * A rollout is moving. Only that raises Update in progress: a paused one is going nowhere until an
   * operator resumes or rolls it back, though both hold the overlapping actions.
   */
  updating: boolean
  /** The node the agent-offline banner names. */
  node: string
  failed: boolean
  service: Service
  tasks: Task[]
  logDriver: string | null | undefined
  /** False only when the driver cannot be read back (lib/containerInspect.ts, logDriverReadable). */
  logReadable: boolean | null | undefined
}

type Translate = (key: string, named?: Record<string, unknown>) => string

function unreadableLogs(input: { logDriver: string | null | undefined, logReadable: boolean | null | undefined }, t: Translate): DetailSignal | null {
  return input.logDriver && input.logReadable === false
    ? { variant: 'warn', title: t('workloads.detail.signals.unsupportedLogDriver.title'), body: t('workloads.detail.signals.unsupportedLogDriver.body', { driver: input.logDriver }) }
    : null
}

function agentOffline(node: string, t: Translate): DetailSignal {
  return { variant: 'warn', title: t('workloads.detail.signals.agentOffline.title'), body: t('workloads.detail.signals.agentOffline.body'), node }
}

function reachability(input: SwarmSignalInput, t: Translate): DetailSignal | null {
  if (!input.blocked) return null
  const node = input.node
  return !input.confirmedOffline && input.reachabilityUnknown
    ? { variant: 'warn', title: t('workloads.detail.signals.reachabilityUnknown.title'), body: t('workloads.detail.signals.reachabilityUnknown.body', { node }) }
    : agentOffline(node, t)
}

// The title names the phase; a completed rollback has already put the previous spec back, so it is
// a warning about what happened rather than a danger still unfolding.
function rollback(service: Service, t: Translate): DetailSignal | null {
  const forensics = service.forensics
  if (!forensics?.rollback) return null
  const phase = forensics.rollbackPhase
  const title = phase === 'completed'
    ? t('workloads.detail.signals.rollback.completed')
    : phase === 'paused' ? t('workloads.detail.signals.rollback.paused') : t('workloads.detail.signals.rollback.detected')
  return { variant: phase === 'completed' ? 'warn' : 'danger', title, body: forensics.updateMsg ?? '' }
}

// Read from the tasks Swarm still wants: the task list is the job's retained history too, and an
// attempt that failed before a retry succeeded says nothing about how the job ended.
function jobCompleted(input: SwarmSignalInput): boolean {
  const current = input.tasks.filter(isCurrentTask)

  return !!input.service.mode?.endsWith('-job')
    && current.length > 0
    && current.every((task) => task.currentState === 'complete')
}

function registryAuth(service: Service, t: Translate): DetailSignal {
  const { text, original } = controllerText(service.reason, t('workloads.detail.signals.registryAuth.fallback'))

  return { variant: 'danger', title: t('workloads.detail.signals.registryAuth.title'), body: t('workloads.detail.signals.registryAuth.body', { reason: text }), original }
}

/** The Swarm detail's state banners, in the spec's priority order (workloads.md § Signals). */
export function swarmSignals(input: SwarmSignalInput, t: Translate): DetailSignal[] {
  const { service } = input
  const signals: (DetailSignal | null)[] = [
    reachability(input, t),
    input.failed
      ? { variant: 'danger', title: t('workloads.detail.signals.failed.title'), body: t('workloads.detail.signals.failed.body', { running: service.replicasRunning ?? 0, desired: service.replicasDesired ?? 0 }) }
      : null,
    input.updating
      ? { variant: 'info', title: t('workloads.detail.signals.updating.title'), body: t('workloads.detail.signals.updating.body') }
      : null,
    rollback(service, t),
    service.updateState === 'auth-failed' ? registryAuth(service, t) : null,
    jobCompleted(input)
      ? { variant: 'info', title: t('workloads.detail.signals.jobCompleted.title'), body: t('workloads.detail.signals.jobCompleted.body') }
      : null,
    unreadableLogs(input, t),
  ]
  return signals.filter((signal): signal is DetailSignal => signal !== null)
}

export interface ContainerWorkloadSignalInput {
  blocked: boolean
  node: string
  failed: boolean
  running: number
  desired: number
  /** The named instance's log driver, the one the Logs support section reads. */
  logDriver: string | null | undefined
  logReadable: boolean | null | undefined
}

/**
 * The banners the spec lists that a Compose or standalone workload can raise: the same agent,
 * failure and log-driver signals as a Swarm service, in the same order and words.
 */
export function containerWorkloadSignals(input: ContainerWorkloadSignalInput, t: Translate): DetailSignal[] {
  const signals: (DetailSignal | null)[] = [
    input.blocked ? agentOffline(input.node, t) : null,
    input.failed
      ? { variant: 'danger', title: t('workloads.detail.signals.failed.title'), body: t('workloads.detail.signals.failed.body', { running: input.running, desired: input.desired }) }
      : null,
    unreadableLogs(input, t),
  ]
  return signals.filter((signal): signal is DetailSignal => signal !== null)
}
