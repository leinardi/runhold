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
import { createListResource, listAllPages, LIST_PAGE_SIZE } from './listResource'
import { listVolumes } from './volumes'

const apiFetch = vi.hoisted(() => vi.fn())

vi.mock('@/api/client', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/api/client')>()),
  apiFetch,
}))

function params(call: unknown[]): URLSearchParams {
  return new URL(call[0] as string, 'http://x').searchParams
}

// A server holding `count` rows, answering each request with the window it asks for.
function serve(count: number) {
  const rows = Array.from({ length: count }, (_, i) => ({ id: `r${i}` }))
  apiFetch.mockImplementation((url: string) => {
    const q = new URL(url, 'http://x').searchParams
    const offset = Number(q.get('offset') ?? 0)
    const limit = Number(q.get('limit') ?? 100)

    return Promise.resolve({ items: rows.slice(offset, offset + limit), total: count })
  })
}

describe('listAllPages', () => {
  it('pages until the total is reached', async () => {
    const fetchPage = vi.fn((page: { limit: number; offset: number }) =>
      Promise.resolve({ items: Array.from({ length: Math.min(page.limit, 1200 - page.offset) }, () => 1), total: 1200 }))

    const result = await listAllPages(fetchPage)

    expect(fetchPage.mock.calls.map(([page]) => page)).toEqual([
      { limit: LIST_PAGE_SIZE, offset: 0 },
      { limit: LIST_PAGE_SIZE, offset: 500 },
      { limit: LIST_PAGE_SIZE, offset: 1000 },
    ])
    expect(result).toEqual({ items: expect.any(Array), total: 1200 })
    expect(result.items).toHaveLength(1200)
  })

  // The inventory shrank while paging: the total the first page reported can no longer be reached.
  it('stops on an empty page', async () => {
    const fetchPage = vi.fn()
      .mockResolvedValueOnce({ items: Array.from({ length: 500 }, () => 1), total: 900 })
      .mockResolvedValueOnce({ items: [], total: 900 })

    const result = await listAllPages(fetchPage)

    expect(fetchPage).toHaveBeenCalledTimes(2)
    expect(result.total).toBe(500)
  })

  it('hands the abort signal to every page', async () => {
    const fetchPage = vi.fn().mockResolvedValue({ items: [1], total: 1 })
    const controller = new AbortController()

    await listAllPages(fetchPage, controller.signal)

    expect(fetchPage.mock.calls[0]![1]).toBe(controller.signal)
  })
})

describe('createListResource', () => {
  beforeEach(() => {
    apiFetch.mockReset()
  })

  // A list endpoint answers its first 100 rows when no limit is asked for; the lab has 961 volumes.
  it('lists every row, not the server\'s default page', async () => {
    serve(961)
    const { list } = createListResource<{ id: string }>('networks', '/api/networks')

    const result = await list()

    expect(result.items).toHaveLength(961)
    expect(apiFetch.mock.calls.map((call) => params(call).get('offset'))).toEqual(['0', '500'])
    expect(apiFetch.mock.calls.every((call) => (call[0] as string).startsWith('/api/networks?'))).toBe(true)
  })
})

describe('listVolumes', () => {
  beforeEach(() => {
    apiFetch.mockReset()
  })

  it('pages the whole inventory and keeps the agent filter on every page', async () => {
    serve(961)

    const result = await listVolumes({ agentId: 'agent-1' })

    expect(result.items).toHaveLength(961)
    expect(apiFetch).toHaveBeenCalledTimes(2)
    for (const call of apiFetch.mock.calls) {
      expect(params(call).get('agent_id')).toBe('agent-1')
      expect(params(call).get('limit')).toBe('500')
    }
  })
})
