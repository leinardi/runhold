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

import { slugToId } from '../ids'
import { relativeToISO } from '../time'
import { DL } from '../dataset'
import { countFacet, nodeId, serviceId, containerId, auditId, type AuditEvent, type AuditFacets, type PaginationMeta, type MaintenanceRun } from './mappers'
import { NODE_SLUGS } from './indexes'
import { ALL_MAINT_RUNS } from './maintenance'

// The fixture states its own target type. It used to be guessed from the action name's prefix,
// which only worked while the fixtures spelled actions with underscores: the real vocabulary is
// dotted (container.remove, node.prune), so every row would now resolve to a service — and the id
// resolver, which guessed again on its own, would mint a service id for a container.
function resolveAuditTargetType(targetType: string, target: string): AuditEvent['targetType'] {
  if (targetType) return targetType as AuditEvent['targetType']

  return NODE_SLUGS.has(target) ? 'node' : 'service'
}

function resolveAuditTargetId(type: AuditEvent['targetType'], target: string): string {
  if (type === 'node') return nodeId(target)
  if (type === 'container') return containerId(target)
  // A job is addressed by its own name, which is what the controller records as both the id and
  // the name of the target (internal/maintenance/runner_audit.go). Hashing it would send the run
  // report link to a job that does not exist.
  if (type === 'job') return target
  // A Compose target is named "project/service" but addressed by the workload it is, and the demo
  // workloads are keyed by the Compose service name alone.
  if (type === 'compose_service') return serviceId(target.slice(target.lastIndexOf('/') + 1))

  return serviceId(target)
}

// The fixtures speak the API's own result vocabulary. Collapsing everything that was not "ok" to
// partial, as this did, meant demo mode could never show a failure or an unresolved outcome — the
// two rows an operator most needs to recognize.
const AUDIT_RESULTS = new Set(['success', 'failure', 'partial', 'indeterminate'])

function resolveAuditResult(result: string): AuditEvent['result'] {
  return (AUDIT_RESULTS.has(result) ? result : 'partial') as AuditEvent['result']
}

function toAudit(a: (typeof DL.activity)[number], index: number): AuditEvent {
  const targetType = resolveAuditTargetType(a.targetType, a.target)

  return {
    operationId: auditId(index),
    trigger: a.trigger === 'manual' ? 'manual' : 'schedule',
    actor: a.actor,
    targetType,
    targetId: resolveAuditTargetId(targetType, a.target),
    targetName: a.target,
    nodeId: a.node ? nodeId(a.node) : null,
    action: a.action,
    result: resolveAuditResult(a.result),
    errorDetails: null,
    outcome: a.outcome as AuditEvent['outcome'],
    startedAt: relativeToISO(a.t),
    endedAt: relativeToISO(a.t),
  }
}

function runStatusToAuditResult(status: MaintenanceRun['status']): AuditEvent['result'] {
  if (status === 'failed') return 'failure'
  if (status === 'partial') return 'partial'
  return 'success'
}

// One job.run/job.dry_run audit event per maintenance run, carrying its runId — mirrors
// internal/maintenance/runner.go's recordRunAudit so Activity ↔ run-report linking has
// something to demo (maintenance.md §10.7).
function toJobRunAudit(run: MaintenanceRun): AuditEvent {
  return {
    operationId: slugToId('audit:job-run:' + run.runId),
    runId: run.runId,
    trigger: run.trigger,
    actor: run.actor ?? 'scheduler',
    targetType: 'job',
    targetId: run.jobName,
    targetName: run.jobName,
    nodeId: null,
    action: run.dryRun ? 'job.dry_run' : 'job.run',
    result: runStatusToAuditResult(run.status),
    errorDetails: null,
    startedAt: run.startedAt,
    endedAt: run.endedAt ?? null,
  }
}

// Merge free-form activity fixtures with one synthetic job.run event per maintenance run so
// Activity ↔ run-report deep links (?runId=) have real data on both sides in demo mode.
const ALL_AUDIT: AuditEvent[] = [
  ...DL.activity.map((a, i) => toAudit(a, i)),
  ...ALL_MAINT_RUNS.map(toJobRunAudit),
].sort((a, b) => b.startedAt.localeCompare(a.startedAt))

