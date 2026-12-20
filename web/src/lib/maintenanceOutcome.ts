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

import type { Job, JobTargetNode, MaintenanceRun, TargetResult } from '@/api/maintenance'
import { elapsedClock } from '@/lib/duration'
import type { Translate } from '@/lib/translate'

// Shared RUN_OUTCOME vocabulary across the maintenance list, detail, and dry-run views —
// icon+label always, never color alone (docs/features/ui/maintenance.md).
// A run the controller's shutdown cut short, and its targets never sent or left unanswered, each
// named as itself (docs/features/ui/maintenance.md, Interrupted and resumed runs).
export type Outcome = 'ok' | 'warn' | 'skip' | 'fail' | 'would' | 'interrupted' | 'notStarted' | 'unresolved'

/**
 * Whether Run now asks first. A refresh or a prune changes nodes, so it confirms; a scan reads
 * registries and changes nothing, so it starts on the click (maintenance.md, QA-95).
 */
export function jobNeedsConfirm(job: Pick<Job, 'type'>): boolean {
  return job.type !== 'scan'
}

// `running` has no terminal outcome — callers render a dedicated "Running…" state instead.
// fallow-ignore-next-line complexity
export function runStatusToOutcome(status: Exclude<MaintenanceRun['status'], 'running'>): Outcome {
  switch (status) {
    case 'completed': return 'ok'
    case 'partial': return 'warn'
    case 'skipped': return 'skip'
    case 'failed': return 'fail'
    case 'interrupted': return 'interrupted'
  }
}

// fallow-ignore-next-line complexity
export function targetResultToOutcome(result: TargetResult['result']): Outcome {
  switch (result) {
    case 'updated': return 'ok'
    case 'pruned': return 'ok'
    case 'would_refresh': return 'would'
    case 'would_prune': return 'would'
    case 'skipped': return 'skip'
    case 'failed': return 'fail'
    case 'not_started': return 'notStarted'
    case 'unresolved': return 'unresolved'
  }
}

// "Would refresh" vs "Would delete" — the dry-run prediction kind is a per-target property
// (result), not a per-job one, since offline/skipped targets sit alongside "would" targets in
// the same table (docs/features/ui/maintenance.md § Dry run).
export function wouldLabelKey(result: TargetResult['result']): string | undefined {
  if (result === 'would_prune') return 'maintenance.outcome.wouldPrune'
  return undefined
}

export function triggerLabel(t: Translate, run: Pick<MaintenanceRun, 'trigger' | 'actor'>): string {
  switch (run.trigger) {
    case 'schedule': return t('maintenance.trigger.schedule')
    case 'api_token': return t('maintenance.trigger.apiToken', { actor: run.actor })
    case 'manual': return t('maintenance.trigger.manual', { actor: run.actor })
  }
}

export function durationLabel(run: Pick<MaintenanceRun, 'startedAt' | 'endedAt'>): string {
  if (!run.endedAt) return '—'
  const ms = new Date(run.endedAt).getTime() - new Date(run.startedAt).getTime()
  if (!Number.isFinite(ms) || ms < 0) return '—'

  return elapsedClock(ms)
}

// One whole message per count and verb, so each language agrees the two its own way.
function changedCount(t: Translate, run: Pick<MaintenanceRun, 'jobType' | 'dryRun'>, n: number): string {
  if (run.jobType === 'prune') {
    return run.dryRun ? t('maintenance.counts.wouldPrune', { n }, n) : t('maintenance.counts.pruned', { n }, n)
  }
  return run.dryRun ? t('maintenance.counts.wouldRefresh', { n }, n) : t('maintenance.counts.refreshed', { n }, n)
}

function failedCount(t: Translate, n: number): string {
  return t('maintenance.counts.failed', { n }, n)
}

function skippedCount(t: Translate, n: number): string {
  return t('maintenance.counts.skipped', { n }, n)
}

export function runSummaryLine(t: Translate, run: MaintenanceRun): string | null {
  const summary = run.summary
  if (!summary) return null
  const parts: string[] = []
  if (summary.updated > 0) parts.push(changedCount(t, run, summary.updated))
  if (summary.failed > 0) parts.push(failedCount(t, summary.failed))
  if (summary.skipped > 0 && parts.length === 0) parts.push(skippedCount(t, summary.skipped))
  return parts.length ? parts.join(' · ') : null
}

// Every count a run report carries, zeros included (maintenance.md §10.7): Run history is the
// record of runs, where runSummaryLine is the at-a-glance line of a list. An up-to-date target is
// a skipped one, so the counts add up to what was checked.
export function runCountsLine(t: Translate, run: MaintenanceRun): string | null {
  const summary = run.summary
  if (!summary) return null
  return [
    t('maintenance.counts.checked', { n: summary.scanned }, summary.scanned),
    changedCount(t, run, summary.updated),
    skippedCount(t, summary.skipped),
    failedCount(t, summary.failed),
  ].join(' · ')
}

const AGENT_OFFLINE_DETAIL = 'agent offline'
const REGISTRY_AUTH_FAILED_DETAIL = 'registry auth failed'

export function hasOfflineTarget(targets: TargetResult[] | undefined): boolean {
  return !!targets?.some(target => target.detail === AGENT_OFFLINE_DETAIL)
}

// The targets the registry refused the credential for, which the runner records under its own
// fixed detail (internal/maintenance/outcome.go registryFailureDetail).
export function registryAuthFailures(targets: TargetResult[] | undefined): TargetResult[] {
  return (targets ?? []).filter(target => target.detail === REGISTRY_AUTH_FAILED_DETAIL)
}

// A target node's agent must be online to actually run anything on it (mirrors
// internal/maintenance's evaluatePruneTarget/evaluateTarget, which fail — not skip — a target
// whose agent isn't online). 'degraded' (Docker unreachable) and 'none' (no agent) are both
// as unreachable as 'offline' from a "will this job actually do anything" standpoint.
function isTargetNodeReachable(node: Pick<JobTargetNode, 'agentState'>): boolean {
  return node.agentState === 'online'
}

// The job fields reachability is read from. A scan is never blocked by one: it checks registries
// from the controller and dispatches to no node, so the nodes it reports say where its workloads
// run, not where it has to reach.
type JobReach = Pick<Job, 'type' | 'targetNodes'>

export function unreachableTargetNodes(job: JobReach | undefined): JobTargetNode[] {
  if (!job || job.type === 'scan') return []
  return job.targetNodes.filter(node => !isTargetNodeReachable(node))
}

// True only when the job has at least one target and every one of them is unreachable — an
// empty target list (a job with no matching nodes/services yet) is not "blocked", and neither is
// a scan.
export function allTargetNodesUnreachable(job: JobReach | undefined): boolean {
  if (!job || job.type === 'scan') return false
  return job.targetNodes.length > 0 && job.targetNodes.every(node => !isTargetNodeReachable(node))
}
