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
import type { Task } from '@/api/tasks'
import { makeContainer } from '@/test/fixtures'
import { mountWithI18n } from '@/test/mount'
import ContainerSignals from './ContainerSignals.vue'
import Signal from './Signal.vue'

function signals(container: Partial<Container>, swarmTask?: Partial<Task>) {
  const wrapper = mountWithI18n(ContainerSignals, {
    props: {
      container: makeContainer(container),
      agentStatus: 'online',
      swarmTask: swarmTask as Task | undefined,
      logDriver: 'json-file',
      logReadable: true,
      nodeLabel: 'node-1',
      parentWorkloadId: null,
      parentWorkloadName: null,
    },
    stubs: { ActionBtn: true },
  })

  // The first signal is the ownership one every container carries; the rest are its state.
  return wrapper.findAllComponents(Signal).slice(1).map((sig) => ({
    variant: sig.props('variant'),
    title: sig.props('title'),
  }))
}

function bodies(container: Partial<Container>, swarmTask?: Partial<Task>): string[] {
  const wrapper = mountWithI18n(ContainerSignals, {
    props: {
      container: makeContainer(container),
      agentStatus: 'online',
      swarmTask: swarmTask as Task | undefined,
      logDriver: 'json-file',
      logReadable: true,
      nodeLabel: 'node-1',
      parentWorkloadId: null,
      parentWorkloadName: null,
    },
    stubs: { ActionBtn: true },
  })

  return wrapper.findAllComponents(Signal).slice(1).map((sig) => sig.text())
}

// QA-62: the banner follows the container's reading, and the desired-state mismatch compares the
// task's own states.
describe('ContainerSignals', () => {
  // QA-198: the Swarm ownership signal reads as the spec words it, and says Swarm recreates a
  // stopped or removed task, where it said a restart or stop here affects only this instance.
  it('words the Swarm ownership signal as the spec does', () => {
    const wrapper = mountWithI18n(ContainerSignals, {
      props: {
        container: makeContainer({ serviceId: 'svc-1' }),
        agentStatus: 'online',
        swarmTask: undefined,
        logDriver: 'json-file',
        logReadable: true,
        nodeLabel: 'node-1',
        parentWorkloadId: null,
        parentWorkloadName: null,
      },
      stubs: { ActionBtn: true },
    })

    const ownership = wrapper.findAllComponents(Signal)[0]!
    expect(ownership.props('title')).toBe('Swarm-managed container.')
    expect(ownership.text()).toContain('Swarm recreates a stopped or removed task.')
    expect(ownership.text()).not.toContain('affects only this instance')
  })

  it('raises a danger banner for a failed container', () => {
    expect(signals({ status: 'exited', exitCode: 3 })).toEqual([{ variant: 'danger', title: 'Container failed' }])
  })

  it('raises nothing for a clean exit', () => {
    expect(signals({ status: 'exited', exitCode: 0 }, { currentState: 'complete', desiredState: 'complete' })).toEqual([])
  })

  it('reads a deliberate stop as neutral information', () => {
    expect(signals({ status: 'exited', exitCode: 143, oomKilled: false })).toEqual([{ variant: 'info', title: 'Container stopped' }])
  })

  it('reads a task Swarm replaced as neutral information, with no mismatch', () => {
    expect(signals(
      { status: 'exited', exitCode: 137, taskState: 'shutdown', taskDesiredState: 'shutdown' },
      { currentState: 'shutdown', desiredState: 'shutdown' },
    )).toEqual([{ variant: 'info', title: 'Task replaced' }])
  })

  it('names the OOM kill and the failure for an OOM-killed container', () => {
    expect(signals({ status: 'exited', exitCode: 137, oomKilled: true })).toEqual([
      { variant: 'danger', title: 'Killed: out of memory' },
      { variant: 'danger', title: 'Container failed' },
    ])
  })

  it('takes a failed task from the Task when the container row has no task state yet', () => {
    expect(signals({ status: 'exited', exitCode: 137 }, { currentState: 'failed', desiredState: 'shutdown' }))
      .toEqual([{ variant: 'danger', title: 'Container failed' }])
  })

  it('shows the mismatch only while the task has not reached its desired state', () => {
    expect(signals({ status: 'created', exitCode: null, error: null }, { currentState: 'preparing', desiredState: 'running' }))
      .toEqual([
        { variant: 'info', title: 'Container starting' },
        { variant: 'info', title: 'Desired state mismatch' },
      ])
    expect(signals({ status: 'running' }, { currentState: 'running', desiredState: 'running' })).toEqual([])
    expect(signals({ status: 'exited', exitCode: 1 }, { currentState: 'failed', desiredState: 'shutdown' }))
      .toEqual([{ variant: 'danger', title: 'Container failed' }])
  })

})

// QA-124: each signal says what is true of this container.
describe('ContainerSignals, QA-124', () => {
  it('says a created container that never ran is not started, not starting', () => {
    expect(signals({ status: 'created', exitCode: null, error: null, startedAt: null }))
      .toEqual([{ variant: 'info', title: 'Container created — not started yet' }])
    expect(bodies({ status: 'created', exitCode: null, error: null, startedAt: null })[0])
      .toContain('Logs, health and a terminal arrive once it is started')
  })

  it('keeps the starting copy for a container on its way up', () => {
    expect(signals({ status: 'created', exitCode: null, error: null, startedAt: '2026-06-01T09:14:03Z' }))
      .toEqual([{ variant: 'info', title: 'Container starting' }])
  })

  it('says when a failed or stopped run finished, from the container or else its task', () => {
    expect(bodies({ status: 'exited', exitCode: 3, finishedAt: '2026-06-01T09:14:03Z' })[0])
      .toMatch(/Exit code 3 · finished .*2026/)
    expect(bodies({ status: 'exited', exitCode: 143, finishedAt: null }, { currentState: 'shutdown', desiredState: 'running', finishedAt: '2026-06-01T09:14:03Z' } as Partial<Task>)
      .find((body) => body.includes('Exit code 143'))).toMatch(/finished .*2026/)
    expect(bodies({ status: 'exited', exitCode: 3, finishedAt: null })[0]).toBe('Container failedExit code 3.')
  })

  it('warns that a live container is unhealthy, and not a stopped one', () => {
    expect(signals({ status: 'running', healthStatus: 'unhealthy' }))
      .toEqual([{ variant: 'warn', title: 'Container unhealthy' }])
    expect(bodies({ status: 'running', healthStatus: 'unhealthy' })[0]).toContain('Open Health checks')
    expect(bodies({ status: 'running', healthStatus: 'unhealthy' })[0]).toContain('Logs')
    expect(signals({ status: 'exited', exitCode: 143, healthStatus: 'unhealthy' }))
      .toEqual([{ variant: 'info', title: 'Container stopped' }])
  })
})
