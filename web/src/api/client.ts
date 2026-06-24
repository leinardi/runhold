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

import { useAuthToken } from './auth'
import { ApiError } from './errors'

export { errorMessage } from './errors'

export async function apiFetch<T>(path: string, options: RequestInit = {}): Promise<T> {
  if (import.meta.env.VITE_DEMO) {
    const { demoFetch } = await import('@/demo')
    return demoFetch<T>(path, options)
  }

  const { getToken } = useAuthToken()
  const token = getToken()

  const headers: Record<string, string> = {
    'Content-Type': 'application/json',
    ...(options.headers as Record<string, string>),
  }

  if (token) {
    headers['Authorization'] = `Bearer ${token}`
  }

  const response = await fetch(path, { ...options, headers })

  if (!response.ok) {
    let code = String(response.status)
    let message = response.statusText
    let operationId: string | undefined

    try {
      const body = (await response.json()) as { code?: string; message?: string; operationId?: string }
      code = body.code ?? code
      message = body.message ?? message
      operationId = body.operationId
    } catch {
      // use defaults
    }

    throw new ApiError(response.status, code, message, operationId)
  }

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
