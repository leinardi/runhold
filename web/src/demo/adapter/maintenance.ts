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

import { relativeToISO, DEMO_NOW } from '../time'
import type { DLMaintenanceJob, DLMaintenanceTarget, DLNodePrune } from '../dataset'
import { DL } from '../dataset'
import { nodeId, serviceId, maintRunId, paginate, type Job, type JobTargetNode, type MaintenanceRun, type TargetResult, type RunSummary, type JobRunAccepted, type PrunePolicy, type PruneResult, type PruneCategoryResult } from './mappers'
import { ALL_NODES } from './indexes'

// Jobs are file-defined only — canonical names/types come from JobsFromConfig, not the
// design-system fixture's human id/category.
const JOB_NAME_BY_FIXTURE_ID: Record<string, string> = {
  'image-check': 'digest-refresh',
  'image-scan': 'image-scan',
  prune: 'prune',
}
const JOB_TYPE_BY_FIXTURE_ID: Record<string, Job['type']> = {
  'image-check': 'digest_refresh',
  'image-scan': 'scan',
  prune: 'prune',
}
// Each job's key in the controller's config file, as internal/maintenance names it.
const CONFIG_KEY_BY_TYPE: Record<Job['type'], string> = {
  digest_refresh: 'maintenance.digest_refresh',
  scan: 'maintenance.image_scan',
  prune: 'maintenance.prune',
}

function mapTargetOutcome(result: string): TargetResult['result'] {
  switch (result) {
    case 'ok': return 'updated'
    case 'would': return 'would_refresh'
    case 'fail': return 'failed'
    default: return 'skipped' // 'skip' | 'warn' (offline/unreachable) — no direct equivalent
  }
}

// Prune targets use a disjoint result vocabulary (pruned/would_prune, and an offline agent is
// `failed` rather than `skipped` — internal/maintenance/runner.go evaluatePruneTarget never
// pretends an unreachable node "succeeded").
function mapPruneTargetOutcome(result: string): TargetResult['result'] {
  switch (result) {
    case 'ok': return 'pruned'
    case 'would': return 'would_prune'
    default: return 'failed' // 'fail' | 'warn' (offline/unreachable)
  }
}

export function mapRunStatus(outcome: string): MaintenanceRun['status'] {
  switch (outcome) {
    case 'ok': return 'completed'
    case 'warn': return 'partial'
    case 'fail': return 'failed'
    case 'skip': return 'skipped'
    default: return 'completed'
  }
}

function parseDurationMs(duration: string): number {
  const [minutes, seconds] = duration.split(':').map(Number)
  return ((minutes ?? 0) * 60 + (seconds ?? 0)) * 1000
}

function parseMoreCount(more?: string): number {
  const match = more?.match(/^(\d+)/)
  return match ? Number(match[1]) : 0
}

function parseSizeToBytes(size: string): number {
  const match = /^([\d.]+)\s*(B|KB|MB|GB|TB)$/i.exec(size)
  if (!match) return 0
  const unitBytes: Record<string, number> = { B: 1, KB: 1000, MB: 1000 ** 2, GB: 1000 ** 3, TB: 1000 ** 4 }
  return Math.round(parseFloat(match[1]!) * unitBytes[match[2]!.toUpperCase()]!)
}

function toPruneCategory([count, size]: DLNodePrune['containers']): PruneCategoryResult {
  return { count, spaceReclaimed: parseSizeToBytes(size) }
}

// The prune job's targets don't carry their own structured per-category breakdown in the
// design-system fixture (only a human `detail` string) — the matching node's own `prune` fixture
// (DL.nodes[i].prune) already has it, and is exactly the data a real prune outcome would report
// for that node.
export function pruneResultForNode(nodeSlug: string): PruneResult | undefined {
  const dl = DL.nodes.find(n => n.id === nodeSlug)?.prune
  if (!dl) return undefined
  return {
    containers: toPruneCategory(dl.containers),
    images: toPruneCategory(dl.images),
    networks: toPruneCategory(dl.networks),
    volumes: toPruneCategory(dl.volumes),
    buildCache: toPruneCategory(dl.buildcache),
  }
}

// The run report's detail for a target whose registry rejected the credential is the runner's own
// fixed text (internal/maintenance/outcome.go registryFailureDetail); the fixture's 401 wording is
// what the job's registryAuth signal names instead.
const REGISTRY_AUTH_FAILED_DETAIL = 'registry auth failed'

function targetDetail(t: DLMaintenanceTarget, registryAuthTarget: string | undefined): string {
  return t.result === 'fail' && t.target === registryAuthTarget ? REGISTRY_AUTH_FAILED_DETAIL : t.detail
}

// A refresh target's image is its workload's declared reference, so the job page can find the
// Images record its registry and check failure are read from.
function workloadImage(target: string): string {
  const w = DL.workloads.find(x => x.id === target)
  if (!w) throw new Error(`demo maintenance target ${target} has no workload`)
  return w.image
}

