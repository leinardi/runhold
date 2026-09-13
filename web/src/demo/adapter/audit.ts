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
import { nodeId, serviceId, containerId, auditId, type AuditEvent, type PaginationMeta, type MaintenanceRun } from './mappers'
import { NODE_SLUGS } from './indexes'
import { ALL_MAINT_RUNS } from './maintenance'

function resolveAuditTargetType(action: string, target: string): AuditEvent['targetType'] {
  if (action.startsWith('node_') || NODE_SLUGS.has(target)) return 'node'
  if (action.startsWith('container_')) return 'container'
  return 'service'
}

function resolveAuditTargetId(action: string, target: string): string {
  const type = resolveAuditTargetType(action, target)
  if (type === 'node') return nodeId(target)
  if (type === 'container') return containerId(target)
  return serviceId(target)
}

function toAudit(a: (typeof DL.activity)[number], index: number): AuditEvent {
  // "ok" → "success"; "warn" | "skip" → "partial" (no direct equivalent in real schema)
  const result: AuditEvent['result'] = a.result === 'ok' ? 'success' : 'partial'
  return {
    operationId: auditId(index),
    trigger: a.trigger === 'manual' ? 'manual' : 'schedule',
    actor: a.actor,
    targetType: resolveAuditTargetType(a.action, a.target),
    targetId: resolveAuditTargetId(a.action, a.target),
    targetName: a.target,
    nodeId: a.node ? nodeId(a.node) : null,
    action: a.action.replace(/_/g, '.'),
    result,
    errorDetails: null,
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
export function listAuditData(params: URLSearchParams): { events: AuditEvent[]; meta: PaginationMeta } {
  const targetId = params.get('target_id') ?? params.get('targetId')
  const actor = params.get('actor')
  const runId = params.get('run_id') ?? params.get('runId')
  const limit = params.has('limit') ? Math.max(1, parseInt(params.get('limit')!, 10)) : 100
  const offset = params.has('offset') ? Math.max(0, parseInt(params.get('offset')!, 10)) : 0

  let base = ALL_AUDIT
  if (targetId) base = base.filter(e => e.targetId === targetId)
  if (actor) base = base.filter(e => e.actor === actor)
  if (runId) base = base.filter(e => e.runId === runId)

  return {
    events: base.slice(offset, offset + limit),
    meta: { total: base.length, limit, offset },
  }
}

export function getAuditData(id: string): AuditEvent | undefined {
  return AUDIT_BY_ID.get(id)
}
