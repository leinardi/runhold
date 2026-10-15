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

export type Workload = components['schemas']['Workload']
export type WorkloadChipCounts = components['schemas']['WorkloadChipCounts']
export type WorkloadFacets = components['schemas']['WorkloadFacets']

/** The chip filters the filter bar offers, matching the server's own vocabulary. */
export type WorkloadChip = 'all' | 'needsAttention' | 'updatesAvailable' | 'newRelease'

/** Presentation order; the server defaults to attention first. */
export type WorkloadSort = 'attention' | 'name' | 'project' | 'lastAction'

export interface ListWorkloadsParams {
  search?: string
  type?: Workload['type']
  project?: string
  /** Exact `runhold.group` label value. Combines with the other filters. */
  group?: string
  /** A node ID: the workloads with an instance on that node, whatever their kind. */
  node?: string
  chip?: WorkloadChip
  sort?: WorkloadSort
  dir?: 'asc' | 'desc'
  limit?: number
  offset?: number
}

export interface ListWorkloadsResponse {
  items: Workload[]
  /** Matching workloads before pagination — what "X of Y" counts. */
  total: number
  /** Every Compose project in the inventory, not only those on this page. */
  projects: string[]
  /** Every `runhold.group` value in the inventory, not only those on this page. */
  groups: string[]
  /** Counts over the whole matching set, not the returned page. */
  counts: WorkloadChipCounts
  /** Per-value counts for the type, project and group menus, each ignoring only its own filter. */
  facets: WorkloadFacets
}

export const workloadKeys = {
  all: ['workloads'] as const,
  list: (params?: ListWorkloadsParams) => [...workloadKeys.all, 'list', params ?? {}] as const,
  detail: (id: string) => [...workloadKeys.all, 'detail', id] as const,
}

/**
 * listWorkloads asks the server for the page it should show.
 *
 * Filtering, chip counts and sorting are all server-side because the list is paginated: a client
 * cannot filter, count or order what pagination never sent it, and the previous page did exactly
 * that — it fetched at most 200 services and showed totals as though it had them all.
 */
export function listWorkloads(
  params: ListWorkloadsParams = {},
  signal?: AbortSignal,
): Promise<ListWorkloadsResponse> {
  const query = new URLSearchParams()

  if (params.search) query.set('search', params.search)
  if (params.type) query.set('type', params.type)
  if (params.project) query.set('project', params.project)
  if (params.group) query.set('group', params.group)
  if (params.node) query.set('node', params.node)
  if (params.chip && params.chip !== 'all') query.set('chip', params.chip)
  if (params.sort) query.set('sort', params.sort)
  if (params.dir) query.set('dir', params.dir)
  if (params.limit !== undefined) query.set('limit', String(params.limit))
  if (params.offset !== undefined) query.set('offset', String(params.offset))

  const qs = query.toString()

  return apiFetch<ListWorkloadsResponse>(`/api/workloads${qs ? `?${qs}` : ''}`, { signal })
}

// fallow-ignore-next-line unused-export
export function getWorkload(workloadId: string, signal?: AbortSignal): Promise<Workload> {
  return apiFetch<Workload>(`/api/workloads/${workloadId}`, { signal })
}
