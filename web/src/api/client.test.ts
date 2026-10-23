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

import {
  authScheme,
  clearAuthRequired,
  connectionState,
  recordProbeFailure,
  recordRestAnswered,
  recordRestError,
  recordRestSuccess,
  streamConnected,
} from '@/composables/useConnectionState'
import { classifyFailure } from '@/lib/responseClass'

import { apiFetch, registerForbiddenListener } from './client'
import { ApiError } from './errors'
import { stopLogStream } from './logs'

vi.mock('@/lib/responseClass', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@/lib/responseClass')>()

  return { ...actual, classifyFailure: vi.fn(actual.classifyFailure) }
})

vi.mock('@/composables/useConnectionState', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@/composables/useConnectionState')>()

  return {
    ...actual,
    recordRestAnswered: vi.fn(actual.recordRestAnswered),
    recordRestError: vi.fn(actual.recordRestError),
  }
})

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

describe('apiFetch failure classification', () => {
  beforeEach(() => {
    vi.stubGlobal('localStorage', { getItem: () => null, setItem: () => undefined, removeItem: () => undefined })
    streamConnected.value = true
    clearAuthRequired()
    recordRestSuccess()
    vi.mocked(classifyFailure).mockClear()
    vi.mocked(recordRestAnswered).mockClear()
    vi.mocked(recordRestError).mockClear()
  })

  function respond(status: number, body: unknown): void {
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue({
      ok: false,
      status,
      statusText: 'status text',
      headers: new Headers(),
      json: () => (body === undefined ? Promise.reject(new SyntaxError('not JSON')) : Promise.resolve(body)),
    }))
  }

  async function failWith(status: number, body: unknown): Promise<ApiError> {
    respond(status, body)

    return apiFetch('/api/x').then(
      () => { throw new Error('expected a failure') },
      (err: unknown) => err as ApiError,
    )
  }

  // One response, one decision, one record: nothing downstream may classify it a second time.
  it('classifies a failed response once and records its outcome once', async () => {
    const err = await failWith(500, { code: 'internal_error', message: 'boom' })

    expect(classifyFailure).toHaveBeenCalledTimes(1)
    expect(recordRestAnswered).toHaveBeenCalledTimes(1)
    expect(recordRestError).toHaveBeenCalledTimes(1)
    expect(err.failure).toBe('controller-error')
    expect(connectionState.value).toBe('degraded')
  })

  // The outcome depends on the body, so nothing may be recorded until the body has been read.
  it('reads the body before recording the outcome', async () => {
    let resolveBody: (body: unknown) => void = () => undefined
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue({
      ok: false,
      status: 502,
      statusText: 'Bad Gateway',
      headers: new Headers(),
      json: () => new Promise((resolve) => { resolveBody = resolve }),
    }))

    const pending = apiFetch('/api/x').then(
      () => { throw new Error('expected a failure') },
      (err: unknown) => err as ApiError,
    )
    await Promise.resolve()
    await Promise.resolve()

    expect(recordRestAnswered).not.toHaveBeenCalled()
    expect(recordRestError).not.toHaveBeenCalled()

    resolveBody({ code: 'no_agent', message: 'no agent' })
    const err = await pending

    expect(err.failure).toBe('downstream-error')
    expect(recordRestAnswered).toHaveBeenCalledTimes(1)
    expect(recordRestError).not.toHaveBeenCalled()
    expect(connectionState.value).toBe('connected')
  })

  it.each([
    [404, { code: 'not_found', message: 'no such workload' }],
    [500, { code: 'docker_unavailable', message: 'engine down' }],
    [502, { code: 'no_agent', message: 'no agent' }],
    [500, { code: 'some_future_code', message: 'new' }],
  ])('does not degrade on %d %o', async (status, body) => {
    const err = await failWith(status, body)

    expect(err.code).toBe(body.code)
    expect(err.message).toBe(body.message)
    expect(connectionState.value).toBe('connected')
  })

  // A proxy's bare 502 is no proof the controller answered, so it cannot end an unreachable verdict.
  it('degrades on an unstructured 5xx without claiming the controller answered', async () => {
    recordProbeFailure('timeout')

    const err = await failWith(502, undefined)

    expect(err.failure).toBe('unstructured')
    expect(err.code).toBe('502')
    expect(err.message).toBe('status text')
    expect(recordRestAnswered).not.toHaveBeenCalled()
    expect(connectionState.value).toBe('unreachable')
  })

  // A 401 is a sign-in the console needs, not a health problem: it is never degraded, and the
  // challenge names the scheme the auth-required state asks for.
  it.each([
    ['Basic realm="runhold"', 'basic'],
    ['Bearer', 'bearer'],
    [null, 'proxy'],
  ])('reports a 401 with challenge %s as auth-required for %s, without degrading', async (header, scheme) => {
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue({
      ok: false,
      status: 401,
      statusText: 'Unauthorized',
      headers: new Headers(header === null ? {} : { 'WWW-Authenticate': header }),
      json: () => Promise.resolve({ code: 'unauthorized', message: 'sign in' }),
    }))

    const err = await apiFetch('/api/x').then(
      () => { throw new Error('expected a failure') },
      (e: unknown) => e as ApiError,
    )

    expect(err.failure).toBe('auth-required')
    expect(err.challenge).toBe(header === null ? undefined : header.split(' ')[0])
    expect(recordRestError).not.toHaveBeenCalled()
    expect(connectionState.value).toBe('unauthenticated')
    expect(authScheme.value).toBe(scheme)
  })

  // A proxy that lost the session redirects to its login page. Not followed, that is an
  // opaqueredirect: status 0, no body.
  it('asks fetch not to follow redirects, and reads a redirect as a sign-in the console needs', async () => {
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue({
      ok: false,
      type: 'opaqueredirect',
      status: 0,
      statusText: '',
      headers: new Headers(),
      json: () => Promise.reject(new SyntaxError('no body')),
    }))

    const err = await apiFetch('/api/x').then(
      () => { throw new Error('expected a failure') },
      (e: unknown) => e as ApiError,
    )

    const [, init] = vi.mocked(fetch).mock.calls[0]!
    expect(init?.redirect).toBe('manual')
    expect(err.failure).toBe('auth-required')
    expect(connectionState.value).toBe('unauthenticated')
  })
})

