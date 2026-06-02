import { apiFetch } from './client'
import type { components } from './types.gen'

export type Container = components['schemas']['Container']

export interface ListContainersParams {
  agentId?: string
  nodeId?: string
  serviceId?: string
  status?: string
  limit?: number
  offset?: number
}

export interface ListContainersResponse {
  items: Container[]
  total: number
}

export function listContainers(params: ListContainersParams = {}): Promise<ListContainersResponse> {
  const q = new URLSearchParams()
  if (params.agentId) q.set('agentId', params.agentId)
  if (params.nodeId) q.set('nodeId', params.nodeId)
  if (params.serviceId) q.set('serviceId', params.serviceId)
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
