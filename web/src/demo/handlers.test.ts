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

import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { subscribeLogStream, type LogLine } from '@/api/logEvents'
import * as adapter from './adapter'
import { dispatch } from './handlers'

describe('demo handlers', () => {
  it('returns an admin session identity', () => {
    expect(dispatch('GET', '/api/me', new URLSearchParams())).toEqual({
      subject: 'demo-admin',
      displayName: 'roberto',
      role: 'admin',
      source: 'demo',
    })
  })
})

describe('demo log streams', () => {
  beforeEach(() => {
    vi.useFakeTimers()
  })

  afterEach(() => {
    vi.useRealTimers()
  })

  async function streamLines(path: string): Promise<LogLine[]> {
    const { streamId } = dispatch('POST', path, new URLSearchParams()) as { streamId: string }
    const received: LogLine[] = []
    const unsubscribe = subscribeLogStream(streamId, (lines) => received.push(...lines), () => {})
    await vi.advanceTimersByTimeAsync(500)
    unsubscribe()
    return received
  }

  it('attributes a service stream to that service\'s own tasks and nodes', async () => {
    const service = adapter.listServicesData(new URLSearchParams()).items.find((svc) =>
      adapter.listTasksData(new URLSearchParams({ serviceId: svc.serviceId })).items.length > 0)
    expect(service).toBeDefined()

    const tasks = adapter.listTasksData(new URLSearchParams({ serviceId: service!.serviceId, limit: '1000' })).items
    const taskIds = new Set(tasks.map((task) => task.taskId))
    const lines = await streamLines(`/api/services/${service!.serviceId}/logs`)

    expect(lines.length).toBeGreaterThan(0)
    for (const line of lines) {
      expect(taskIds.has(line.task ?? '')).toBe(true)
      expect(line.node).toBeTruthy()
    }
  })

  it('leaves container and agent streams unattributed', async () => {
    const container = adapter.listContainersData(new URLSearchParams()).items[0]
    const agent = adapter.listAgentsData()[0]

    for (const path of [`/api/containers/${container.containerId}/logs`, `/api/agents/${agent.agentId}/logs`]) {
      const lines = await streamLines(path)
      expect(lines.length).toBeGreaterThan(0)
      expect(lines.every((line) => line.task === undefined && line.slot === undefined && line.node === undefined)).toBe(true)
    }
  })
})
