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

import {
  recordAuthRequired,
  recordProbeFailure,
  recordRestAnswered,
  recordRestError,
  recordRestSuccess,
  type AuthScheme,
} from '@/composables/useConnectionState'

import { classifyFailure, type FailureClass } from '@/lib/responseClass'

import { useAuthToken } from './auth'
import { ApiError } from './errors'

export { errorMessage } from './errors'

// An aborted request is the caller changing its mind — a navigation, a superseded query — not the
// controller failing to answer.
function isAbort(err: unknown): boolean {
  return err instanceof Error && err.name === 'AbortError'
}

// fetch rejects for the failures that say nothing about the request and everything about the
// connection: DNS, a refused socket, a dropped network. That is unreachability, and the whole
// console keys off it — so an ordinary query answers the same question the probe does.
async function sendRequest(
  path: string,
  options: RequestInit,
  headers: Record<string, string>,
): Promise<Response> {
  try {
    // A proxy that has lost the session redirects to its login page. Followed, that page would come
    // back as a 200 of HTML; not followed, it is an opaqueredirect the classifier can name.
    return await fetch(path, { redirect: 'manual', ...options, headers })
  } catch (err) {
    if (!isAbort(err)) {
      recordProbeFailure(err instanceof Error ? err.message : 'request failed')
    }

    throw err
  }
}

// What a failed response does to the connection state, by the class classifyFailure gave it.
// Answered means the controller is not gone, which may clear an earlier unreachable verdict;
// degraded means something the console asked for did not work. Unreachable belongs to the probe and
// to a fetch that never got a response at all.
function recordFailure(failure: FailureClass, challenge: string | undefined): void {
  switch (failure) {
    case 'auth-required':
      recordRestAnswered()
      recordAuthRequired(authScheme(challenge))

      return
    case 'rejected':
    case 'downstream-error':
      recordRestAnswered()

      return
    case 'controller-error':
      recordRestAnswered()
      recordRestError()

      return
    case 'unstructured':
      recordRestError()
  }
}

// What a role refusal triggers. Registered by the session, which owns the identity and imports this
// module, so the client cannot import it back.
let forbiddenListener: (() => void) | null = null

/**
 * registerForbiddenListener names what a 403 with code `forbidden` triggers: the session's check of
 * whether the identity changed. A `csrf_header_required` 403 is the console's own bug, not an answer
 * about who it is, and does not trigger it.
 */
export function registerForbiddenListener(listener: () => void): void {
  forbiddenListener = listener
}

// X-Runhold-CSRF is the controller's CSRF defence for ambient credentials (Basic auth, proxy
// cookies): a cross-site form cannot set a custom header, so every request of ours carries it.
function requestHeaders(options: RequestInit): Record<string, string> {
  const { getToken } = useAuthToken()
  const token = getToken()

  const headers: Record<string, string> = {
    'Content-Type': 'application/json',
    ...(options.headers as Record<string, string>),
    'X-Runhold-CSRF': '1',
  }

  if (token) {
    headers['Authorization'] = `Bearer ${token}`
  }

  return headers
}

// The scheme of a WWW-Authenticate challenge, as the controller writes it: `Basic realm="…"`.
function challengeScheme(response: Response): string | undefined {
  return response.headers.get('WWW-Authenticate')?.trim().split(/\s+/)[0] || undefined
}

function authScheme(challenge: string | undefined): AuthScheme {
  switch (challenge?.toLowerCase()) {
    case 'basic':
      return 'basic'
    case 'bearer':
      return 'bearer'
    default:
      return 'proxy'
  }
}

// The body is JSON when it came from the controller's error writer, and anything at all otherwise.
async function readBody(response: Response): Promise<unknown> {
  try {
    return (await response.json()) as unknown
  } catch {
    return undefined
  }
}

// The error a failed response answers with. The body is read first because it decides the class:
// a 502 carrying the controller's envelope is an agent's trouble, and a bare one is a proxy's.
async function failure(response: Response): Promise<ApiError> {
  const body = await readBody(response)
  const failureClass = classifyFailure(response.status, body)
  const challenge = challengeScheme(response)

  recordFailure(failureClass, challenge)

  const fields = (typeof body === 'object' && body !== null ? body : {}) as Record<string, unknown>
  const code = typeof fields.code === 'string' ? fields.code : String(response.status)
  const message = typeof fields.message === 'string' ? fields.message : response.statusText
  const operationId = typeof fields.operationId === 'string' ? fields.operationId : undefined

  if (response.status === 403 && code === 'forbidden') forbiddenListener?.()

  return new ApiError(response.status, code, message, operationId, failureClass, challenge)
}

export async function apiFetch<T>(path: string, options: RequestInit = {}): Promise<T> {
  if (import.meta.env.VITE_DEMO) {
    const { demoFetch } = await import('@/demo')
    return demoFetch<T>(path, options)
  }

  const response = await sendRequest(path, options, requestHeaders(options))

  if (!response.ok) throw await failure(response)

  recordRestSuccess()

  if (response.status === 204) {
    return undefined as T
  }

  return response.json() as Promise<T>
}

export function appendListParams(q: URLSearchParams, params: { limit?: number; offset?: number }): void {
  if (params.limit != null) q.set('limit', String(params.limit))
  if (params.offset != null) q.set('offset', String(params.offset))
}

export function listUrl(base: string, q: URLSearchParams): string {
  const qs = q.toString()
  return `${base}${qs ? `?${qs}` : ''}`
}

/** A file the controller sends as a download, and the name its Content-Disposition gives it. */
export interface Download {
  blob: Blob
  filename: string
}

// A download carries the same credentials as every other request — a Bearer token cannot ride an
// <a href> — so it is fetched and handed to the caller as a blob rather than navigated to.
export async function apiDownload(path: string, fallbackName: string): Promise<Download> {
  if (import.meta.env.VITE_DEMO) {
    const { demoDownload } = await import('@/demo')
    return demoDownload(path)
  }

  const response = await sendRequest(path, {}, requestHeaders({}))

  if (!response.ok) throw await failure(response)

  recordRestSuccess()

  const named = /filename="([^"]+)"/.exec(response.headers.get('Content-Disposition') ?? '')

  return { blob: await response.blob(), filename: named?.[1] ?? fallbackName }
}
