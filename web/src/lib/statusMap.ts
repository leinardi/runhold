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

export type Status =
  | 'running'
  | 'restarting'
  | 'pending'
  | 'paused'
  | 'update-paused'
  | 'failed'
  | 'complete'
  | 'shutdown'
  | 'starting'
  | 'healthy'
  | 'exited'
  | 'stopped'
  | 'scaled-down'
  | 'replaced'
  | 'rejected'
  | 'updating'

const KNOWN: Status[] = [
  'running',
  'restarting',
  'pending',
  'paused',
  'update-paused',
  'failed',
  'complete',
  'shutdown',
  'starting',
  'healthy',
  'exited',
  'stopped',
  'scaled-down',
  'replaced',
  'rejected',
  'updating',
]

// fallow-ignore-next-line unused-export complexity
export function toStatus(raw: string | null | undefined): Status {
  if (!raw) return 'pending'
  const s = raw.toLowerCase()
  if ((KNOWN as string[]).includes(s)) return s as Status
  if (s === 'created') return 'starting'
  if (s === 'dead' || s === 'removing') return 'shutdown'
  if (s === 'allocated' || s === 'assigned' || s === 'accepted' || s === 'preparing' || s === 'ready') return 'pending'
  return 'pending'
}

// The Swarm task states a task never leaves, the same set the agent reads an exit code and a finish
// time from. Swarm reports exit code 0 beside a container that is still running, so an exit code is
// only shown once the task has reached one of these.
const TERMINAL_TASK_STATES = new Set(['complete', 'failed', 'shutdown', 'rejected', 'orphaned', 'remove'])

export function isTerminalTaskState(raw: string | null | undefined): boolean {
  return TERMINAL_TASK_STATES.has((raw ?? '').toLowerCase())
}

/**
 * Whether a task is where Swarm wants it. Both sides are the task's own vocabulary: a container's
 * state never matches a task's desired state. A task Swarm wants shut down or removed has got there
 * once it is in any terminal state.
 */
export function taskReachedDesired(current: string, desired: string): boolean {
  if (current === desired) return true

  return (desired === 'shutdown' || desired === 'remove') && isTerminalTaskState(current)
}

/**
 * Whether a task is one Swarm still wants, rather than a replaced or failed attempt it retains for
 * history: those it has told to shut down.
 */
export function isCurrentTask(task: { desiredState: string }): boolean {
  return task.desiredState !== 'shutdown'
}