function toTargetResult(
  t: DLMaintenanceTarget,
  index: number,
  jobType: Job['type'] = 'digest_refresh',
  registryAuthTarget?: string,
): TargetResult {
  if (jobType === 'prune') {
    const result = mapPruneTargetOutcome(t.result)
    return {
      targetType: 'node',
      targetId: nodeId(t.target),
      targetName: t.target,
      serviceId: nodeId(t.target),
      service: t.target,
      node: nodeId(t.node),
      image: '',
      result,
      detail: t.detail,
      durationMs: 400 + index * 50,
      prune: result === 'pruned' || result === 'would_prune' ? pruneResultForNode(t.node) : undefined,
    }
  }
  return {
    targetType: 'service',
    targetId: serviceId(t.target),
    targetName: t.target,
    serviceId: serviceId(t.target),
    service: t.target,
    node: nodeId(t.node),
    image: workloadImage(t.target),
    result: mapTargetOutcome(t.result),
    detail: targetDetail(t, registryAuthTarget),
    durationMs: 400 + index * 50,
  }
}

function isCountedAsChanged(result: TargetResult['result']): boolean {
  return result === 'updated' || result === 'would_refresh' || result === 'pruned' || result === 'would_prune'
}

function toMaintenanceRun(
  fx: DLMaintenanceJob,
  entry: DLMaintenanceJob['history'][number],
  index: number,
  jobName: string,
  jobType: Job['type'],
): MaintenanceRun {
  const startedAt = relativeToISO(entry.at)
  const endedAt = new Date(new Date(startedAt).getTime() + parseDurationMs(entry.duration)).toISOString()
  const targets = entry.targets.map((t, i) => toTargetResult(t, i, jobType, fx.registryAuth?.target))
  const extra = parseMoreCount(entry.more)
  const isManual = entry.trigger.startsWith('manual')
  const summary: RunSummary = {
    scanned: targets.length + extra,
    updated: targets.filter(t => isCountedAsChanged(t.result)).length,
    skipped: targets.filter(t => t.result === 'skipped').length + extra,
    failed: targets.filter(t => t.result === 'failed').length,
  }
  return {
    runId: maintRunId(`${fx.id}:${index}`),
    jobName,
    jobType,
    trigger: isManual ? 'manual' : 'schedule',
    actor: isManual ? (entry.trigger.replace(/^manual\s*\S+\s*/i, '').trim() || 'admin') : 'scheduler',
    status: mapRunStatus(entry.outcome),
    // A scan is monitor-only: the runner records every scan run as a dry run
    // (internal/maintenance/runner.go effectiveDryRun), so its changes read "would refresh".
    dryRun: jobType === 'scan',
    startedAt,
    endedAt,
    summary,
    targets,
  }
}

function stripTargets(run: MaintenanceRun): MaintenanceRun {
  const { targets, ...rest } = run
  void targets
  return rest
}

// Demo has no per-job label-filtered target resolution (unlike the real backend's
// ResolveJobTargets) — every job targets every demo node, which still
// exercises the offline/degraded pill against the fixture's mixed-reachability nodes.
function jobTargetNodes(): JobTargetNode[] {
  return ALL_NODES.map(n => ({
    nodeId: n.nodeId,
    hostname: n.hostname,
    agentState: n.agentStatus ?? 'none',
  }))
}

// The demo's jobs are configured with no label filters: the digest refresh takes both target kinds
// whole, and prune every node.
function jobScope(type: Job['type']): Job['scope'] {
  const everything = { includeLabels: {}, excludeLabels: {} }
  if (type === 'digest_refresh') return { swarmServices: everything, composeContainers: everything }
  if (type === 'prune') return { nodes: { all: true, nodeIds: [], ...everything } }
  return {}
}

// A digest refresh takes every Swarm service and Compose workload — a standalone container is no
// refresh target — and a scan checks every workload. Prune acts on nodes and counts none.
function jobWorkloadCount(type: Job['type']): number | undefined {
  if (type === 'scan') return DL.workloads.length
  if (type === 'digest_refresh') return DL.workloads.filter(w => w.type !== 'Standalone').length
  return undefined
}

function toJob(fx: DLMaintenanceJob, runs: MaintenanceRun[]): Job {
  const type = JOB_TYPE_BY_FIXTURE_ID[fx.id]!
  return {
    name: JOB_NAME_BY_FIXTURE_ID[fx.id]!,
    type,
    source: 'file',
    configKey: CONFIG_KEY_BY_TYPE[type],
    enabled: fx.enabled,
    schedule: fx.cron,
    timezone: 'UTC',
    notifyOnFailure: true,
    scope: jobScope(type),
    workloadCount: jobWorkloadCount(type),
    nextRun: fx.enabled ? relativeToISO(fx.nextAt) : null,
    lastRun: runs[0] ? stripTargets(runs[0]) : null,
    prunePolicy: fx.category === 'prune' && fx.policy ? toPrunePolicy(fx.policy) : undefined,
    targetNodes: jobTargetNodes(),
  }
}

