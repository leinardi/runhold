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

import { beforeEach, describe, expect, it, vi } from 'vitest'

import { apiFetch } from './client'
import { stopLogStream } from './logs'

// The controller refuses unsafe requests authenticated by Basic auth or a proxy session unless they
// carry X-Runhold-CSRF (its CSRF defence), so every request apiFetch sends must carry it.
describe('apiFetch CSRF header', () => {
  beforeEach(() => {
    // Node 26 ships an experimental global localStorage that is undefined without
    // --localstorage-file and shadows jsdom's, so apiFetch's token lookup would throw.
    vi.stubGlobal('localStorage', { getItem: () => null, setItem: () => undefined, removeItem: () => undefined })
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue({ ok: true, status: 204 }))
  })

  function sentHeaders(): Record<string, string> {
    const [, init] = vi.mocked(fetch).mock.calls[0]!
    return init?.headers as Record<string, string>
  }

  it('sends X-Runhold-CSRF: 1 on a mutating request', async () => {
    await apiFetch('/api/containers/c1/restart', { method: 'POST' })

    expect(sentHeaders()['X-Runhold-CSRF']).toBe('1')
  })

  it('sends it on the log-stream stop, including the keepalive stop from pagehide', async () => {
    await stopLogStream('s1', { keepalive: true })

    const [, init] = vi.mocked(fetch).mock.calls[0]!
    expect(init?.keepalive).toBe(true)
    expect(sentHeaders()['X-Runhold-CSRF']).toBe('1')
  })

  it('cannot be dropped by caller-supplied headers', async () => {
    await apiFetch('/api/x', { method: 'DELETE', headers: { 'X-Runhold-CSRF': '' } })

    expect(sentHeaders()['X-Runhold-CSRF']).toBe('1')
  })
})
