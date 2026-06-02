import { apiFetch } from './client'
import type { components } from './types.gen'

export type AuditEvent = components['schemas']['AuditEvent']
export type PaginationMeta = components['schemas']['PaginationMeta']

export interface ListAuditParams {
  actor?: string
  target_type?: string
  target_id?: string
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

export function listAuditEvents(params: ListAuditParams = {}): Promise<ListAuditResponse> {
  const q = new URLSearchParams()
  if (params.actor) q.set('actor', params.actor)
  if (params.target_type) q.set('target_type', params.target_type)
  if (params.target_id) q.set('target_id', params.target_id)
  if (params.action) q.set('action', params.action)
  if (params.result) q.set('result', params.result)
  if (params.since) q.set('since', params.since)
  if (params.until) q.set('until', params.until)
  if (params.limit != null) q.set('limit', String(params.limit))
  if (params.offset != null) q.set('offset', String(params.offset))
  const qs = q.toString()
  return apiFetch<ListAuditResponse>(`/api/audit${qs ? `?${qs}` : ''}`)
}

export function getAuditEvent(operationId: string): Promise<AuditEvent> {
  return apiFetch<AuditEvent>(`/api/audit/${operationId}`)
}
