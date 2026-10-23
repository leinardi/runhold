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
})
