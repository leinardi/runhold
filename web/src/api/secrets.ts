import { apiFetch } from './client'
import type { components } from './types.gen'

export type SwarmSecret = components['schemas']['SwarmSecret']

export interface ListSecretsResponse {
  items: SwarmSecret[]
  total: number
}

export function listSecrets(): Promise<ListSecretsResponse> {
  return apiFetch<ListSecretsResponse>('/api/secrets')
}

export function getSecret(secretId: string): Promise<SwarmSecret> {
  return apiFetch<SwarmSecret>(`/api/secrets/${secretId}`)
}
