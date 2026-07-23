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

export type Service = components['schemas']['Service']
export type RefreshRun = components['schemas']['RefreshRun']
type RefreshHistoryList = components['schemas']['RefreshHistoryList']
type ServiceTimelineList = components['schemas']['ServiceTimelineList']
export type ServiceStats = components['schemas']['ServiceStats']

export interface ListServicesParams {
  stack?: string
  limit?: number
  offset?: number
}

export interface ListServicesResponse {
  items: Service[]
  total: number
}

export const serviceKeys = {
  all: ['services'] as const,
  list: (params?: ListServicesParams) => [...serviceKeys.all, 'list', params ?? {}] as const,
  detail: (id: string) => [...serviceKeys.all, 'detail', id] as const,
  refreshHistory: (id: string) => [...serviceKeys.all, 'refresh-history', id] as const,
  // Prefix key: invalidating it refreshes every open service timeline. Used for events that
  // land on a timeline lane without naming the service they belong to (audit entries).
  timelines: () => [...serviceKeys.all, 'timeline'] as const,
  timeline: (id: string) => [...serviceKeys.all, 'timeline', id] as const,
  stats: (id: string) => [...serviceKeys.all, 'stats', id] as const,
}

export function listServices(params: ListServicesParams = {}, signal?: AbortSignal): Promise<ListServicesResponse> {
  const q = new URLSearchParams()
  if (params.stack) q.set('stack', params.stack)
  appendListParams(q, params)
  return apiFetch<ListServicesResponse>(listUrl('/api/services', q), { signal })
}

export function getService(serviceId: string, signal?: AbortSignal): Promise<Service> {
  return apiFetch<Service>(`/api/services/${serviceId}`, { signal })
}

export function inspectService(serviceId: string, signal?: AbortSignal): Promise<Record<string, unknown>> {
  return apiFetch<Record<string, unknown>>(`/api/services/${serviceId}/inspect`, { signal })
}

export function listServiceRefreshHistory(serviceId: string, signal?: AbortSignal): Promise<RefreshHistoryList> {
  return apiFetch<RefreshHistoryList>(`/api/services/${serviceId}/refresh-history`, { signal })
}

export function listServiceTimeline(serviceId: string, signal?: AbortSignal): Promise<ServiceTimelineList> {
  return apiFetch<ServiceTimelineList>(`/api/services/${serviceId}/timeline`, { signal })
}

// On-demand: the owning agents sample the service's running containers while this request is in
// flight, so the call takes roughly a second. Nothing is collected unless a detail page asks.
export function getServiceStats(serviceId: string, signal?: AbortSignal): Promise<ServiceStats> {
  return apiFetch<ServiceStats>(`/api/services/${serviceId}/stats`, { signal })
}
