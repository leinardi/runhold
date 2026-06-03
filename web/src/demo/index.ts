// Entry point for demo mode. Replaces apiFetch when VITE_DEMO=1.

import { dispatch } from './handlers'

export async function demoFetch<T>(path: string, options: RequestInit = {}): Promise<T> {
  const method = ((options.method ?? 'GET') as string).toUpperCase()
  const qmark = path.indexOf('?')
  const pathname = qmark >= 0 ? path.slice(0, qmark) : path
  const search = qmark >= 0 ? path.slice(qmark + 1) : ''
  const params = new URLSearchParams(search)

  const result = dispatch(method, pathname, params)

  // null signals 204 No Content (matches apiFetch behaviour)
  if (result === null || result === undefined) {
    return undefined as T
  }

  return result as T
}
