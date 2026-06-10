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
