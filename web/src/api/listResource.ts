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

import { apiFetch, appendListParams, listUrl } from './client'

export interface ListResponse<T> {
  items: T[]
  total: number
}

// The API clamps limit to 500 (apierr.ParsePagination), so a whole inventory is paged by offset.
export const LIST_PAGE_SIZE = 500

/** One page of a list, at the given window. */
export type PageFetcher<T> = (
  page: { limit: number; offset: number },
  signal?: AbortSignal,
) => Promise<ListResponse<T>>

// Every item a list holds, fetched page by page until the total the server reports is reached. A
// list endpoint answers 100 items when no limit is asked for, so a page that filters, sorts or
// counts a whole inventory from one unpaged request describes its first hundred rows, not the
// cluster.
export async function listAllPages<T>(
  fetchPage: PageFetcher<T>,
  signal?: AbortSignal,
): Promise<ListResponse<T>> {
  const items: T[] = []
  for (;;) {
    const page = await fetchPage({ limit: LIST_PAGE_SIZE, offset: items.length }, signal)
    items.push(...page.items)
    // An empty page means the inventory shrank while paging; stop rather than loop on a total that
    // can no longer be reached.
    if (items.length >= page.total || page.items.length === 0) break
  }

  return { items, total: items.length }
}

export function createListResource<T>(name: string, path: string) {
  const keys = {
    all: [name] as const,
    list: (params?: Readonly<Record<string, unknown>>) => [name, 'list', params ?? {}] as const,
  }
  // The whole list, every page of it.
  function list(signal?: AbortSignal): Promise<ListResponse<T>> {
    return listAllPages((page, pageSignal) => {
      const q = new URLSearchParams()
      appendListParams(q, page)
      return apiFetch<ListResponse<T>>(listUrl(path, q), { signal: pageSignal })
    }, signal)
  }
  return { keys, list }
}
