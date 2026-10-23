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

import { describe, it, expect, vi, beforeEach } from 'vitest'
import { listTasks } from './tasks'

const apiFetch = vi.hoisted(() => vi.fn())

vi.mock('@/api/client', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/api/client')>()),
  apiFetch,
}))

// QA-99: the contract spells the task filters in camelCase, and that is what the client sends.
describe('listTasks', () => {
  beforeEach(() => {
    apiFetch.mockReset().mockResolvedValue({ items: [], total: 0 })
  })

  it('sends the filters in the contract\'s camelCase', async () => {
    await listTasks({ serviceId: 'svc-1', nodeId: 'node-1', currentState: 'running' })

    const query = new URL(apiFetch.mock.calls[0]![0] as string, 'http://x').searchParams
    expect(query.get('serviceId')).toBe('svc-1')
    expect(query.get('nodeId')).toBe('node-1')
    expect(query.get('currentState')).toBe('running')
    expect(query.has('service_id') || query.has('node_id') || query.has('current_state')).toBe(false)
  })
})
