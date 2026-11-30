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

import type { Container } from '@/api/containers'
import type { Task } from '@/api/tasks'
import { isTerminalTaskState, toStatus, type Status } from './statusMap'

export type ContainerStatus =
  | 'running'
  | 'failed'
  | 'pending'
  | 'paused'
  | 'restarting'
  | 'complete'
  | 'stopped'
  | 'replaced'

type ContainerFacts = Pick<Container, 'status' | 'exitCode' | 'error'> &
  Partial<Pick<Container, 'oomKilled' | 'taskState' | 'taskDesiredState'>>

// The exit codes of a process ended by SIGKILL and SIGTERM, which is how docker stop ends one.
const DELIBERATE_STOP_CODES = new Set([137, 143])

// The badge a container shows for the Engine's raw state, and the Containers page's attention sort,
// so a card's position always agrees with the badge it renders. It is the server's reading
// (internal/containerstate), and containerStatus.test.ts mirrors that package's case table row for
// row.
//
// The order is fixed, and a failure outranks every neutral reading: an OOM kill or a failed task is
// failed whatever the exit code says. Only then is a clean exit complete, a task Swarm shut down to
// replace it replaced, and a SIGTERM or SIGKILL with nothing else to explain it stopped. Any other
// code, or none, is failed: unknown is not success. A created container is pending unless its start
// failed.
// A live container: one with an uptime, and one Stop applies to. docker stop stops a paused or a
// restarting container as it does a running one, so only a container that has ended is already
// stopped (QA-196, QA-197).
const LIVE: ReadonlySet<ContainerStatus> = new Set(['running', 'restarting', 'paused'])

export function isLiveContainer(status: ContainerStatus): boolean {
  return LIVE.has(status)
}

// A container that ran and ended. A pending one (created, or a task still starting) is neither live
// nor ended: it never ran, so it is not running rather than already stopped.
const ENDED: ReadonlySet<ContainerStatus> = new Set(['failed', 'complete', 'stopped', 'replaced'])

export function hasContainerEnded(status: ContainerStatus): boolean {
  return ENDED.has(status)
}

export function containerStatus(container: ContainerFacts): ContainerStatus {
  const s = container.status.toLowerCase()
  if (s === 'running') return 'running'
  if (s === 'restarting') return 'restarting'
  if (s === 'paused') return 'paused'
  if (s === 'created' && !startFailed(container)) return 'pending'

  return endedStatus(container, s)
}

// fallow-ignore-next-line complexity
function endedStatus(container: ContainerFacts, s: string): ContainerStatus {
  const taskState = container.taskState?.toLowerCase() ?? ''
  const taskDesired = container.taskDesiredState?.toLowerCase() ?? ''

  if (s === 'dead' || startFailed(container)) return 'failed'
  if (container.oomKilled) return 'failed'
  if (taskState === 'failed' || taskState === 'rejected') return 'failed'
  if (container.exitCode === 0) return 'complete'
  if (taskDesired === 'shutdown' && taskState === 'shutdown') return 'replaced'
  if (deliberateStop(container.exitCode, container.error)) return 'stopped'

  return 'failed'
}

function startFailed(container: ContainerFacts): boolean {
  if (container.status.toLowerCase() !== 'created') return false

  return !!container.error || (container.exitCode != null && container.exitCode !== 0)
}

function deliberateStop(exitCode: number | null | undefined, error: string | null | undefined): boolean {
  return exitCode != null && !error && DELIBERATE_STOP_CODES.has(exitCode)
}

// A Swarm task's reading, in the same order as a container's: a task that has not ended reads its
// own state, a failed or rejected one is failed, and an ended one is complete, replaced or stopped
// only when nothing says it failed. A task Swarm shut down to replace it is not a red SHUTDOWN.
// fallow-ignore-next-line complexity
export function taskStatus(task: Pick<Task, 'currentState' | 'desiredState' | 'exitCode' | 'error'>): Status {
  const current = task.currentState.toLowerCase()
  if (current === 'failed' || current === 'rejected') return 'failed'
  if (!isTerminalTaskState(current)) return toStatus(current)
  if (current === 'complete' || task.exitCode === 0) return 'complete'
  if (current === 'shutdown' && task.desiredState.toLowerCase() === 'shutdown') return 'replaced'
  if (deliberateStop(task.exitCode, task.error)) return 'stopped'

  return 'failed'
}

type Translate = (key: string, named?: Record<string, unknown>) => string

// A live container is one the Engine is running or restarting (containerstate.Live): only its
// health verdict is about now. Docker keeps a stopped container's last verdict, which is history.
function isLive(container: Pick<Container, 'status'>): boolean {
  return container.status === 'running' || container.status === 'restarting'
}

/** A live container whose health check is failing, as containerstate.Unhealthy reads it. */
export function isUnhealthy(container: Pick<Container, 'status' | 'healthStatus'>): boolean {
  return isLive(container) && container.healthStatus === 'unhealthy'
}

// An instance row's Health / error cell, the most telling fact first: the Engine's error, an OOM
// kill, a live health verdict, the exit code once the container has ended (never while it runs:
// Docker keeps the last run's code), then a restart count. A stopped container's last health
// verdict is history and is not shown.
// fallow-ignore-next-line complexity
export function instanceSummary(
  container: Pick<Container, 'status' | 'healthStatus' | 'restartCount' | 'exitCode' | 'error' | 'oomKilled'>,
  t: Translate,
): string {
  const live = isLive(container)
  if (container.error) return container.error
  if (container.oomKilled) return t('workloads.detail.instances.oomKilled')
  if (live && container.healthStatus) return container.healthStatus
  if (!live && container.exitCode != null) return t('workloads.detail.instances.exitCode', { code: container.exitCode })
  if (container.restartCount > 0) return t('workloads.detail.instances.restarts', { count: container.restartCount })

  return '—'
}
