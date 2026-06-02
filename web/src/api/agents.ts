import { apiFetch } from './client'
import type { components } from './types.gen'

export type Agent = components['schemas']['Agent']

export interface ListAgentsResponse {
  agents: Agent[]
}

export function listAgents(): Promise<ListAgentsResponse> {
  return apiFetch<ListAgentsResponse>('/api/agents')
}

export function getAgent(agentId: string): Promise<Agent> {
  return apiFetch<Agent>(`/api/agents/${agentId}`)
}
