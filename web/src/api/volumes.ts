import { apiFetch } from './client'
import type { components } from './types.gen'

export type Volume = components['schemas']['Volume']

export interface ListVolumesParams {
  agent_id?: string
}

export interface ListVolumesResponse {
  volumes: Volume[]
}

export function listVolumes(params: ListVolumesParams = {}): Promise<ListVolumesResponse> {
  const q = new URLSearchParams()
  if (params.agent_id) q.set('agent_id', params.agent_id)
  const qs = q.toString()
  return apiFetch<ListVolumesResponse>(`/api/volumes${qs ? `?${qs}` : ''}`)
}
