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

import { computed, ref } from 'vue'
import { useQueryClient } from '@tanstack/vue-query'
import { apiFetch, registerForbiddenListener } from '@/api/client'
import { ApiError } from '@/api/errors'
import type { components } from '@/api/types.gen'
import { clearAuthRequired, registerSessionRecovery } from './useConnectionState'
import { resumeEventStream } from './useEventStream'

type Me = components['schemas']['Me']

const user = ref<Me | null>(null)
const isSessionPending = ref(true)
const isAdmin = computed(() => user.value?.role === 'admin')

// The app's query client, bound by the shell, so recovery can drop what the old identity fetched.
let queryClient: ReturnType<typeof useQueryClient> | null = null
// The recovery in flight: every trigger while it runs shares it.
let recovery: Promise<void> | null = null

function initials(name: string): string {
  return name
    .split(/\s+/)
    .slice(0, 2)
    .map((part) => part[0] ?? '')
    .join('')
    .toLowerCase()
}

// Asks /api/me who the console is now. Identity comes back before the console reopens: user is set,
// then every query is reset so nothing fetched under the old identity or role survives, and only
// then does the auth-required state clear and the stream resume. Reopened in the other order, the
// console would render for a moment with no user, or with the old role's data.
//
// A failure leaves the state as it is. A 401 is the console still signed out; anything else is
// recorded by the client's classifier like any other response, and is never read as signed out.
async function recover(): Promise<void> {
  let me: Me

  try {
    me = await apiFetch<Me>('/api/me')
  } catch {
    return
  }

  user.value = me
  void queryClient?.resetQueries()
  clearAuthRequired()
  resumeEventStream()
}

/**
 * recoverSession tries to leave the auth-required state. Single-flight: concurrent triggers — the
 * probe, any ordinary success, the Sign in button — share one request.
 */
export function recoverSession(): Promise<void> {
  recovery ??= recover().finally(() => {
    recovery = null
  })

  return recovery
}

/**
 * forgetUser drops the identity the console was signed in as. The shell calls it on entering the
 * auth-required state, so the account chip names nobody and isAdmin offers nothing while no one is
 * signed in; recovery sets the identity again before the state ends.
 */
export function forgetUser(): void {
  user.value = null
}

function sameIdentity(current: Me, next: Me): boolean {
  return current.subject === next.subject && current.role === next.role && current.source === next.source
}

// The identity check in flight: every 403 while it runs shares it.
let identityCheck: Promise<void> | null = null

// Asks /api/me whether the console is still who it thinks it is. A 403 is what an identity that
// changed underneath the console looks like — a proxy that now forwards another user, a role taken
// away — and a console that kept the old identity would go on offering actions it will be refused.
// A changed identity replaces the user and drops every query fetched under the old one; an
// unchanged one changes nothing. A failure leaves everything as it is, and the auth-required state
// is never touched here: a 403 is an answer about a role, not a sign-in.
async function checkIdentity(): Promise<void> {
  let me: Me

  try {
    me = await apiFetch<Me>('/api/me')
  } catch {
    return
  }

  if (user.value && sameIdentity(user.value, me)) return

  user.value = me
  void queryClient?.resetQueries()
}

/** recheckIdentity runs the identity check, single-flight. */
export function recheckIdentity(): Promise<void> {
  identityCheck ??= checkIdentity().finally(() => {
    identityCheck = null
  })

  return identityCheck
}

/**
 * useSessionRecovery binds recovery to the app: the shell calls it once, so any success while the
 * console needs a sign-in asks /api/me who the console now is.
 */
export function useSessionRecovery(): void {
  queryClient = useQueryClient()
  registerSessionRecovery(() => void recoverSession())
  registerForbiddenListener(() => void recheckIdentity())
}

export function useSession() {
  async function loadSession(): Promise<void> {
    isSessionPending.value = true
    try {
      const me = await apiFetch<Me>('/api/me')
      user.value = me
    } catch (err) {
      // Only an answer that says the console is signed out — a 401, or a proxy's redirect to its
      // login page — clears the user. A controller that failed to answer has said nothing about who
      // is signed in.
      if (err instanceof ApiError && err.failure === 'auth-required') user.value = null
    } finally {
      isSessionPending.value = false
    }
  }

  const userInitials = () => (user.value ? initials(user.value.displayName) : '—')

  return { user, userInitials, isAdmin, isSessionPending, loadSession }
}
