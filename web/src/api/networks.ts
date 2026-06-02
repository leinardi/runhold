import { apiFetch } from './client'
import type { components } from './types.gen'

export type Network = components['schemas']['Network']

export interface ListNetworksResponse {
  items: Network[]
  total: number
}

export function listNetworks(): Promise<ListNetworksResponse> {
  return apiFetch<ListNetworksResponse>('/api/networks')
}

export function getNetwork(networkId: string): Promise<Network> {
  return apiFetch<Network>(`/api/networks/${networkId}`)
}
