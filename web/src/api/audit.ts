import { apiFetch, appendListParams, listUrl } from './client'
import type { components } from './types.gen'

export type AuditEvent = components['schemas']['AuditEvent']
export type PaginationMeta = components['schemas']['PaginationMeta']

export interface ListAuditParams {
  actor?: string
  targetType?: string
  targetId?: string
  action?: string
  result?: 'success' | 'failure' | 'partial'
  since?: string
  until?: string
  limit?: number
  offset?: number
}

export interface ListAuditResponse {
  events: AuditEvent[]
  meta: PaginationMeta
}

export const auditKeys = {
  all: ['audit'] as const,
  list: (params?: ListAuditParams) => [...auditKeys.all, 'list', params ?? {}] as const,
}

export function listAuditEvents(params: ListAuditParams = {}, signal?: AbortSignal): Promise<ListAuditResponse> {
  const q = new URLSearchParams()
  if (params.actor) q.set('actor', params.actor)
  if (params.targetType) q.set('target_type', params.targetType)
  if (params.targetId) q.set('target_id', params.targetId)
  if (params.action) q.set('action', params.action)
  if (params.result) q.set('result', params.result)
  if (params.since) q.set('since', params.since)
  if (params.until) q.set('until', params.until)
  appendListParams(q, params)
  return apiFetch<ListAuditResponse>(listUrl('/api/audit', q), { signal })
}
