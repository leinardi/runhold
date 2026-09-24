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

import { apiFetch, appendListParams, listUrl } from './client'
import type { components } from './types.gen'

export type Container = components['schemas']['Container']
export type ContainerStats = components['schemas']['ContainerStats']

export interface ListContainersParams {
  agentId?: string
  nodeId?: string
  serviceId?: string
  status?: string
  /** Compose project and service, which narrow whichever source filter is also set. */
  composeProject?: string
  composeService?: string
  limit?: number
  offset?: number
}

export interface ListContainersResponse {
  items: Container[]
  total: number
}

// What narrows a whole-inventory read. Paging is listAllContainers' own business, so it is not a
// filter.
type ContainerInventoryFilter = Omit<ListContainersParams, 'limit' | 'offset'>

export const containerKeys = {
  all: ['containers'] as const,
  list: (params?: ListContainersParams) => [...containerKeys.all, 'list', params ?? {}] as const,
  // The whole inventory, every page — its own key, so it never shares a cache entry with a single
  // capped page fetched under list(). The filter narrows which inventory: one service's containers
  // are a different entry from the whole cluster's.
  inventory: (filter: ContainerInventoryFilter = {}) => [...containerKeys.all, 'inventory', filter] as const,
  detail: (id: string) => [...containerKeys.all, 'detail', id] as const,
}

export function listContainers(params: ListContainersParams = {}, signal?: AbortSignal): Promise<ListContainersResponse> {
  const q = new URLSearchParams()
  if (params.agentId) q.set('agent_id', params.agentId)
  if (params.nodeId) q.set('node_id', params.nodeId)
  if (params.serviceId) q.set('service_id', params.serviceId)
  if (params.status) q.set('status', params.status)
  if (params.composeProject) q.set('compose_project', params.composeProject)
  if (params.composeService) q.set('compose_service', params.composeService)
  appendListParams(q, params)
  return apiFetch<ListContainersResponse>(listUrl('/api/containers', q), { signal })
}

// The API clamps limit to 500 (apierr.ParsePagination), so a full inventory is paged by offset.
const CONTAINER_PAGE_SIZE = 500

// Every container the filter matches, fetched page by page until the total the server reports is
// reached. For pages that filter and sort client-side: a filter or an order applied to the first
// page only would describe that page, not the cluster — an exited container on page two would never
// lead the grid.
export async function listAllContainers(
  filter: ContainerInventoryFilter = {},
  signal?: AbortSignal,
): Promise<ListContainersResponse> {
  const items: Container[] = []
  let total = 0
  for (;;) {
    const page = await listContainers({ ...filter, limit: CONTAINER_PAGE_SIZE, offset: items.length }, signal)
    items.push(...page.items)
    total = page.total
    // An empty page means the inventory shrank while paging; stop rather than loop on a total that
    // can no longer be reached.
    if (items.length >= total || page.items.length === 0) break
  }

  return { items, total: items.length }
}

export function getContainer(containerId: string, signal?: AbortSignal): Promise<Container> {
  return apiFetch<Container>(`/api/containers/${containerId}`, { signal })
}

export function inspectContainer(containerId: string, signal?: AbortSignal): Promise<Record<string, unknown>> {
  return apiFetch<Record<string, unknown>>(`/api/containers/${containerId}/inspect`, { signal })
}

// On-demand: the agent samples the container while this request is in flight, so the call takes
// roughly a second. Nothing is collected unless a detail page asks for it.
export function getContainerStats(containerId: string, signal?: AbortSignal): Promise<ContainerStats> {
  return apiFetch<ContainerStats>(`/api/containers/${containerId}/stats`, { signal })
}
