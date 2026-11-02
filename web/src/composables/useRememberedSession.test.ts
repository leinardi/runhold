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

import { afterEach, describe, expect, it, vi } from 'vitest'
import { ref } from 'vue'
import { hasRememberedSession, useRememberedSession } from './useRememberedSession'

const admin = { source: 'local', subject: 'admin', role: 'admin', displayName: 'Admin' } as never

describe('useRememberedSession', () => {
  afterEach(() => {
    window.sessionStorage.clear()
    vi.restoreAllMocks()
  })

  it('remembers a session under the identity- and container-scoped key', () => {
    const { remember, readRemembered } = useRememberedSession(admin, 'ctr-1')

    remember({ sessionId: 's1', attachmentId: 'a1' })

    expect(window.sessionStorage.getItem('runhold.terminal.session:local:admin:ctr-1'))
      .toBe(JSON.stringify({ sessionId: 's1', attachmentId: 'a1' }))
    expect(readRemembered()).toEqual({ sessionId: 's1', attachmentId: 'a1' })
    expect(useRememberedSession(admin, 'ctr-2').readRemembered()).toBeNull()
  })

  it('touches no storage while the identity is unknown', () => {
    const user = ref(null)
    const setItem = vi.spyOn(Storage.prototype, 'setItem')
    const getItem = vi.spyOn(Storage.prototype, 'getItem')
    const { remember, readRemembered, forgetSession } = useRememberedSession(user, 'ctr-1')

    remember({ sessionId: 's1', attachmentId: 'a1' })
    expect(readRemembered()).toBeNull()
    forgetSession()

    expect(setItem).not.toHaveBeenCalled()
    expect(getItem).not.toHaveBeenCalled()
  })

  it('reads a missing attachment as empty and ignores entries without a session', () => {
    const key = 'runhold.terminal.session:local:admin:ctr-1'
    const { readRemembered } = useRememberedSession(admin, 'ctr-1')

    window.sessionStorage.setItem(key, JSON.stringify({ sessionId: 's1' }))
    expect(readRemembered()).toEqual({ sessionId: 's1', attachmentId: '' })

    window.sessionStorage.setItem(key, JSON.stringify({ attachmentId: 'a1' }))
    expect(readRemembered()).toBeNull()

    window.sessionStorage.setItem(key, '{not json')
    expect(readRemembered()).toBeNull()
  })

  it('forgets both the stored entry and the in-memory one', () => {
    const { remembered, remember, forgetSession } = useRememberedSession(admin, 'ctr-1')

    remember({ sessionId: 's1', attachmentId: 'a1' })
    remembered.value = { sessionId: 's1', attachmentId: 'a1' }
    forgetSession()

    expect(remembered.value).toBeNull()
    expect(window.sessionStorage.getItem('runhold.terminal.session:local:admin:ctr-1')).toBeNull()
  })

  // QA-120: the idle timeout travels with the session, so a resume can say it before re-attaching.
  it('keeps the idle timeout with the session', () => {
    const { remember, readRemembered } = useRememberedSession(admin, 'ctr-1')

    remember({ sessionId: 's1', attachmentId: 'a1', idleTimeoutMs: 1_800_000 })

    expect(readRemembered()).toEqual({ sessionId: 's1', attachmentId: 'a1', idleTimeoutMs: 1_800_000 })
  })

  // QA-121: a picker asks before any terminal is mounted, and only about this identity's sessions.
  it('answers whether an identity has a session to resume on a container', () => {
    useRememberedSession(admin, 'ctr-1').remember({ sessionId: 's1', attachmentId: '' })
    const other = { source: 'local', subject: 'bob', role: 'admin', displayName: 'Bob' } as never

    expect(hasRememberedSession(admin, 'ctr-1')).toBe(true)
    expect(hasRememberedSession(admin, 'ctr-2')).toBe(false)
    expect(hasRememberedSession(other, 'ctr-1')).toBe(false)
    expect(hasRememberedSession(null, 'ctr-1')).toBe(false)
  })
})
