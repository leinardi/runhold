import { apiFetch, appendListParams, listUrl } from './client'
import type { components } from './types.gen'

export type Task = components['schemas']['Task']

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
}

export function listTasks(params: ListTasksParams = {}, signal?: AbortSignal): Promise<ListTasksResponse> {
  const q = new URLSearchParams()
  if (params.serviceId) q.set('serviceId', params.serviceId)
  if (params.nodeId) q.set('nodeId', params.nodeId)
  if (params.currentState) q.set('currentState', params.currentState)
  appendListParams(q, params)
  return apiFetch<ListTasksResponse>(listUrl('/api/tasks', q), { signal })
}
