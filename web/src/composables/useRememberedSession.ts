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

import { ref, toValue, type MaybeRefOrGetter } from 'vue'
import type { components } from '@/api/types.gen'

type Me = components['schemas']['Me']

const STORAGE_PREFIX = 'runhold.terminal.session'

/**
 * The only thing ever persisted about a terminal session: which session and attachment to offer
 * resuming, and the idle timeout the server gave it, so a resume prompt can say it (QA-120). Never
 * the session's output or input.
 */
interface RememberedSession {
  sessionId: string
  attachmentId: string
  idleTimeoutMs?: number
}

function storageKeyFor(me: Me, containerId: string): string {
  return `${STORAGE_PREFIX}:${me.source}:${me.subject}:${containerId}`
}

function parse(raw: string | null): RememberedSession | null {
  if (!raw) return null

  const parsed = JSON.parse(raw) as Partial<RememberedSession>
  if (!parsed.sessionId) return null

  // An empty attachment is meaningful: the session is still there, but the attachment it was last
  // held with was taken away, so resuming has to claim it rather than reclaim it.
  const session: RememberedSession = { sessionId: parsed.sessionId, attachmentId: parsed.attachmentId ?? '' }
  if (typeof parsed.idleTimeoutMs === 'number') session.idleTimeoutMs = parsed.idleTimeoutMs

  return session
}

/**
 * Whether this identity has a session to resume on a container, for a picker that must choose
 * between several (QA-121) before any terminal for them is mounted.
 */
export function hasRememberedSession(me: Me | null | undefined, containerId: string): boolean {
  if (!me) return false

  try {
    return parse(window.sessionStorage.getItem(storageKeyFor(me, containerId))) !== null
  } catch {
    return false
  }
}

/**
 * The per-tab memory of a terminal session a container's terminal can offer to resume, kept in
 * sessionStorage. The key is scoped to the identity as well as the container: a different operator
 * on the same browser must not be offered a session they cannot attach to. Nothing is read or
 * written while the identity is unknown.
 */
export function useRememberedSession(
  user: MaybeRefOrGetter<Me | null | undefined>,
  containerId: MaybeRefOrGetter<string>,
) {
  const remembered = ref<RememberedSession | null>(null)

  function storageKey(): string | null {
    const me = toValue(user)
    if (!me) return null

    return storageKeyFor(me, toValue(containerId))
  }

  function readRemembered(): RememberedSession | null {
    const key = storageKey()
    if (!key) return null

    try {
      return parse(window.sessionStorage.getItem(key))
    } catch {
      return null
    }
  }

  function remember(info: RememberedSession) {
    const key = storageKey()
    if (!key) return

    try {
      window.sessionStorage.setItem(key, JSON.stringify(info))
    } catch {
      // A browser with storage disabled loses the resume prompt, not the session.
    }
  }

  function forgetSession() {
    remembered.value = null

    const key = storageKey()
    if (!key) return

    try {
      window.sessionStorage.removeItem(key)
    } catch {
      // Nothing to do: the key either never existed or cannot be reached.
    }
  }

  return { remembered, readRemembered, remember, forgetSession }
}
