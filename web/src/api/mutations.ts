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
import type { components, paths } from './types.gen'
import type { ImageCheckSummary } from './images'
import type { MaintenanceRun, NodePrunePlan } from './maintenance'

export type ActionAccepted = components['schemas']['ActionAccepted']

/**
 * The Compose refresh's own 202 body: an ActionAccepted plus the argv the node will run.
 *
 * Its own type rather than ActionAccepted, because `command` is the whole point — the response is
 * the record of what was authorized, and it has to be the same string the confirmation showed.
 */
export type ComposeRefreshAccepted =
  paths['/api/workloads/{workloadId}/refresh-digest']['post']['responses']['202']['content']['application/json']
export type ImageCheckResult = components['schemas']['ImageCheckResult']
export type JobRunAccepted = components['schemas']['JobRunAccepted']

// override drops runhold.prune.protect for one manual removal. It is admin-only server-side and
// records a prune.protect_override audit event; it overrides nothing else, so an in-use or
// unknown-safety resource is still refused.
function overrideHeaders(override: boolean): Record<string, string> {
  return override ? { 'X-Runhold-Override': 'true' } : {}
}

export function restartService(serviceId: string): Promise<ActionAccepted> {
  return apiFetch<ActionAccepted>(`/api/services/${serviceId}/restart`, { method: 'POST' })
}

// override drops runhold.prune.protect for this removal, and is audited server-side.
export function deleteService(serviceId: string, override = false): Promise<ActionAccepted> {
  return apiFetch<ActionAccepted>(`/api/services/${serviceId}`, {
    method: 'DELETE',
    headers: overrideHeaders(override),
  })
}

export function restartContainer(containerId: string): Promise<ActionAccepted> {
  return apiFetch<ActionAccepted>(`/api/containers/${containerId}/restart`, { method: 'POST' })
}

export function stopContainer(containerId: string): Promise<ActionAccepted> {
  return apiFetch<ActionAccepted>(`/api/containers/${containerId}/stop`, { method: 'POST' })
}

// override drops runhold.prune.protect for this removal, and is audited server-side.
export function deleteContainer(containerId: string, override = false): Promise<ActionAccepted> {
  return apiFetch<ActionAccepted>(`/api/containers/${containerId}`, {
    method: 'DELETE',
    headers: overrideHeaders(override),
  })
}

/**
 * Withdraw an agent's credential. Admin-only, audited server-side, and answered with 204.
 *
 * Nothing is dispatched to the agent: the workloads on that host keep running exactly as declared,
 * and the controller simply stops accepting what it says. A 409 means the credential was already
 * withdrawn — by another admin, or by this operator in a second tab.
 */
export function revokeAgent(agentId: string): Promise<void> {
  return apiFetch<void>(`/api/agents/${agentId}/revoke`, { method: 'POST' })
}

// --- Resource removal (v0.6) -------------------------------------------------------------------
// Admin-only, and re-validated server-side: whatever safeToRemove this client last saw is advisory,
// so a 409 here is a real answer about the resource, not a disagreement to retry around.

export function deleteNetwork(networkId: string, override = false): Promise<ActionAccepted> {
  return apiFetch<ActionAccepted>(`/api/networks/${networkId}`, {
    method: 'DELETE',
    headers: overrideHeaders(override),
  })
}

// agentId is required, not optional: a volume name identifies a volume only together with the node
// it lives on, and the same name routinely exists on several nodes holding different data.
export function deleteVolume(
  volumeName: string,
  agentId: string,
  override = false,
): Promise<ActionAccepted> {
  const q = new URLSearchParams({ agentId })
  return apiFetch<ActionAccepted>(`/api/volumes/${volumeName}?${q.toString()}`, {
    method: 'DELETE',
    headers: overrideHeaders(override),
  })
}

export function deleteConfig(configId: string, override = false): Promise<ActionAccepted> {
  return apiFetch<ActionAccepted>(`/api/configs/${configId}`, {
    method: 'DELETE',
    headers: overrideHeaders(override),
  })
}

export function deleteSecret(secretId: string, override = false): Promise<ActionAccepted> {
  return apiFetch<ActionAccepted>(`/api/secrets/${secretId}`, {
    method: 'DELETE',
    headers: overrideHeaders(override),
  })
}

export function refreshDigest(serviceId: string, override = false): Promise<ActionAccepted> {
  const headers: Record<string, string> = override ? { 'X-Runhold-Override': 'true' } : {}
  return apiFetch<ActionAccepted>(`/api/services/${serviceId}/refresh-digest`, { method: 'POST', headers })
}

/**
 * A Compose workload's digest refresh — a different operation from the Swarm one above, behind a
 * different endpoint.
 *
 * No override parameter: the Swarm override exists to bypass an image *policy* gate, and every
 * reason a Compose refresh is refused is a fact about the node — no CLI, an unreadable path, a
 * missing credential, instances that disagree — which nothing an operator can send would change.
 */
export function refreshWorkloadDigest(workloadId: string): Promise<ComposeRefreshAccepted> {
  return apiFetch<ComposeRefreshAccepted>(`/api/workloads/${workloadId}/refresh-digest`, {
    method: 'POST',
  })
}

// fallow-ignore-next-line unused-export
export function checkService(serviceId: string): Promise<ImageCheckResult> {
  return apiFetch<ImageCheckResult>(`/api/services/${serviceId}/check`, { method: 'POST' })
}

/**
 * The full sweep: every service's and container's image, with the release pass and the registry
 * diagnostics, as the scheduled check runs it. Bodyless, which is what makes it the sweep rather than
 * one reference's check (Q-3).
 */
export function checkAllImages(): Promise<ImageCheckSummary> {
  return apiFetch<ImageCheckSummary>('/api/images/check', { method: 'POST' })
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

/**
 * Prune this node now, using the configured prune job's policy. The run is recorded in the same
 * history as a scheduled prune (job `prune`, trigger `manual`) and executed asynchronously — poll
 * getMaintenanceRun with the returned runId for the outcome. override drops
 * runhold.prune.protect enforcement for this run, and is audited as prune.protect_override.
 */
export function pruneNode(nodeId: string, override = false): Promise<JobRunAccepted> {
  return apiFetch<JobRunAccepted>(`/api/nodes/${nodeId}/prune`, {
    method: 'POST',
    body: JSON.stringify({ override }),
  })
}

/**
 * End a terminal session. The controller stops managing the session and asks the node agent to end
 * it, which ends its shell: end-of-input, then a hangup to whatever is still running. The container
 * itself keeps running, and declared configuration is untouched. Audited as
 * `terminal.end_requested` against the caller before anything changes.
 */
export function endTerminalSession(sessionId: string): Promise<void> {
  return apiFetch<void>(`/api/terminal/sessions/${sessionId}`, { method: 'DELETE' })
}
