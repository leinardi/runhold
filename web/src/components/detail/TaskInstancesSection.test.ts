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
import type { Task } from '@/api/tasks'
import TaskInstancesSection from './TaskInstancesSection.vue'
import { mountWithI18n } from '@/test/mount'
import { formatDateTime } from '@/composables/useTimeFormat'

function task(overrides: Partial<Task>): Task {
  return {
    taskId: 'task-1',
    serviceId: 'svc-1',
    slot: 1,
    desiredState: 'running',
    currentState: 'running',
    image: 'traefik:3',
    ...overrides,
  }
}

describe('TaskInstancesSection', () => {
  // A row is a button, so its name is what it opens rather than every cell read in a row.
  it('names each row by what opening it does', () => {
    const wrapper = mountWithI18n(TaskInstancesSection, {
      props: {
        serviceName: 'traefik',
        instances: [task({ containerId: 'c-1' }), task({ taskId: 'task-2', slot: 2, containerId: null })],
      },
      stubs: { NodeChip: true, StatusBadge: true },
    })

    expect(wrapper.findAll('tbody tr').map((row) => row.attributes('aria-label'))).toEqual([
      'Open container detail for traefik.1',
      'Open task details for traefik.2',
    ])
    expect(wrapper.find('.open-hint').text()).toBe('open an instance for full runtime detail →')
    expect(wrapper.find('.ct').text()).toBe('2')
  })

  // QA-157: a global service's or a job's task has no slot, so it reads as its task ID prefix, as
  // `docker service ps` names it, rather than a "?" every such task shares.
  it('names a task without a slot by its task ID prefix', () => {
    const wrapper = mountWithI18n(TaskInstancesSection, {
      props: {
        serviceName: 'agent',
        instances: [task({ taskId: 'abcdefghijklmnopqrstuvwxy', slot: null, containerId: 'c-1' })],
      },
      stubs: { NodeChip: true, StatusBadge: true },
    })

    expect(wrapper.find('tbody th').text()).toBe('agent.abcdefghijkl')
    expect(wrapper.find('tbody tr').attributes('aria-label')).toBe('Open container detail for agent.abcdefghijkl')
  })

  // QA-160: a job task that ran and ended between two collections was never seen running, so it
  // has no start. Its age is unknown, and says why, rather than its finish being read as a start.
  it('reads an unobserved start as unknown, beside when the task ended', () => {
    const wrapper = mountWithI18n(TaskInstancesSection, {
      props: {
        serviceName: 'job-ok',
        instances: [task({
          currentState: 'complete', desiredState: 'complete', startedAt: null, finishedAt: '2026-11-27T10:00:00Z',
        })],
      },
      stubs: { NodeChip: true, StatusBadge: true },
    })

    const age = wrapper.find('[data-label="Age"]')
    expect(age.find('[title]').attributes('title')).toBe('Start not observed: the task ran and ended between two collections, so Runhold never saw it running.')
    expect(age.find('.ended').text()).toBe(`ended ${formatDateTime('2026-11-27T10:00:00Z')}`)
  })

  // A rejected task never ran, so its missing start is not one Runhold failed to observe.
  it('makes no unobserved-start claim for a task that never ran', () => {
    const wrapper = mountWithI18n(TaskInstancesSection, {
      props: {
        serviceName: 'web',
        instances: [task({
          currentState: 'rejected', desiredState: 'shutdown', startedAt: null, finishedAt: '2026-11-27T10:00:00Z',
        })],
      },
      stubs: { NodeChip: true, StatusBadge: true },
    })

    const age = wrapper.find('[data-label="Age"]')
    expect(age.find('[title]').exists()).toBe(false)
    expect(age.find('.ended').exists()).toBe(false)
    expect(age.text()).toBe('—')
  })

  // Swarm reports exit code 0 beside a running container; only an ended task has an exit code.
  it('shows an exit code only for a task that has ended', () => {
    const wrapper = mountWithI18n(TaskInstancesSection, {
      props: {
        serviceName: 'traefik',
        instances: [
          task({ currentState: 'running', exitCode: 0 }),
          task({ taskId: 'task-2', slot: 2, currentState: 'failed', desiredState: 'shutdown', exitCode: 3 }),
        ],
      },
      stubs: { NodeChip: true, StatusBadge: true },
    })

    const health = wrapper.findAll('tbody tr').map((row) => row.find('[data-label="Health / error"]').text())
    expect(health).toEqual(['—', 'exit 3'])
  })

  // QA-73: the list keeps the attempts Swarm retains. A replaced or failed one reads as what
  // became of it, and a task that reached the state Swarm wanted shows no desired-state arrow.
  it('marks history rows as replaced or failed', () => {
    const wrapper = mountWithI18n(TaskInstancesSection, {
      props: {
        serviceName: 'traefik',
        instances: [
          task({ taskId: 'task-new', currentState: 'running', desiredState: 'running' }),
          task({ taskId: 'task-old', currentState: 'shutdown', desiredState: 'shutdown', exitCode: 137 }),
          task({ taskId: 'task-bad', currentState: 'failed', desiredState: 'shutdown', exitCode: 1 }),
        ],
      },
      stubs: { NodeChip: true },
    })

    const rows = wrapper.findAll('tbody tr')
    expect(rows.map((row) => row.findComponent({ name: 'StatusBadge' }).props('status')))
      .toEqual(['running', 'replaced', 'failed'])
    expect(rows.map((row) => row.find('.desired-diff').exists())).toEqual([false, false, false])
  })

  // QA-130: a slot's history rows share its name, so each says how it ended and when.
  it('gives two history rows of one slot distinct names', () => {
    const wrapper = mountWithI18n(TaskInstancesSection, {
      props: {
        serviceName: 'traefik',
        instances: [
          task({ containerId: 'c-1' }),
          task({ taskId: 'task-old-1', containerId: 'c-0', desiredState: 'shutdown', currentState: 'failed', finishedAt: '2026-10-30T16:56:05Z' }),
          task({ taskId: 'task-old-2', containerId: 'c-00', desiredState: 'shutdown', currentState: 'shutdown', finishedAt: '2026-10-30T15:10:00Z' }),
        ],
      },
      stubs: { NodeChip: true, StatusBadge: true },
    })

    const names = wrapper.findAll('tbody tr').map((row) => row.attributes('aria-label'))
    expect(names[0]).toBe('Open container detail for traefik.1')
    expect(names[1]).toContain('failed, finished')
    expect(names[2]).toContain('shutdown, finished')
    expect(new Set(names).size).toBe(3)
  })

  it('tells a draining task apart from the one replacing it in its slot', () => {
    const wrapper = mountWithI18n(TaskInstancesSection, {
      props: {
        serviceName: 'traefik',
        instances: [
          task({ containerId: 'c-new' }),
          task({ taskId: 'task-old', containerId: 'c-old', desiredState: 'shutdown', currentState: 'running', startedAt: '2026-10-30T16:56:05Z' }),
        ],
      },
      stubs: { NodeChip: true, StatusBadge: true },
    })

    const names = wrapper.findAll('tbody tr').map((row) => row.attributes('aria-label'))
    expect(names[1]).toContain('running, started')
    expect(new Set(names).size).toBe(2)
  })
})
