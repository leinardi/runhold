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
import { deleteService, runJob } from './mutations'

describe('runJob', () => {
  beforeEach(() => {
    // Node 26 ships an experimental global localStorage that is undefined without
    // --localstorage-file and shadows jsdom's, so apiFetch's token lookup would throw.
    vi.stubGlobal('localStorage', { getItem: () => null, setItem: () => undefined, removeItem: () => undefined })
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue({
      ok: true,
      json: () => Promise.resolve({ runId: 'run-1', status: 'running' }),
    }))
  })

  it('sends no X-Runhold-Override header by default', async () => {
    await runJob('prune')

    const [, init] = vi.mocked(fetch).mock.calls[0]!
    expect((init?.headers as Record<string, string>)['X-Runhold-Override']).toBeUndefined()
  })

  it('override:true sends X-Runhold-Override: true', async () => {
    await runJob('prune', false, true)

    const [url, init] = vi.mocked(fetch).mock.calls[0]!
    expect(url).toBe('/api/jobs/prune/run')
    expect((init?.headers as Record<string, string>)['X-Runhold-Override']).toBe('true')
  })

  it('override:false (default arg) sends no override header', async () => {
    await runJob('prune', true)

    const [, init] = vi.mocked(fetch).mock.calls[0]!
    expect((init?.headers as Record<string, string>)['X-Runhold-Override']).toBeUndefined()
    expect(JSON.parse(init?.body as string)).toEqual({ dryRun: true })
  })
})

describe('deleteService', () => {
  beforeEach(() => {
    vi.stubGlobal('localStorage', { getItem: () => null, setItem: () => undefined, removeItem: () => undefined })
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue({
      ok: true,
      json: () => Promise.resolve({ operationId: 'op-1', status: 'accepted' }),
    }))
  })

  it('sends no X-Runhold-Override header by default', async () => {
    await deleteService('svc-1')

    const [url, init] = vi.mocked(fetch).mock.calls[0]!
    expect(url).toBe('/api/services/svc-1')
    expect(init?.method).toBe('DELETE')
    expect((init?.headers as Record<string, string>)['X-Runhold-Override']).toBeUndefined()
  })

  it('override:true sends X-Runhold-Override: true', async () => {
    await deleteService('svc-1', true)

    const [, init] = vi.mocked(fetch).mock.calls[0]!
    expect((init?.headers as Record<string, string>)['X-Runhold-Override']).toBe('true')
  })
})
