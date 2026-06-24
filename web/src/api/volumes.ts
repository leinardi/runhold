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

export function listVolumes(params: ListVolumesParams = {}, signal?: AbortSignal): Promise<ListVolumesResponse> {
  const q = new URLSearchParams()
  if (params.agentId) q.set('agent_id', params.agentId)
  const qs = q.toString()
  return apiFetch<ListVolumesResponse>(`/api/volumes${qs ? `?${qs}` : ''}`, { signal })
}
