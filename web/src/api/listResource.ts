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

import { apiFetch } from './client'

interface ListResponse<T> {
  items: T[]
  total: number
}

export function createListResource<T>(name: string, path: string) {
  const keys = {
    all: [name] as const,
    list: (params?: Readonly<Record<string, unknown>>) => [name, 'list', params ?? {}] as const,
  }
  function list(signal?: AbortSignal): Promise<ListResponse<T>> {
    return apiFetch<ListResponse<T>>(path, { signal })
  }
  return { keys, list }
}
