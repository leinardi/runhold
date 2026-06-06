import { apiFetch } from './client'
import type { components } from './types.gen'

export type Node = components['schemas']['Node']

export interface ListNodesParams {
  role?: 'manager' | 'worker'
  availability?: 'active' | 'pause' | 'drain'
}

export const nodeKeys = {
  all: ['nodes'] as const,
  list: (params?: ListNodesParams) => [...nodeKeys.all, 'list', params ?? {}] as const,
  detail: (id: string) => [...nodeKeys.all, 'detail', id] as const,
}

export function listNodes(params: ListNodesParams = {}): Promise<Node[]> {
  const q = new URLSearchParams()
  if (params.role) q.set('role', params.role)
  if (params.availability) q.set('availability', params.availability)
  const qs = q.toString()
  return apiFetch<Node[]>(`/api/nodes${qs ? `?${qs}` : ''}`)
}

export function getNode(nodeId: string): Promise<Node> {
  return apiFetch<Node>(`/api/nodes/${nodeId}`)
}

export function inspectNode(nodeId: string): Promise<Record<string, unknown>> {
  return apiFetch<Record<string, unknown>>(`/api/nodes/${nodeId}/inspect`)
}
