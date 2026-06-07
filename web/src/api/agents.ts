import { apiFetch } from './client'
import type { components } from './types.gen'

export type Agent = components['schemas']['Agent']

export const agentKeys = {
  all: ['agents'] as const,
  list: () => [...agentKeys.all, 'list'] as const,
}

export function listAgents(signal?: AbortSignal): Promise<Agent[]> {
  return apiFetch<Agent[]>('/api/agents', { signal })
}
