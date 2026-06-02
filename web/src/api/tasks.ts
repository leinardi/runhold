import { apiFetch } from './client'
import type { components } from './types.gen'

export type Task = components['schemas']['Task']
export type PaginationMeta = components['schemas']['PaginationMeta']

export interface ListTasksParams {
  service_id?: string
  node_id?: string
  current_state?: string
  limit?: number
  offset?: number
}

export interface ListTasksResponse {
  tasks: Task[]
  meta: PaginationMeta
}

export function listTasks(params: ListTasksParams = {}): Promise<ListTasksResponse> {
  const q = new URLSearchParams()
  if (params.service_id) q.set('service_id', params.service_id)
  if (params.node_id) q.set('node_id', params.node_id)
  if (params.current_state) q.set('current_state', params.current_state)
  if (params.limit != null) q.set('limit', String(params.limit))
  if (params.offset != null) q.set('offset', String(params.offset))
  const qs = q.toString()
  return apiFetch<ListTasksResponse>(`/api/tasks${qs ? `?${qs}` : ''}`)
}

export function getTask(taskId: string): Promise<Task> {
  return apiFetch<Task>(`/api/tasks/${taskId}`)
}
