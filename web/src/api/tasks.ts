import { apiFetch } from './client'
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

export function listTasks(params: ListTasksParams = {}): Promise<ListTasksResponse> {
  const q = new URLSearchParams()
  if (params.serviceId) q.set('serviceId', params.serviceId)
  if (params.nodeId) q.set('nodeId', params.nodeId)
  if (params.currentState) q.set('currentState', params.currentState)
  if (params.limit != null) q.set('limit', String(params.limit))
  if (params.offset != null) q.set('offset', String(params.offset))
  const qs = q.toString()
  return apiFetch<ListTasksResponse>(`/api/tasks${qs ? `?${qs}` : ''}`)
}

export function getTask(taskId: string): Promise<Task> {
  return apiFetch<Task>(`/api/tasks/${taskId}`)
}
