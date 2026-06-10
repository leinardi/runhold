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
