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
import { defineComponent, watch } from 'vue'
import { flushPromises } from '@vue/test-utils'
import { makeQueryClient, mountWithQuery } from '@/test/mountQuery'
import {
  clearAuthRequired,
  isAuthRequired,
  recordAuthRequired,
  recordRestSuccess,
} from './useConnectionState'
import { apiFetch } from '@/api/client'
import { forgetUser, recheckIdentity, recoverSession, useSession, useSessionRecovery } from './useSession'

const streamMocks = vi.hoisted(() => ({ resumeEventStream: vi.fn() }))

vi.mock('./useEventStream', () => ({ resumeEventStream: streamMocks.resumeEventStream }))

const VIEWER = { subject: 'ada', displayName: 'Ada', role: 'viewer' as const, source: 'reverse_proxy' }
const ADMIN = { ...VIEWER, role: 'admin' as const }

function jsonResponse(status: number, body: unknown, headers: Record<string, string> = {}) {
  return {
    ok: status >= 200 && status < 300,
    status,
    statusText: String(status),
    headers: new Headers(headers),
    json: () => Promise.resolve(body),
  }
}

// One response per request, in order; a second request with nothing left to answer fails the test.
function answerMe(...responses: Array<ReturnType<typeof jsonResponse>>) {
  const fetchMock = vi.fn()
  for (const response of responses) fetchMock.mockResolvedValueOnce(response)
  vi.stubGlobal('fetch', fetchMock)

  return fetchMock
}

function bindRecovery() {
  const queryClient = makeQueryClient()
  const resetQueries = vi.spyOn(queryClient, 'resetQueries')
  const wrapper = mountWithQuery(defineComponent({
    setup() {
      useSessionRecovery()
    },
    template: '<div/>',
  }), { queryClient })

  return { wrapper, resetQueries }
}

describe('useSession recovery', () => {
  beforeEach(() => {
    vi.stubGlobal('localStorage', { getItem: () => null, setItem: () => undefined, removeItem: () => undefined })
    streamMocks.resumeEventStream.mockClear()
    clearAuthRequired()
    recordRestSuccess()
    useSession().user.value = VIEWER
    recordAuthRequired('proxy')
  })

  afterEach(() => {
    vi.unstubAllGlobals()
  })

  // The probe, every ordinary success and the Sign in button can all ask at once.
  it('is single-flight: concurrent triggers share one request', async () => {
    const fetchMock = answerMe(jsonResponse(200, ADMIN))
    const { wrapper } = bindRecovery()

    const first = recoverSession()
    const second = recoverSession()
    recordRestSuccess()
    await Promise.all([first, second])
    await flushPromises()

    expect(first).toBe(second)
    expect(fetchMock).toHaveBeenCalledTimes(1)
    expect(isAuthRequired.value).toBe(false)

    wrapper.unmount()
  })

  // The console never reopens with no user, or with the old one.
  it('restores the user before the auth-required state clears, then resumes the stream', async () => {
    answerMe(jsonResponse(200, ADMIN))
    const { wrapper } = bindRecovery()
    const { user } = useSession()
    const seen: string[] = []
    const stop = watch(isAuthRequired, (required) => {
      if (!required) seen.push(`cleared as ${user.value?.role ?? 'nobody'}`)
    }, { flush: 'sync' })
    streamMocks.resumeEventStream.mockImplementation(() => seen.push('resumed'))

    await recoverSession()

    expect(seen).toEqual(['cleared as admin', 'resumed'])

    stop()
    wrapper.unmount()
  })

  // A changed role takes effect at once, and nothing fetched under the old one survives.
  it('flips a viewer to admin with no reload and resets every query', async () => {
    answerMe(jsonResponse(200, ADMIN))
    const { wrapper, resetQueries } = bindRecovery()
    const { isAdmin } = useSession()

    expect(isAdmin.value).toBe(false)

    await recoverSession()

    expect(isAdmin.value).toBe(true)
    expect(resetQueries).toHaveBeenCalledTimes(1)

    wrapper.unmount()
  })

  // The trigger is any success while signed out: the probe's first answer after the user signed
  // back in elsewhere is enough.
  it('recovers on a success while signed out, with no reload', async () => {
    const fetchMock = answerMe(jsonResponse(200, ADMIN))
    const { wrapper } = bindRecovery()

    recordRestSuccess()
    await flushPromises()

    expect(fetchMock).toHaveBeenCalledWith('/api/me', expect.anything())
    expect(isAuthRequired.value).toBe(false)
    expect(useSession().user.value).toEqual(ADMIN)

    wrapper.unmount()
  })

  it('stays signed out on a 401', async () => {
    answerMe(jsonResponse(401, { code: 'unauthorized', message: 'sign in' }, { 'WWW-Authenticate': 'Basic realm="runhold"' }))
    const { wrapper, resetQueries } = bindRecovery()

    await recoverSession()

    expect(isAuthRequired.value).toBe(true)
    expect(resetQueries).not.toHaveBeenCalled()
    expect(streamMocks.resumeEventStream).not.toHaveBeenCalled()

    wrapper.unmount()
  })

  // A controller that failed to answer has said nothing about who is signed in.
  it('stays signed out on a 503 and keeps the user it had', async () => {
    answerMe(jsonResponse(503, undefined))
    const { wrapper } = bindRecovery()

    await recoverSession()

    expect(isAuthRequired.value).toBe(true)
    expect(useSession().user.value).toEqual(VIEWER)
    expect(streamMocks.resumeEventStream).not.toHaveBeenCalled()

    wrapper.unmount()
  })
})

