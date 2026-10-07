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

// Entry point for demo mode. Replaces apiFetch when VITE_DEMO=1.

import { demoControllerLost } from './controllerLost'
import { dispatch } from './handlers'
import { exportAuditData } from './adapter'
import { ApiError } from '@/api/errors'

export async function demoFetch<T>(path: string, options: RequestInit = {}): Promise<T> {
  // A simulated controller loss fails the way a real one does in the browser: no response at all.
  if (demoControllerLost.value) {
    throw new TypeError('Failed to fetch')
  }

  const method = ((options.method ?? 'GET') as string).toUpperCase()
  const qmark = path.indexOf('?')
  const pathname = qmark >= 0 ? path.slice(0, qmark) : path
  const search = qmark >= 0 ? path.slice(qmark + 1) : ''
  const params = new URLSearchParams(search)

  let body: unknown
  if (typeof options.body === 'string') {
    try {
      body = JSON.parse(options.body)
    } catch {
      body = undefined
    }
  }

  const result = dispatch(method, pathname, params, body)

  // null signals 204 No Content (matches apiFetch behaviour)
  if (result === null || result === undefined) {
    return undefined as T
  }

  return result as T
}

// The one download the demo answers: the audit export, built from the same events the list serves.
export async function demoDownload(path: string): Promise<{ blob: Blob; filename: string }> {
  if (demoControllerLost.value) {
    throw new TypeError('Failed to fetch')
  }

  const [pathname, search = ''] = path.split('?')
  if (pathname !== '/api/audit/export') throw new ApiError(404, 'not_found', 'not found')

  const file = exportAuditData(new URLSearchParams(search))

  return { blob: new Blob([file.body], { type: file.type }), filename: file.filename }
}