export function toPrunePolicy(policy: NonNullable<DLMaintenanceJob['policy']>): PrunePolicy {
  return {
    until: policy.until,
    containers: true,
    networks: true,
    images: true,
    buildCache: true,
    allImages: policy.allImages,
    volumes: policy.volumes,
  }
}

function buildDryRunReport(job: Job, fx: DLMaintenanceJob | undefined): MaintenanceRun {
  const rows = fx?.dryRun?.rows ?? []
  const targets = rows.map((t, i) => toTargetResult(t, i, job.type))
  const extra = parseMoreCount(fx?.dryRun?.more)
  const summary: RunSummary = {
    scanned: targets.length + extra,
    updated: targets.filter(t => isCountedAsChanged(t.result)).length,
    skipped: targets.filter(t => t.result === 'skipped').length + extra,
    failed: targets.filter(t => t.result === 'failed').length,
  }
  return {
    runId: maintRunId(`dry:${job.name}:${Date.now()}`),
    jobName: job.name,
    jobType: job.type,
    trigger: 'manual',
    actor: 'demo',
    status: 'completed',
    dryRun: true,
    startedAt: DEMO_NOW,
    endedAt: DEMO_NOW,
    summary,
    targets,
    prunePolicy: job.type === 'prune' && fx?.policy ? toPrunePolicy(fx.policy) : undefined,
  }
}

const MAINTENANCE_JOBS_FX = DL.maintenance

const RUNS_BY_FIXTURE_ID = new Map(
  MAINTENANCE_JOBS_FX.map(fx => [
    fx.id,
    fx.history.map((entry, idx) => toMaintenanceRun(fx, entry, idx, JOB_NAME_BY_FIXTURE_ID[fx.id]!, JOB_TYPE_BY_FIXTURE_ID[fx.id]!)),
  ]),
)

const ALL_JOBS: Job[] = MAINTENANCE_JOBS_FX.map(fx => toJob(fx, RUNS_BY_FIXTURE_ID.get(fx.id) ?? []))
const ALL_MAINT_RUNS: MaintenanceRun[] = MAINTENANCE_JOBS_FX.flatMap(fx => RUNS_BY_FIXTURE_ID.get(fx.id) ?? [])

const JOB_BY_NAME = new Map(ALL_JOBS.map(j => [j.name, j]))
export const JOB_FIXTURE_BY_NAME = new Map(MAINTENANCE_JOBS_FX.map(fx => [JOB_NAME_BY_FIXTURE_ID[fx.id]!, fx]))
const MAINT_RUN_BY_ID = new Map(ALL_MAINT_RUNS.map(r => [r.runId, r]))

// Recent runs is data.js's own maintenanceRuns, the cross-job list the kit shows, rather than every
// job's history flattened. Each row is the history run it names, so it opens the same run report
// the job's own history does.
const RECENT_MAINT_RUNS: MaintenanceRun[] = DL.maintenanceRuns.map((recent) => {
  const fx = MAINTENANCE_JOBS_FX.find(job => job.id === recent.jobId)
  const index = fx?.history.findIndex(entry => entry.at === recent.t) ?? -1
  const run = RUNS_BY_FIXTURE_ID.get(recent.jobId)?.[index]
  if (!run) throw new Error(`demo: recent run ${recent.jobId} at ${recent.t} is in no job's history`)
  return run
})

export function listJobsData(): { items: Job[]; total: number } {
  return { items: ALL_JOBS, total: ALL_JOBS.length }
}

export function listMaintenanceRunsData(params: URLSearchParams): { items: MaintenanceRun[]; total: number } {
  const jobName = params.get('jobName')
  const jobType = params.get('jobType')
  const status = params.get('status')

  // A job's own history is every run it has; the unfiltered list is the kit's Recent runs.
  let base = jobName ? ALL_MAINT_RUNS : RECENT_MAINT_RUNS
  if (jobName) base = base.filter(r => r.jobName === jobName)
  if (jobType) base = base.filter(r => r.jobType === jobType)
  if (status) base = base.filter(r => r.status === status)
  base = [...base].sort((a, b) => new Date(b.startedAt).getTime() - new Date(a.startedAt).getTime())

  const { items, total } = paginate(base, params)
  return { items: items.map(stripTargets), total }
}

export function getMaintenanceRunData(runId: string): MaintenanceRun | undefined {
  return MAINT_RUN_BY_ID.get(runId)
}

export function runJobData(jobName: string, dryRun: boolean): MaintenanceRun | JobRunAccepted | undefined {
  const job = JOB_BY_NAME.get(jobName)
  if (!job) return undefined
  if (dryRun) return buildDryRunReport(job, JOB_FIXTURE_BY_NAME.get(jobName))
  return { runId: maintRunId(`manual:${jobName}:${Date.now()}`), status: 'running' }
}
