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
 * resuming. Never the session's output or input.
 */
interface RememberedSession {
  sessionId: string
  attachmentId: string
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

    return `${STORAGE_PREFIX}:${me.source}:${me.subject}:${toValue(containerId)}`
  }

  function readRemembered(): RememberedSession | null {
    const key = storageKey()
    if (!key) return null

    try {
      const raw = window.sessionStorage.getItem(key)
      if (!raw) return null

      const parsed = JSON.parse(raw) as Partial<RememberedSession>
      if (!parsed.sessionId) return null

      // An empty attachment is meaningful: the session is still there, but the attachment it was
      // last held with was taken away, so resuming has to claim it rather than reclaim it.
      return { sessionId: parsed.sessionId, attachmentId: parsed.attachmentId ?? '' }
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
