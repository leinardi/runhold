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

import { apiDownload, apiFetch, appendListParams, listUrl, type Download } from './client'
import type { components } from './types.gen'

export type AuditEvent = components['schemas']['AuditEvent']
export type PaginationMeta = components['schemas']['PaginationMeta']
export type AuditFacets = components['schemas']['AuditFacets']
// The structured phrase an Activity row renders. Absent on rows written before it existed, and on
// actions whose name is the whole phrase.
export type AuditOutcome = components['schemas']['AuditOutcome']

/** The longest search GET /api/audit accepts (q, in characters); a longer one is a 400. */
export const AUDIT_SEARCH_MAX_CHARS = 200

/** The search cut to what the server accepts, counted in characters as the server counts them. */
export function clampAuditSearch(search: string): string {
  return Array.from(search).slice(0, AUDIT_SEARCH_MAX_CHARS).join('')
}

export interface ListAuditParams {
  actor?: string
  targetType?: string
  targetId?: string
  action?: string
  result?: 'success' | 'failure' | 'partial' | 'indeterminate'
  trigger?: string
  nodeId?: string
  runId?: string
  since?: string
  until?: string
  /**
   * Search: a case-insensitive substring of any stored field — actor, action, target type, ID and
   * name, node, operation, run, or the error text as returned.
   */
  q?: string
  /** Ask for the filter-bar facet counts too. Costs a grouped scan, so only the Activity page does. */
  facets?: boolean
  /** desc (the server default) is newest first, asc oldest first. */
  order?: 'desc' | 'asc'
  limit?: number
  offset?: number
}

export interface ListAuditResponse {
  events: AuditEvent[]
  meta: PaginationMeta
  /** Present only when requested with `facets: true`. */
  facets?: AuditFacets
}

export const auditKeys = {
  all: ['audit'] as const,
  list: (params?: ListAuditParams) => [...auditKeys.all, 'list', params ?? {}] as const,
  // A container-backed workload's activity is the union of its own audit page and its instances':
  // one read per target, cached as the one answer it is rendered as. Keyed on the workload and the
  // instance ids, so scaling the workload asks again rather than showing the replicas it used to
  // have.
  workloadInstances: (workloadId: string, containerIds: readonly string[]) =>
    [...auditKeys.all, 'workload-instances', workloadId, containerIds] as const,
}

// The filters, as the query both the list and the export read.
function auditQuery(params: ListAuditParams): URLSearchParams {
  const q = new URLSearchParams()
  if (params.actor) q.set('actor', params.actor)
  if (params.targetType) q.set('target_type', params.targetType)
  if (params.targetId) q.set('target_id', params.targetId)
  if (params.action) q.set('action', params.action)
  if (params.result) q.set('result', params.result)
  if (params.trigger) q.set('trigger', params.trigger)
  if (params.nodeId) q.set('node_id', params.nodeId)
  if (params.runId) q.set('run_id', params.runId)
  if (params.since) q.set('since', params.since)
  if (params.until) q.set('until', params.until)
  if (params.q) q.set('q', params.q)
  if (params.facets) q.set('facets', 'true')
  if (params.order) q.set('order', params.order)
  return q
}

export function listAuditEvents(params: ListAuditParams = {}, signal?: AbortSignal): Promise<ListAuditResponse> {
  const q = auditQuery(params)
  appendListParams(q, params)
  return apiFetch<ListAuditResponse>(listUrl('/api/audit', q), { signal })
}

export type AuditExportFormat = 'csv' | 'ndjson'

/** Every event the filters match, as the file GET /api/audit/export streams. Paging is ignored. */
export function exportAuditEvents(params: ListAuditParams, format: AuditExportFormat): Promise<Download> {
  const q = auditQuery({ ...params, facets: false })
  q.set('format', format)
  return apiDownload(listUrl('/api/audit/export', q), `runhold-audit.${format}`)
}
