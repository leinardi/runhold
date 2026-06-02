import { apiFetch } from './client'
import type { components } from './types.gen'

export type SwarmConfig = components['schemas']['SwarmConfig']

export interface ListConfigsResponse {
  items: SwarmConfig[]
  total: number
}

export function listConfigs(): Promise<ListConfigsResponse> {
  return apiFetch<ListConfigsResponse>('/api/configs')
}

export function getConfig(configId: string): Promise<SwarmConfig> {
  return apiFetch<SwarmConfig>(`/api/configs/${configId}`)
}
