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

export function listVolumes(params: ListVolumesParams = {}): Promise<ListVolumesResponse> {
  const q = new URLSearchParams()
  if (params.agentId) q.set('agentId', params.agentId)
  const qs = q.toString()
  return apiFetch<ListVolumesResponse>(`/api/volumes${qs ? `?${qs}` : ''}`)
}
