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
import { containerKeys, listAllContainers } from './containers'
import { makeContainer } from '@/test/fixtures'

const apiFetch = vi.hoisted(() => vi.fn())

vi.mock('@/api/client', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/api/client')>()),
  apiFetch,
}))

function params(call: unknown[]): URLSearchParams {
  return new URL(call[0] as string, 'http://x').searchParams
}

describe('listAllContainers', () => {
  beforeEach(() => {
    apiFetch.mockReset()
  })

  it('sends the filter on every page and pages past 500', async () => {
    const inventory = Array.from({ length: 700 }, (_, i) => makeContainer({ containerId: `c${i}` }))
    apiFetch.mockImplementation((url: string) => {
      const q = new URL(url, 'http://x').searchParams
      const offset = Number(q.get('offset') ?? 0)

      return Promise.resolve({ items: inventory.slice(offset, offset + Number(q.get('limit'))), total: 700 })
    })

    const result = await listAllContainers({ serviceId: 'svc-1' })

    expect(apiFetch).toHaveBeenCalledTimes(2)
    for (const call of apiFetch.mock.calls) {
      expect(params(call).get('service_id')).toBe('svc-1')
      expect(params(call).get('limit')).toBe('500')
    }
    expect(params(apiFetch.mock.calls[1]!).get('offset')).toBe('500')
    expect(result.items).toHaveLength(700)
    expect(result.total).toBe(700)
  })

  // The inventory shrank while paging: the total the first page reported can no longer be reached.
  it('stops on an empty page', async () => {
    const first = Array.from({ length: 500 }, (_, i) => makeContainer({ containerId: `c${i}` }))
    apiFetch
      .mockResolvedValueOnce({ items: first, total: 900 })
      .mockResolvedValueOnce({ items: [], total: 900 })

    const result = await listAllContainers({ serviceId: 'svc-1' })

    expect(apiFetch).toHaveBeenCalledTimes(2)
    expect(params(apiFetch.mock.calls[1]!).get('service_id')).toBe('svc-1')
    expect(result.items).toHaveLength(500)
    expect(result.total).toBe(500)
  })

  it('reads the whole inventory with no filter', async () => {
    apiFetch.mockResolvedValue({ items: [makeContainer()], total: 1 })

    await listAllContainers()

    expect(apiFetch).toHaveBeenCalledTimes(1)
    expect(params(apiFetch.mock.calls[0]!).has('service_id')).toBe(false)
  })

  it('passes the abort signal to every page', async () => {
    apiFetch.mockResolvedValue({ items: [makeContainer()], total: 1 })
    const controller = new AbortController()

    await listAllContainers({}, controller.signal)

    expect(apiFetch.mock.calls[0]![1]).toEqual({ signal: controller.signal })
  })
})

describe('containerKeys.inventory', () => {
  // Every inventory key sits under the root the event stream invalidates on inventory.updated.
  it('keys each filter apart under the containers root', () => {
    const whole = containerKeys.inventory()
    const service = containerKeys.inventory({ serviceId: 'svc-1' })

    expect(whole).toEqual(['containers', 'inventory', {}])
    expect(service).toEqual(['containers', 'inventory', { serviceId: 'svc-1' }])
    expect(service.slice(0, containerKeys.all.length)).toEqual([...containerKeys.all])
  })
})
