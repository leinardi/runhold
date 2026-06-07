import { apiFetch, appendListParams, listUrl } from './client'
import type { components } from './types.gen'

export type Service = components['schemas']['Service']

export interface ListServicesParams {
  stack?: string
  limit?: number
  offset?: number
}

export interface ListServicesResponse {
  items: Service[]
  total: number
}

export const serviceKeys = {
  all: ['services'] as const,
  list: (params?: ListServicesParams) => [...serviceKeys.all, 'list', params ?? {}] as const,
  detail: (id: string) => [...serviceKeys.all, 'detail', id] as const,
}

export function listServices(params: ListServicesParams = {}, signal?: AbortSignal): Promise<ListServicesResponse> {
  const q = new URLSearchParams()
  if (params.stack) q.set('stack', params.stack)
  appendListParams(q, params)
  return apiFetch<ListServicesResponse>(listUrl('/api/services', q), { signal })
}

export function getService(serviceId: string, signal?: AbortSignal): Promise<Service> {
  return apiFetch<Service>(`/api/services/${serviceId}`, { signal })
}

export function inspectService(serviceId: string, signal?: AbortSignal): Promise<Record<string, unknown>> {
  return apiFetch<Record<string, unknown>>(`/api/services/${serviceId}/inspect`, { signal })
}