const AUDIT_BY_ID = new Map(ALL_AUDIT.map(e => [e.operationId, e]))

// The newest audit event per (target type, target id), as ListAuditLastActionByTarget answers it
// for the workloads "Last action" sort.
const LAST_ACTION = new Map<string, string>()
for (const e of ALL_AUDIT) {
  const key = `${e.targetType}\u0000${e.targetId}`
  const seen = LAST_ACTION.get(key)
  if (!seen || e.startedAt > seen) LAST_ACTION.set(key, e.startedAt)
}

// The newest audit time across the given targets of one type, '' when none has one.
export function auditLastActionAt(targetType: AuditEvent['targetType'], targetIds: string[]): string {
  return targetIds.reduce((latest, id) => {
    const at = LAST_ACTION.get(`${targetType}\u0000${id}`) ?? ''

    return at > latest ? at : latest
  }, '')
}
type AuditFilterKey = 'target_type' | 'node_id' | 'action' | 'result' | 'trigger'

const AUDIT_FACET_FIELDS: Record<AuditFilterKey, (e: AuditEvent) => string | null | undefined> = {
  target_type: e => e.targetType,
  node_id: e => e.nodeId,
  action: e => e.action,
  result: e => e.result,
  trigger: e => e.trigger,
}

export function listAuditData(params: URLSearchParams): { events: AuditEvent[]; meta: PaginationMeta; facets?: AuditFacets } {
  const targetId = params.get('target_id') ?? params.get('targetId')
  const actor = params.get('actor')
  const runId = params.get('run_id') ?? params.get('runId')
  const since = params.get('since')
  const until = params.get('until')
  const limit = params.has('limit') ? Math.max(1, parseInt(params.get('limit')!, 10)) : 100
  const offset = params.has('offset') ? Math.max(0, parseInt(params.get('offset')!, 10)) : 0

  let base = ALL_AUDIT
  if (targetId) base = base.filter(e => e.targetId === targetId)
  if (actor) base = base.filter(e => e.actor === actor)
  if (runId) base = base.filter(e => e.runId === runId)
  if (since) base = base.filter(e => e.startedAt >= since)
  if (until) base = base.filter(e => e.startedAt <= until)

  // The facet filters, applied all together for the list and all-but-one for each facet's counts.
  const facetFilters = (Object.keys(AUDIT_FACET_FIELDS) as AuditFilterKey[])
    .map(key => ({ key, value: params.get(key) }))
    .filter((f): f is { key: AuditFilterKey; value: string } => !!f.value)
  const applyExcept = (skip: AuditFilterKey | null) =>
    base.filter(e => facetFilters.every(f => f.key === skip || AUDIT_FACET_FIELDS[f.key](e) === f.value))

  // Newest first unless asked otherwise, with the operation id breaking ties in the same direction
  // the way the server breaks them by row id.
  const matched = params.get('order') === 'asc' ? [...applyExcept(null)].reverse() : applyExcept(null)

  const facets: AuditFacets | undefined = params.get('facets') === 'true'
    ? {
        targetTypes: countFacet(applyExcept('target_type'), AUDIT_FACET_FIELDS.target_type),
        nodes: countFacet(applyExcept('node_id'), AUDIT_FACET_FIELDS.node_id),
        actions: countFacet(applyExcept('action'), AUDIT_FACET_FIELDS.action),
        results: countFacet(applyExcept('result'), AUDIT_FACET_FIELDS.result),
        triggers: countFacet(applyExcept('trigger'), AUDIT_FACET_FIELDS.trigger),
      }
    : undefined

  return {
    events: matched.slice(offset, offset + limit),
    meta: { total: matched.length, limit, offset },
    ...(facets ? { facets } : {}),
  }
}

export function getAuditData(id: string): AuditEvent | undefined {
  return AUDIT_BY_ID.get(id)
}
