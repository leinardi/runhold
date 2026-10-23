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
import type { Container } from '@/api/containers'
import { containerStatus, taskStatus, type ContainerStatus } from './containerStatus'

type Row = [
  name: string,
  status: string,
  exit: number | null,
  oom: boolean,
  engineError: string | null,
  taskState: string | null,
  taskDesired: string | null,
  want: ContainerStatus,
]

// internal/containerstate/containerstate_test.go's TestClassify, row for row: the server and the
// console read a container the same way.
const ROWS: Row[] = [
  ['running', 'running', null, false, null, null, null, 'running'],
  ['restarting', 'restarting', 1, false, null, null, null, 'restarting'],
  ['paused', 'paused', null, false, null, null, null, 'paused'],

  ['137 no OOM, task failed', 'exited', 137, false, null, 'failed', 'shutdown', 'failed'],
  ['137 no OOM, task replaced', 'exited', 137, false, null, 'shutdown', 'shutdown', 'replaced'],
  ['137 no OOM, no task', 'exited', 137, false, null, null, null, 'stopped'],
  ['143 no OOM, task rejected', 'exited', 143, false, null, 'rejected', 'shutdown', 'failed'],
  ['143 OOM, no task', 'exited', 143, true, null, null, null, 'failed'],
  ['2, task replaced', 'exited', 2, false, null, 'shutdown', 'shutdown', 'replaced'],
  ['1, task failed', 'exited', 1, false, null, 'failed', 'shutdown', 'failed'],
  ['0, task complete', 'exited', 0, false, null, 'complete', 'complete', 'complete'],
  ['3, no task', 'exited', 3, false, null, null, null, 'failed'],

  ['created, no error, 127', 'created', 127, false, null, null, null, 'failed'],
  ['created, error, unknown', 'created', null, false, 'exec: not found', null, null, 'failed'],
  ['created, no error, 0', 'created', 0, false, null, null, null, 'pending'],
  ['created, no error, unknown', 'created', null, false, null, null, null, 'pending'],
  ['dead', 'dead', 0, false, 'driver failed', 'complete', null, 'failed'],

  ['137 with an Engine error, no task', 'exited', 137, false, 'killed', null, null, 'failed'],
  ['exited, unknown code, no task', 'exited', null, false, null, null, null, 'failed'],
  ['0 OOM', 'exited', 0, true, null, null, null, 'failed'],
  ['0, task failed', 'exited', 0, false, null, 'failed', 'shutdown', 'failed'],
  ['143, desired shutdown, still running', 'exited', 143, false, null, 'running', 'shutdown', 'stopped'],
]

describe('containerStatus', () => {
  it.each(ROWS)('%s', (_name, status, exitCode, oomKilled, error, taskState, taskDesiredState, want) => {
    const container: Pick<Container, 'status' | 'exitCode' | 'error' | 'oomKilled' | 'taskState' | 'taskDesiredState'> = {
      status, exitCode, oomKilled, error, taskState, taskDesiredState,
    }

    expect(containerStatus(container)).toBe(want)
  })

  it('reads a container whose task fields are absent as one with no task', () => {
    expect(containerStatus({ status: 'exited', exitCode: 137 })).toBe('stopped')
    expect(containerStatus({ status: 'exited' })).toBe('failed')
  })
})

describe('taskStatus', () => {
  const task = (currentState: string, desiredState: string, exitCode: number | null = null, error: string | null = null) =>
    ({ currentState, desiredState, exitCode, error })

  it.each([
    ['a running task', task('running', 'running'), 'running'],
    ['a task still on its way', task('preparing', 'running'), 'pending'],
    ['a failed task', task('failed', 'shutdown', 1), 'failed'],
    ['a rejected task', task('rejected', 'shutdown'), 'failed'],
    ['a finished job task', task('complete', 'complete', 0), 'complete'],
    ['a task Swarm replaced', task('shutdown', 'shutdown', 137), 'replaced'],
    ['a task stopped outside a rollout', task('shutdown', 'remove', 143), 'stopped'],
    ['an ended task with an exit nothing explains', task('shutdown', 'remove', 2), 'failed'],
  ] as const)('reads %s', (_label, input, want) => {
    expect(taskStatus(input)).toBe(want)
  })
})