// A 403 forbidden may be an identity that changed underneath the console, so it asks the session to
// check; nothing else does.
describe('apiFetch role refusal', () => {
  const listener = vi.fn()

  beforeEach(() => {
    vi.stubGlobal('localStorage', { getItem: () => null, setItem: () => undefined, removeItem: () => undefined })
    clearAuthRequired()
    recordRestSuccess()
    listener.mockReset()
    registerForbiddenListener(listener)
  })

  async function failWith(status: number, body: unknown): Promise<ApiError> {
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue({
      ok: false,
      status,
      statusText: 'status text',
      headers: new Headers(),
      json: () => (body === undefined ? Promise.reject(new SyntaxError('not JSON')) : Promise.resolve(body)),
    }))

    return apiFetch('/api/x', { method: 'POST' }).then(
      () => { throw new Error('expected a failure') },
      (err: unknown) => err as ApiError,
    )
  }

  it('asks for an identity check on a 403 forbidden, and keeps the code on the error', async () => {
    const err = await failWith(403, { code: 'forbidden', message: 'admin role required' })

    expect(listener).toHaveBeenCalledTimes(1)
    expect(err.code).toBe('forbidden')
  })

  it.each([
    ['a csrf_header_required 403', 403, { code: 'csrf_header_required', message: 'header' }],
    ['a 403 without the envelope', 403, undefined],
    ['a 401', 401, { code: 'unauthorized', message: 'sign in' }],
    ['a 409 forbidden-looking code', 409, { code: 'forbidden', message: 'conflict' }],
  ])('does not for %s', async (_, status, body) => {
    await failWith(status, body)

    expect(listener).not.toHaveBeenCalled()
  })
})
