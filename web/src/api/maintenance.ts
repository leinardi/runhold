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

export type Job = components['schemas']['Job']
export type JobTargetNode = components['schemas']['JobTargetNode']
export type MaintenanceRun = components['schemas']['MaintenanceRun']
export type TargetResult = components['schemas']['TargetResult']
export type PrunePolicy = components['schemas']['PrunePolicy']
export type PruneResult = components['schemas']['PruneResult']
export type NodePrunePlan = components['schemas']['NodePrunePlan']

export interface JobListResponse {
  items: Job[]
  total: number
}

export interface ListMaintenanceRunsParams {
  jobName?: string
  jobType?: 'digest_refresh' | 'scan' | 'prune'
  status?: 'running' | 'completed' | 'failed' | 'partial' | 'skipped' | 'interrupted'
  limit?: number
  offset?: number
}

export interface MaintenanceRunListResponse {
  items: MaintenanceRun[]
  total: number
}

export const maintenanceKeys = {
  all: ['maintenance'] as const,
  jobs: () => [...maintenanceKeys.all, 'jobs'] as const,
  runs: (params?: ListMaintenanceRunsParams) => [...maintenanceKeys.all, 'runs', params ?? {}] as const,
  run: (id: string) => [...maintenanceKeys.all, 'run', id] as const,
  // prunePlanForNode (api/mutations.ts) is the POST call — kept there, matching runJob, since it
  // dispatches a live agent action rather than just reading persisted state. The query key lives
  // here so callers can wrap it in useQuery like every other maintenance read.
  nodePrunePlan: (nodeId: string) => [...maintenanceKeys.all, 'nodePrunePlan', nodeId] as const,
}

export function listJobs(signal?: AbortSignal): Promise<JobListResponse> {
  return apiFetch<JobListResponse>('/api/jobs', { signal })
}

export function listMaintenanceRuns(
  params: ListMaintenanceRunsParams = {},
  signal?: AbortSignal,
): Promise<MaintenanceRunListResponse> {
  const q = new URLSearchParams()
  if (params.jobName) q.set('jobName', params.jobName)
  if (params.jobType) q.set('jobType', params.jobType)
  if (params.status) q.set('status', params.status)
  appendListParams(q, params)
  return apiFetch<MaintenanceRunListResponse>(listUrl('/api/maintenance/runs', q), { signal })
}

export function getMaintenanceRun(runId: string, signal?: AbortSignal): Promise<MaintenanceRun> {
  return apiFetch<MaintenanceRun>(`/api/maintenance/runs/${runId}`, { signal })
}
