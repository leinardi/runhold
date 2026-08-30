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
import type { MaintenanceRun, NodePrunePlan } from './maintenance'

export type ActionAccepted = components['schemas']['ActionAccepted']
export type ImageCheckResult = components['schemas']['ImageCheckResult']
export type JobRunAccepted = components['schemas']['JobRunAccepted']

export function restartService(serviceId: string): Promise<ActionAccepted> {
  return apiFetch<ActionAccepted>(`/api/services/${serviceId}/restart`, { method: 'POST' })
}

export function deleteService(serviceId: string): Promise<ActionAccepted> {
  return apiFetch<ActionAccepted>(`/api/services/${serviceId}`, { method: 'DELETE' })
}

export function restartContainer(containerId: string): Promise<ActionAccepted> {
  return apiFetch<ActionAccepted>(`/api/containers/${containerId}/restart`, { method: 'POST' })
}

export function stopContainer(containerId: string): Promise<ActionAccepted> {
  return apiFetch<ActionAccepted>(`/api/containers/${containerId}/stop`, { method: 'POST' })
}

export function deleteContainer(containerId: string): Promise<ActionAccepted> {
  return apiFetch<ActionAccepted>(`/api/containers/${containerId}`, { method: 'DELETE' })
}

// --- Resource removal (v0.6) -------------------------------------------------------------------
// Admin-only, and re-validated server-side: whatever safeToRemove this client last saw is advisory,
// so a 409 here is a real answer about the resource, not a disagreement to retry around.

// fallow-ignore-next-line unused-export
export function deleteNetwork(networkId: string): Promise<ActionAccepted> {
  return apiFetch<ActionAccepted>(`/api/networks/${networkId}`, { method: 'DELETE' })
}

// agentId is required, not optional: a volume name identifies a volume only together with the node
// it lives on, and the same name routinely exists on several nodes holding different data.
// fallow-ignore-next-line unused-export
export function deleteVolume(volumeName: string, agentId: string): Promise<ActionAccepted> {
  const q = new URLSearchParams({ agentId })
  return apiFetch<ActionAccepted>(`/api/volumes/${volumeName}?${q.toString()}`, { method: 'DELETE' })
}

// fallow-ignore-next-line unused-export
export function deleteConfig(configId: string): Promise<ActionAccepted> {
  return apiFetch<ActionAccepted>(`/api/configs/${configId}`, { method: 'DELETE' })
}

// fallow-ignore-next-line unused-export
export function deleteSecret(secretId: string): Promise<ActionAccepted> {
  return apiFetch<ActionAccepted>(`/api/secrets/${secretId}`, { method: 'DELETE' })
}

export function refreshDigest(serviceId: string, override = false): Promise<ActionAccepted> {
  const headers: Record<string, string> = override ? { 'X-Runhold-Override': 'true' } : {}
  return apiFetch<ActionAccepted>(`/api/services/${serviceId}/refresh-digest`, { method: 'POST', headers })
}

// fallow-ignore-next-line unused-export
export function checkService(serviceId: string): Promise<ImageCheckResult> {
  return apiFetch<ImageCheckResult>(`/api/services/${serviceId}/check`, { method: 'POST' })
}

export function checkImage(imageRef: string): Promise<ImageCheckResult[]> {
  return apiFetch<ImageCheckResult[]>(`/api/images/check`, {
    method: 'POST',
    body: JSON.stringify({ ref: imageRef }),
  })
}

/**
 * Response is polymorphic: 200 = synchronous unpersisted MaintenanceRun (dryRun:true),
 * 202 = JobRunAccepted (async run started — poll getMaintenanceRun for the final status).
 * override drops runhold.prune.protect enforcement for this run (prune only, admin-only,
 * scheduled triggers never send it) — same X-Runhold-Override header as refresh-digest.
 */
export function runJob(
  jobName: string,
  dryRun = false,
  override = false,
): Promise<MaintenanceRun | JobRunAccepted> {
  const headers: Record<string, string> = override ? { 'X-Runhold-Override': 'true' } : {}
  return apiFetch<MaintenanceRun | JobRunAccepted>(`/api/jobs/${jobName}/run`, {
    method: 'POST',
    headers,
    body: JSON.stringify({ dryRun }),
  })
}

/**
 * Node-scoped prune preview (dry run only, never mutates) — the node detail page's "Prune
 * preview" section. Runs even if the prune job is disabled; never accepts a protect override.
 */
export function prunePlanForNode(nodeId: string): Promise<NodePrunePlan> {
  return apiFetch<NodePrunePlan>(`/api/nodes/${nodeId}/prune/plan`, { method: 'POST' })
}
