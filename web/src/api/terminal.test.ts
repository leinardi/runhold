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
import { listTerminalSessions, terminalSessionKeys } from './terminal'
import { endTerminalSession } from './mutations'

vi.mock('@/api/auth', () => ({
  useAuthToken: () => ({ getToken: () => null, setToken: vi.fn(), clearToken: vi.fn() }),
}))
vi.mock('@/api/client', async (importOriginal) => {
  const mod = await importOriginal<typeof import('@/api/client')>()
  return { ...mod, apiFetch: vi.fn().mockResolvedValue({ items: [], total: 0 }) }
})

describe('terminal sessions api', () => {
  let apiFetch: ReturnType<typeof vi.fn>

  beforeEach(async () => {
    vi.clearAllMocks()
    const client = await import('@/api/client')
    apiFetch = client.apiFetch as ReturnType<typeof vi.fn>
  })

  it('lists sessions from /api/terminal/sessions', async () => {
    await listTerminalSessions()
    expect(apiFetch).toHaveBeenCalledWith('/api/terminal/sessions', expect.objectContaining({}))
  })

  it('returns the response from apiFetch', async () => {
    const mockResponse = {
      items: [{ sessionId: 's-1', containerId: 'c-1', state: 'detached' }],
      total: 1,
    }
    apiFetch.mockResolvedValueOnce(mockResponse)
    await expect(listTerminalSessions()).resolves.toEqual(mockResponse)
  })

  it('ends a session with DELETE', async () => {
    await endTerminalSession('s-1')
    expect(apiFetch).toHaveBeenCalledWith('/api/terminal/sessions/s-1', { method: 'DELETE' })
  })

  // The bus event invalidates the whole list, so the keys have to nest under one root.
  it('nests the list key under the root key', () => {
    expect(terminalSessionKeys.list()).toEqual([...terminalSessionKeys.all, 'list'])
  })
})
