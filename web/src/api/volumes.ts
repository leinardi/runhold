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
import { listAllPages } from './listResource'
import type { components } from './types.gen'

export type Volume = components['schemas']['Volume']

export interface ListVolumesParams {
  agentId?: string
}

export interface ListVolumesResponse {
  items: Volume[]
  total: number
}

export const volumeKeys = {
  all: ['volumes'] as const,
  list: (params?: ListVolumesParams) => [...volumeKeys.all, 'list', params ?? {}] as const,
}

// Every volume the filter matches, every page of it: a node routinely holds more volumes than the
// API's default page of 100.
export function listVolumes(params: ListVolumesParams = {}, signal?: AbortSignal): Promise<ListVolumesResponse> {
  return listAllPages((page, pageSignal) => {
    const q = new URLSearchParams()
    if (params.agentId) q.set('agent_id', params.agentId)
    appendListParams(q, page)
    return apiFetch<ListVolumesResponse>(listUrl('/api/volumes', q), { signal: pageSignal })
  }, signal)
}

// agentId is required, not optional: a volume name identifies a volume only together with the node
// it lives on, and the same name routinely exists on several nodes holding different data.
export function inspectVolume(
  volumeName: string,
  agentId: string,
  signal?: AbortSignal,
): Promise<Record<string, unknown>> {
  const q = new URLSearchParams({ agentId })
  return apiFetch<Record<string, unknown>>(
    `/api/volumes/${encodeURIComponent(volumeName)}/inspect?${q.toString()}`,
    { signal },
  )
}
