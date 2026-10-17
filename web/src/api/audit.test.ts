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
import { listAuditEvents } from './audit'
import { ApiError } from './errors'

vi.mock('@/api/auth', () => ({
  useAuthToken: () => ({ getToken: () => null, setToken: vi.fn(), clearToken: vi.fn() }),
}))
vi.mock('@/api/client', async (importOriginal) => {
  const mod = await importOriginal<typeof import('@/api/client')>()
  return { ...mod, apiFetch: vi.fn().mockResolvedValue({ events: [], meta: {} }) }
})

describe('listAuditEvents', () => {
  let apiFetch: ReturnType<typeof vi.fn>

  beforeEach(async () => {
    vi.clearAllMocks()
    const client = await import('@/api/client')
    apiFetch = client.apiFetch as ReturnType<typeof vi.fn>
  })

  it('calls /api/audit with no params', async () => {
    await listAuditEvents()
    expect(apiFetch).toHaveBeenCalledWith('/api/audit', expect.objectContaining({}))
  })

  it('returns the response from apiFetch', async () => {
    const mockResponse = { events: [{ id: '1', action: 'restart' }], meta: { total: 1 } }
    apiFetch.mockResolvedValueOnce(mockResponse)
    const result = await listAuditEvents()
    expect(result).toEqual(mockResponse)
  })

  it('propagates ApiError from apiFetch', async () => {
    apiFetch.mockRejectedValueOnce(new ApiError(403, 'FORBIDDEN', 'Not allowed'))
    await expect(listAuditEvents()).rejects.toBeInstanceOf(ApiError)
  })

  it('appends actor param', async () => {
    await listAuditEvents({ actor: 'alice' })
    const url = apiFetch.mock.calls[0][0] as string
    expect(url).toContain('actor=alice')
  })

  // The search goes to the server, encoded: a container ID or an error text may carry anything.
  it('appends the search as q', async () => {
    await listAuditEvents({ q: '50% & a_b' })
    const url = apiFetch.mock.calls[0][0] as string
    expect(new URL(url, 'http://x').searchParams.get('q')).toBe('50% & a_b')
  })

  it('appends targetType param', async () => {
    await listAuditEvents({ targetType: 'service' })
    const url = apiFetch.mock.calls[0][0] as string
    expect(url).toContain('target_type=service')
  })

  it('appends targetId param', async () => {
    await listAuditEvents({ targetId: 'svc-1' })
    const url = apiFetch.mock.calls[0][0] as string
    expect(url).toContain('target_id=svc-1')
  })

  it('appends action param', async () => {
    await listAuditEvents({ action: 'restart' })
    const url = apiFetch.mock.calls[0][0] as string
    expect(url).toContain('action=restart')
  })

  it('appends result param', async () => {
    await listAuditEvents({ result: 'failure' })
    const url = apiFetch.mock.calls[0][0] as string
    expect(url).toContain('result=failure')
  })

  it('appends since param', async () => {
    await listAuditEvents({ since: '2024-01-01T00:00:00Z' })
    const url = apiFetch.mock.calls[0][0] as string
    expect(url).toContain('since=')
  })

  it('appends until param', async () => {
    await listAuditEvents({ until: '2024-12-31T23:59:59Z' })
    const url = apiFetch.mock.calls[0][0] as string
    expect(url).toContain('until=')
  })

  it('appends limit param', async () => {
    await listAuditEvents({ limit: 50 })
    const url = apiFetch.mock.calls[0][0] as string
    expect(url).toContain('limit=50')
  })

  it('appends offset param', async () => {
    await listAuditEvents({ offset: 100 })
    const url = apiFetch.mock.calls[0][0] as string
    expect(url).toContain('offset=100')
  })

  it('appends multiple params', async () => {
    await listAuditEvents({ actor: 'bob', result: 'success', limit: 20, offset: 0 })
    const url = apiFetch.mock.calls[0][0] as string
    expect(url).toContain('actor=bob')
    expect(url).toContain('result=success')
    expect(url).toContain('limit=20')
    expect(url).toContain('offset=0')
  })

  it('sends limit=0 verbatim', async () => {
    await listAuditEvents({ limit: 0 })
    const url = apiFetch.mock.calls[0][0] as string
    expect(url).toContain('limit=0')
  })

  it('does not append undefined optional params', async () => {
    await listAuditEvents({ actor: undefined, limit: undefined })
    const url = apiFetch.mock.calls[0][0] as string
    expect(url).not.toContain('actor')
    expect(url).not.toContain('limit')
  })
})
