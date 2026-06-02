import { apiFetch } from './client'
import type { components } from './types.gen'

export type Container = components['schemas']['Container']
export type PaginationMeta = components['schemas']['PaginationMeta']

export interface ListContainersParams {
  agent_id?: string
  node_id?: string
  service_id?: string
  status?: string
  limit?: number
  offset?: number
}

export interface ListContainersResponse {
  containers: Container[]
  meta: PaginationMeta
}

export function listContainers(params: ListContainersParams = {}): Promise<ListContainersResponse> {
  const q = new URLSearchParams()
  if (params.agent_id) q.set('agent_id', params.agent_id)
  if (params.node_id) q.set('node_id', params.node_id)
  if (params.service_id) q.set('service_id', params.service_id)
  if (params.status) q.set('status', params.status)
  if (params.limit != null) q.set('limit', String(params.limit))
  if (params.offset != null) q.set('offset', String(params.offset))
  const qs = q.toString()
  return apiFetch<ListContainersResponse>(`/api/containers${qs ? `?${qs}` : ''}`)
}

export function getContainer(containerId: string): Promise<Container> {
  return apiFetch<Container>(`/api/containers/${containerId}`)
}

export function inspectContainer(containerId: string): Promise<Record<string, unknown>> {
  return apiFetch<Record<string, unknown>>(`/api/containers/${containerId}/inspect`)
}
