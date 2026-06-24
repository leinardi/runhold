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
import type { components } from './types.gen'

export type Task = components['schemas']['Task'] & { imageDigest?: string | null }

export interface ListTasksParams {
  serviceId?: string
  nodeId?: string
  currentState?: string
  limit?: number
  offset?: number
}

export interface ListTasksResponse {
  items: Task[]
  total: number
}

export const taskKeys = {
  all: ['tasks'] as const,
  list: (params?: ListTasksParams) => [...taskKeys.all, 'list', params ?? {}] as const,
  detail: (id: string) => [...taskKeys.all, 'detail', id] as const,
}

export function getTask(taskId: string, signal?: AbortSignal): Promise<Task> {
  return apiFetch<Task>(`/api/tasks/${encodeURIComponent(taskId)}`, { signal })
}

export function listTasks(params: ListTasksParams = {}, signal?: AbortSignal): Promise<ListTasksResponse> {
  const q = new URLSearchParams()
  if (params.serviceId) q.set('service_id', params.serviceId)
  if (params.nodeId) q.set('node_id', params.nodeId)
  if (params.currentState) q.set('current_state', params.currentState)
  appendListParams(q, params)
  return apiFetch<ListTasksResponse>(listUrl('/api/tasks', q), { signal })
}
