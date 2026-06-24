/*
 * This file is part of Runhold.
 *
 * Copyright (c) 2026 Roberto Leinardi
 *
 * Runhold is free software: you can redistribute it and/or modify
 * it under the terms of the GNU General Public License as published by
 * the Free Software Foundation, either version 3 of the License, or
 * (at your option) any later version.
 *
 * Runhold is distributed in the hope that it will be useful,
 * but WITHOUT ANY WARRANTY; without even the implied warranty of
 * MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
 * GNU General Public License for more details.
 *
 * You should have received a copy of the GNU General Public License
 * along with Runhold.  If not, see <http://www.gnu.org/licenses/>.
 */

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

export function listNodes(params: ListNodesParams = {}, signal?: AbortSignal): Promise<Node[]> {
  const q = new URLSearchParams()
  if (params.role) q.set('role', params.role)
  if (params.availability) q.set('availability', params.availability)
  const qs = q.toString()
  return apiFetch<Node[]>(`/api/nodes${qs ? `?${qs}` : ''}`, { signal })
}

export function getNode(nodeId: string, signal?: AbortSignal): Promise<Node> {
  return apiFetch<Node>(`/api/nodes/${nodeId}`, { signal })
}

export function inspectNode(nodeId: string, signal?: AbortSignal): Promise<Record<string, unknown>> {
  return apiFetch<Record<string, unknown>>(`/api/nodes/${nodeId}/inspect`, { signal })
}