describe('useSession loadSession', () => {
  beforeEach(() => {
    vi.stubGlobal('localStorage', { getItem: () => null, setItem: () => undefined, removeItem: () => undefined })
    clearAuthRequired()
    useSession().user.value = VIEWER
  })

  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('clears the user only on an answer that says the console is signed out', async () => {
    const { user, loadSession } = useSession()

    answerMe(jsonResponse(503, undefined))
    await loadSession()

    expect(user.value).toEqual(VIEWER)

    answerMe(jsonResponse(401, { code: 'unauthorized', message: 'sign in' }))
    await loadSession()

    expect(user.value).toBeNull()
  })
})

describe('useSession forgetUser', () => {
  // Signed out means signed in as nobody: the chip names no one and no admin action is offered.
  it('drops the identity and the admin role with it', () => {
    const { user, isAdmin, userInitials } = useSession()
    user.value = ADMIN

    forgetUser()

    expect(user.value).toBeNull()
    expect(isAdmin.value).toBe(false)
    expect(userInitials()).toBe('—')
  })
})

describe('useSession identity check on a role refusal', () => {
  const FORBIDDEN = jsonResponse(403, { code: 'forbidden', message: 'admin role required' })

  beforeEach(() => {
    vi.stubGlobal('localStorage', { getItem: () => null, setItem: () => undefined, removeItem: () => undefined })
    clearAuthRequired()
    recordRestSuccess()
    useSession().user.value = ADMIN
  })

  afterEach(() => {
    vi.unstubAllGlobals()
  })

  // The proxy now forwards a viewer, or the role was taken away: the console stops offering what
  // it will be refused, and drops what it fetched as the admin.
  it('takes the changed identity a 403 reveals and resets every query', async () => {
    const fetchMock = answerMe(FORBIDDEN, jsonResponse(200, VIEWER))
    const { wrapper, resetQueries } = bindRecovery()

    await expect(apiFetch('/api/services/s1/restart', { method: 'POST' })).rejects.toMatchObject({ status: 403 })
    await flushPromises()

    expect(fetchMock).toHaveBeenLastCalledWith('/api/me', expect.anything())
    expect(useSession().user.value).toEqual(VIEWER)
    expect(useSession().isAdmin.value).toBe(false)
    expect(resetQueries).toHaveBeenCalledTimes(1)
    // A refusal is about a role, not a sign-in.
    expect(isAuthRequired.value).toBe(false)

    wrapper.unmount()
  })

  it('changes nothing when the identity is the same', async () => {
    useSession().user.value = VIEWER
    answerMe(FORBIDDEN, jsonResponse(200, VIEWER))
    const { wrapper, resetQueries } = bindRecovery()

    await expect(apiFetch('/api/services/s1/restart', { method: 'POST' })).rejects.toMatchObject({ status: 403 })
    await flushPromises()

    expect(useSession().user.value).toEqual(VIEWER)
    expect(resetQueries).not.toHaveBeenCalled()

    wrapper.unmount()
  })

  it.each([
    ['subject', { ...ADMIN, subject: 'grace' }],
    ['source', { ...ADMIN, source: 'local_admin' }],
  ])('treats a changed %s as a changed identity', async (_, next) => {
    answerMe(FORBIDDEN, jsonResponse(200, next))
    const { wrapper, resetQueries } = bindRecovery()

    await expect(apiFetch('/api/x', { method: 'POST' })).rejects.toMatchObject({ status: 403 })
    await flushPromises()

    expect(useSession().user.value).toEqual(next)
    expect(resetQueries).toHaveBeenCalledTimes(1)

    wrapper.unmount()
  })

  // A missing CSRF header is the console's own request at fault, and says nothing about who it is.
  it('does not ask /api/me for a csrf_header_required 403', async () => {
    const fetchMock = answerMe(jsonResponse(403, { code: 'csrf_header_required', message: 'header' }))
    const { wrapper } = bindRecovery()

    await expect(apiFetch('/api/x', { method: 'POST' })).rejects.toMatchObject({ status: 403 })
    await flushPromises()

    expect(fetchMock).toHaveBeenCalledTimes(1)
    expect(useSession().user.value).toEqual(ADMIN)

    wrapper.unmount()
  })

  it('is single-flight: refusals while a check runs share it', async () => {
    const fetchMock = answerMe(jsonResponse(200, ADMIN))
    const { wrapper } = bindRecovery()

    const first = recheckIdentity()
    const second = recheckIdentity()
    await Promise.all([first, second])

    expect(first).toBe(second)
    expect(fetchMock).toHaveBeenCalledTimes(1)

    wrapper.unmount()
  })

  // A check that fails keeps the identity: a controller that did not answer said nothing about it.
  it('keeps the identity when /api/me fails', async () => {
    answerMe(jsonResponse(503, undefined))
    const { wrapper, resetQueries } = bindRecovery()

    await recheckIdentity()

    expect(useSession().user.value).toEqual(ADMIN)
    expect(resetQueries).not.toHaveBeenCalled()

    wrapper.unmount()
  })
})
