import { apiFetch } from './client'
import type { components } from './types.gen'

export type Service = components['schemas']['Service']
export type PaginationMeta = components['schemas']['PaginationMeta']

export interface ListServicesParams {
  stack?: string
  limit?: number
  offset?: number
}

export interface ListServicesResponse {
  services: Service[]
  meta: PaginationMeta
}

export function listServices(params: ListServicesParams = {}): Promise<ListServicesResponse> {
  const q = new URLSearchParams()
  if (params.stack) q.set('stack', params.stack)
  if (params.limit != null) q.set('limit', String(params.limit))
  if (params.offset != null) q.set('offset', String(params.offset))
  const qs = q.toString()
  return apiFetch<ListServicesResponse>(`/api/services${qs ? `?${qs}` : ''}`)
}

export function getService(serviceId: string): Promise<Service> {
  return apiFetch<Service>(`/api/services/${serviceId}`)
}

export function inspectService(serviceId: string): Promise<Record<string, unknown>> {
  return apiFetch<Record<string, unknown>>(`/api/services/${serviceId}/inspect`)
}
