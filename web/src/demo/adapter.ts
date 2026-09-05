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

// Maps the data.js prototype dataset to the real OpenAPI schema types.
// One-way only: prototype shape → API shape. Called from handlers.ts.

import type { components } from '@/api/types.gen'
import { slugToId } from './ids'
import { relativeToISO, DEMO_NOW } from './time'
import type { DLWorkloadForensics, DLImageEntry, DLMaintenanceJob, DLMaintenanceTarget, DLNodePrune, DLRelease } from './dataset'
import { ApiError } from '@/api/errors'
import { DL } from './dataset'
import { formatPruneResultDetail } from '@/lib/pruneFormat'
import { composeWorkloadId, standaloneWorkloadId, swarmWorkloadId } from '@/lib/workloadId'

type Agent = components['schemas']['Agent']
type Me = components['schemas']['Me']
type Node = components['schemas']['Node']
type NodeTelemetry = components['schemas']['NodeTelemetry']
type Service = components['schemas']['Service']
type Task = components['schemas']['Task']
type Container = components['schemas']['Container']
type Workload = components['schemas']['Workload']
type Network = components['schemas']['Network']
type ResourceConsumer = components['schemas']['ResourceConsumer']
type SafeToRemove = components['schemas']['SafeToRemove']
type Volume = components['schemas']['Volume']
type SwarmConfig = components['schemas']['SwarmConfig']
type SwarmSecret = components['schemas']['SwarmSecret']
type TerminalSession = components['schemas']['TerminalSession']
type AuditEvent = components['schemas']['AuditEvent']
type PaginationMeta = components['schemas']['PaginationMeta']
type ActionAccepted = components['schemas']['ActionAccepted']
type Image = components['schemas']['Image']
type RefreshRun = components['schemas']['RefreshRun']
type RefreshHistoryList = components['schemas']['RefreshHistoryList']
type ServiceTimelineEntry = components['schemas']['ServiceTimelineEntry']
type ServiceTimelineList = components['schemas']['ServiceTimelineList']
type ServiceStats = components['schemas']['ServiceStats']
type ContainerStats = components['schemas']['ContainerStats']
type ServerInfo = components['schemas']['ServerInfo']
type ControllerStatus = components['schemas']['ControllerStatus']
type Job = components['schemas']['Job']
type JobTargetNode = components['schemas']['JobTargetNode']
type MaintenanceRun = components['schemas']['MaintenanceRun']
type TargetResult = components['schemas']['TargetResult']
type RunSummary = components['schemas']['RunSummary']
type JobRunAccepted = components['schemas']['JobRunAccepted']
type PrunePolicy = components['schemas']['PrunePolicy']
type PruneResult = components['schemas']['PruneResult']
type PruneCategoryResult = components['schemas']['PruneCategoryResult']
type NodePrunePlan = components['schemas']['NodePrunePlan']

// ─── Build indexed lookups at module init ──────────────────────────────────

function nodeId(slug: string) { return slugToId('node:' + slug) }
function agentId(slug: string) { return slugToId('agent:' + slug) }
function serviceId(slug: string) { return slugToId('service:' + slug) }
function containerId(slug: string) { return slugToId('container:' + slug) }
function taskId(slot: string) { return slugToId('task:' + slot) }
function networkId(name: string) { return slugToId('network:' + name) }
function configId(name: string) { return slugToId('config:' + name) }
function secretId(name: string) { return slugToId('secret:' + name) }
function auditId(index: number) { return slugToId('audit:' + index) }
function maintRunId(slug: string) { return slugToId('maintrun:' + slug) }

// Pre-build all IDs (populates reverse map in ids.ts so lookups work both ways)
DL.nodes.forEach(n => { nodeId(n.id); agentId(n.id) })
DL.workloads.forEach(w => serviceId(w.id))
DL.containers.forEach(c => containerId(c.id))
Object.entries(DL.tasks).forEach(([, tasks]) => tasks.forEach(t => taskId(t.slot)))
DL.resources.networks.forEach(n => networkId(n.name))
DL.resources.configs.forEach(c => configId(c.name))
DL.resources.secrets.forEach(s => secretId(s.name))
DL.activity.forEach((_, i) => auditId(i))

// ─── Conversion helpers ────────────────────────────────────────────────────

// The design fixture states disk as human strings ("120 GB", "8.2 GB", "—"), because the mock was
// read by a human. The API states it as a percentage and two byte counts, so the demo converts
// rather than inventing a second set of numbers: what the console renders in demo is then the same
// arithmetic it does against a real agent's reading. Decimal units, matching lib/pruneFormat.
const SIZE_UNITS: Record<string, number> = {
  B: 1,
  KB: 1e3,
  MB: 1e6,
  GB: 1e9,
  TB: 1e12,
}

function parseSize(value: string | undefined): number | null {
  if (!value) return null
  const match = /^([\d.]+)\s*([A-Z]+)$/.exec(value.trim())
  const unit = match ? SIZE_UNITS[match[2]] : undefined
  if (!match || unit === undefined) return null

  return Number.parseFloat(match[1]) * unit
}

// A node whose agent never reported a reading has no telemetry at all, which is a different fact
// from a reading of zero — the fixture spells that case "—".
function toNodeTelemetry(n: (typeof DL.nodes)[number]): NodeTelemetry | undefined {
  const total = parseSize(n.disk.total)
  const used = parseSize(n.disk.used)
  const reclaimable = parseSize(n.disk.reclaimable)
  if (used === null && reclaimable === null) return undefined

  return {
    diskUsedPercent: total !== null && used !== null ? (used / total) * 100 : null,
    diskTotalBytes: total !== null && used !== null ? total : null,
    reclaimableBytes: reclaimable,
    collectedAt: relativeToISO(n.lastSeen),
  }
}

function toNode(n: (typeof DL.nodes)[number]): Node {
  return {
    telemetry: toNodeTelemetry(n),
    nodeId: nodeId(n.id),
    hostname: n.id,
    role: n.role as Node['role'],
    availability: 'active',
    status: n.swarm === 'ready' ? 'ready' : 'down',
    managerStatus: n.leader ? 'leader' : (n.role === 'manager' ? 'reachable' : null),
    engineVersion: n.engine,
    os: 'linux',
    arch: 'amd64',
    addr: n.addr,
    labels: {},
    cpuCount: 4,
    memBytes: 8 * 1024 * 1024 * 1024,
    agentStatus: n.agent as Node['agentStatus'],
    lastSeenAt: relativeToISO(n.lastSeen),
  }
}

function toAgent(n: (typeof DL.nodes)[number]): Agent {
  return {
    agentId: agentId(n.id),
    displayName: n.id,
    hostname: n.id,
    os: 'linux',
    arch: 'amd64',
    engineVersion: n.engine,
    swarmRole: n.role as Agent['swarmRole'],
    nodeId: nodeId(n.id),
    status: n.agent as Agent['status'],
    enrolledAt: relativeToISO('90d'),
    lastSeenAt: relativeToISO(n.lastSeen),
    lastError: n.agent === 'offline' ? 'agent unreachable' : (n.agent === 'degraded' ? 'agent degraded' : null),
  }
}

function getServiceMode(mode?: string): Service['mode'] {
  if (mode === 'job') return 'replicated-job'
  return (mode ?? 'replicated') as Service['mode']
}

type UpdateState = Service['updateState']
const validUpdateStates: ReadonlySet<string> = new Set([
  'current', 'update-available', 'major-available', 'pinned', 'semver-pinned', 'monitor',
  'auth-failed',
])

function getServiceUpdateState(_status: string, update: string): UpdateState {
  // Transient Docker service update states (updating/paused/complete) are not image
  // intelligence states — omit them until a dedicated service-update-status field exists.
  if (!update || update === 'current') return null
  if (update === 'available') return 'update-available'
  // The prototype's own word for the state release detection produces (D1): the workload is
  // current on its own reference and a newer major exists behind another one.
  if (update === 'major') return 'major-available'
  if (update === 'registry-auth') return 'auth-failed'
  return validUpdateStates.has(update) ? (update as NonNullable<UpdateState>) : null
}

// The D1 overlay, as the controller applies it: a workload settled on its own reference, with a
// newer major behind a different one, reads as major-available. States with something more
// actionable to say — an available digest, a registry failure — outrank it and are left alone.
const OVERLAY_ELIGIBLE: ReadonlySet<string> = new Set([
  'current', 'monitor', 'pinned', 'semver-pinned',
])

// `update` is the fixture's own word, because a null state is two different things here: a workload
// that is genuinely current, and one whose transient Docker state getServiceUpdateState omits. Only
// the first is settled on its reference, and only a settled workload is raised.
function overlayRelease(
  state: UpdateState,
  release: DLRelease | undefined,
  update: string,
): UpdateState {
  if (release?.status !== 'major-available') return state

  const known = state ?? null
  const settled = known === null
    ? (update === '' || update === 'current')
    : OVERLAY_ELIGIBLE.has(known)

  return settled ? 'major-available' : state
}

function toService(w: (typeof DL.workloads)[number]): Service & { forensics?: DLWorkloadForensics } {
  return {
    serviceId: serviceId(w.id),
    name: w.id,
    imageRef: w.image,
    imageDigest: w.running !== '—' ? w.running : null,
    remoteDigest: w.remote && w.remote !== '—' ? w.remote : null,
    mode: getServiceMode(w.mode),
    replicasDesired: w.replicas[1],
    replicasRunning: w.replicas[0],
    updateState: overlayRelease(getServiceUpdateState(w.status, w.update), w.release, w.update),
    release: w.release,
    stackName: w.stack ?? w.compose ?? null,
    labels: w.labels ?? {},
    collectedAt: DEMO_NOW,
    flags: w.flags as Service['flags'],
    forensics: w.forensics ? {
      ...w.forensics,
      lastStart: formatFixtureDateTime(w.forensics.lastStart),
      lastEnd: formatFixtureDateTime(w.forensics.lastEnd),
    } : undefined,
  }
}

function formatFixtureDateTime(value: string): string {
  if (value === '—') return value
  return relativeToISO(value).replace('T', ' ').replace(/\.\d{3}Z$/, ' UTC')
}

function getTaskDesiredState(state: string, desired?: string): 'running' | 'shutdown' {
  return (desired ?? (state === 'failed' ? 'shutdown' : 'running')) as 'running' | 'shutdown'
}

function getTaskExitCode(state: string, exitCode?: number): number | null {
  return exitCode !== undefined ? exitCode : (state === 'failed' ? 1 : null)
}

function getTaskContainerId(id?: string | null): string | null {
  return id ? containerId(id) : null
}

function getTaskImageDigest(digest?: string): string | null {
  return digest && digest !== '—' ? digest : null
}

function getTaskFinishedAt(state: string): string | null {
  return state === 'failed' ? relativeToISO('2m') : null
}

function toTask(t: (typeof DL.tasks)[string][number], workloadSlug: string): Task & { imageDigest?: string | null } {
  const svcId = serviceId(workloadSlug)
  const slotNum = parseInt(t.slot.match(/\.(\d+)$/)?.[1] ?? '1', 10)
  const w = DL.workloads.find(x => x.id === workloadSlug)
  return {
    taskId: t.taskId ? taskId(t.taskId) : taskId(t.slot),
    serviceId: svcId,
    slot: slotNum,
    nodeId: nodeId(t.node),
    desiredState: getTaskDesiredState(t.state, t.desired),
    currentState: t.state,
    error: t.err ?? null,
    exitCode: getTaskExitCode(t.state, t.exitCode),
    image: w?.image ?? '',
    containerId: getTaskContainerId(t.containerId),
    createdAt: relativeToISO(t.since),
    startedAt: relativeToISO(t.since),
    finishedAt: getTaskFinishedAt(t.state),
    imageDigest: getTaskImageDigest(t.digest),
  }
}

function getComposeProject(c: (typeof DL.containers)[number], w?: (typeof DL.workloads)[number]): string | null {
  return c.composeProject ?? (c.owner === 'Compose service' ? (w?.compose ?? c.workload) : null)
}

function getComposeService(c: (typeof DL.containers)[number]): string | null {
  return c.composeService ?? (c.owner === 'Compose service' ? c.workload : null)
}

function mapContainerPorts(publishedPorts?: { published: number; target: number; proto: string }[]): Record<string, never>[] {
  if (!publishedPorts) return []
  return publishedPorts.map(p => ({
    IP: '0.0.0.0',
    PrivatePort: p.target,
    PublicPort: p.published,
    Type: p.proto,
  })) as unknown as Record<string, never>[]
}

// serviceId is the Swarm service a container is a task of. A Compose container has none — it is
// identified by its project and service labels — and giving it one made the projection treat every
// Compose container as a Swarm task instance, so demo mode minted no Compose workload at all.
function getServiceId(c: (typeof DL.containers)[number]): string | null {
  return c.owner === 'Swarm service' ? serviceId(c.workload) : null
}

function getContainerName(c: (typeof DL.containers)[number]): string {
  return '/' + (c.name ?? c.id)
}

function getContainerStatus(state: string): string {
  return state === 'failed' ? 'exited' : state
}

function getContainerHealth(health?: string | null): Container['healthStatus'] {
  return (health === 'stale' ? null : health) as Container['healthStatus']
}

function getContainerTaskId(id?: string | null): string | null {
  return id ? taskId(id) : null
}

function toContainer(c: (typeof DL.containers)[number]): Container {
  const w = DL.workloads.find(x => x.id === c.workload)
  return {
    containerId: containerId(c.id),
    name: getContainerName(c),
    agentId: agentId(c.node),
    nodeId: nodeId(c.node),
    imageRef: c.image,
    imageId: c.imageId ?? null,
    status: getContainerStatus(c.state),
    healthStatus: getContainerHealth(c.health),
    restartCount: c.restartCount ?? 0,
    taskId: getContainerTaskId(c.taskId),
    serviceId: getServiceId(c),
    composeProject: getComposeProject(c, w),
    composeService: getComposeService(c),
    labels: c.labels ?? {},
    ports: mapContainerPorts(c.publishedPorts),
    createdAt: relativeToISO(c.since),
    startedAt: relativeToISO(c.since),
    collectedAt: DEMO_NOW,
  }
}


/**
 * The demo dataset records how many things use each resource, not which — the design mock is a
 * count. Synthesize that many consumers deterministically so the UI has real rows to render, and
 * derive the two independent answers the API now carries: `safeToRemove` is about whether anything
 * is using it, `removalEligible` about whether Runhold supports removing that kind at all.
 */
function demoConsumers(resource: string, count: number): ResourceConsumer[] {
  return Array.from({ length: count }, (_, i) => ({
    type: 'container' as const,
    id: `${resource}-consumer-${i + 1}`,
    name: `${resource}-consumer-${i + 1}`,
  }))
}

function demoSafety(usedBy: number): SafeToRemove {
  return usedBy > 0 ? 'in-use' : 'safe'
}

function demoRemoval(removable: boolean): {
  removalEligible: boolean
  removalBlockedReason?: string
} {
  return removable
    ? { removalEligible: true }
    : {
        removalEligible: false,
        removalBlockedReason: 'Runhold does not support removing this resource',
      }
}

function toNetwork(n: (typeof DL.resources.networks)[number]): Network {
  return {
    networkId: networkId(n.name),
    name: n.name,
    driver: n.driver,
    scope: n.scope as Network['scope'],
    attachable: n.attachable,
    internal: n.internal,
    labels: {},
    usedBy: demoConsumers(n.name, n.usedBy),
    safeToRemove: demoSafety(n.usedBy),
    ...demoRemoval(n.removable),
  }
}

function toVolume(v: (typeof DL.resources.volumes)[number]): Volume {
  return {
    volumeName: v.name,
    agentId: agentId(DL.nodes[0].id),
    driver: v.driver,
    scope: 'local',
    labels: {},
    mountPoint: v.mountpoint,
    usedBy: demoConsumers(v.name, v.usedBy),
    safeToRemove: demoSafety(v.usedBy),
    ...demoRemoval(v.driver === 'local'),
    lastSeenUsedAt: relativeToISO(v.lastUsed),
    protected: v.protected,
    reclaimCandidate: v.reclaim,
  }
}

function toConfig(c: (typeof DL.resources.configs)[number]): SwarmConfig {
  const labels: Record<string, string> = {}
  for (const label of c.labels) {
    const eq = label.indexOf('=')
    if (eq >= 0) labels[label.slice(0, eq)] = label.slice(eq + 1)
    else labels[label] = ''
  }
  return {
    configId: configId(c.name),
    name: c.name,
    labels,
    createdAt: relativeToISO(c.created),
    updatedAt: relativeToISO(c.created),
    usedBy: demoConsumers(c.name, c.usedBy),
    safeToRemove: demoSafety(c.usedBy),
    ...demoRemoval(c.removable),
  }
}

function toSecret(s: (typeof DL.resources.secrets)[number]): SwarmSecret {
  return {
    secretId: secretId(s.name),
    name: s.name,
    labels: {},
    createdAt: relativeToISO(s.created),
    updatedAt: relativeToISO(s.created),
    usedBy: demoConsumers(s.name, s.usedBy),
    safeToRemove: demoSafety(s.usedBy),
    ...demoRemoval(s.removable),
  }
}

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

function mapRunStatus(outcome: string): MaintenanceRun['status'] {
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
function pruneResultForNode(nodeSlug: string): PruneResult | undefined {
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

function toTargetResult(t: DLMaintenanceTarget, index: number, jobType: Job['type'] = 'digest_refresh'): TargetResult {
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
    image: `${t.target}:latest`,
    result: mapTargetOutcome(t.result),
    detail: t.detail,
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
  const targets = entry.targets.map((t, i) => toTargetResult(t, i, jobType))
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
    dryRun: false,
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
// ResolveJobTargets) — every prune/digest_refresh job targets every demo node, which still
// exercises the offline/degraded pill against the fixture's mixed-reachability nodes.
function jobTargetNodes(fx: DLMaintenanceJob): JobTargetNode[] {
  if (fx.category === 'scan') return []
  return ALL_NODES.map(n => ({
    nodeId: n.nodeId,
    hostname: n.hostname,
    agentState: n.agentStatus ?? 'none',
  }))
}

function toJob(fx: DLMaintenanceJob, runs: MaintenanceRun[]): Job {
  return {
    name: JOB_NAME_BY_FIXTURE_ID[fx.id]!,
    type: JOB_TYPE_BY_FIXTURE_ID[fx.id]!,
    source: 'file',
    enabled: fx.enabled,
    schedule: fx.cron,
    nextRun: fx.enabled ? relativeToISO(fx.nextAt) : null,
    lastRun: runs[0] ? stripTargets(runs[0]) : null,
    prunePolicy: fx.category === 'prune' && fx.policy ? toPrunePolicy(fx.policy) : undefined,
    targetNodes: jobTargetNodes(fx),
  }
}

function toPrunePolicy(policy: NonNullable<DLMaintenanceJob['policy']>): PrunePolicy {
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

// ─── Pre-computed collections ──────────────────────────────────────────────

const NODE_SLUGS = new Set(DL.nodes.map(n => n.id))

const ALL_AGENTS: Agent[] = DL.nodes.map(toAgent)
const ALL_NODES: Node[] = DL.nodes.map(toNode)
// Swarm fixtures only. The dataset describes Compose and standalone apps as workloads too, but a
// controller's /api/services never contains them — they exist there as containers — and serving
// them here as services minted ids that link to a workload nothing can resolve.
const ALL_SERVICES: Service[] = DL.workloads.filter(w => w.type === 'Swarm').map(toService)

const ALL_TASKS: Task[] = Object.entries(DL.tasks).flatMap(([wid, tasks]) =>
  tasks.map(t => toTask(t, wid)),
)

const ALL_CONTAINERS: Container[] = DL.containers.map(toContainer)
const ALL_NETWORKS: Network[] = DL.resources.networks.map(toNetwork)
const ALL_VOLUMES: Volume[] = DL.resources.volumes.map(toVolume)
const ALL_CONFIGS: SwarmConfig[] = DL.resources.configs.map(toConfig)
const ALL_SECRETS: SwarmSecret[] = DL.resources.secrets.map(toSecret)

const MAINTENANCE_JOBS_FX = DL.maintenance

const RUNS_BY_FIXTURE_ID = new Map(
  MAINTENANCE_JOBS_FX.map(fx => [
    fx.id,
    fx.history.map((entry, idx) => toMaintenanceRun(fx, entry, idx, JOB_NAME_BY_FIXTURE_ID[fx.id]!, JOB_TYPE_BY_FIXTURE_ID[fx.id]!)),
  ]),
)

const ALL_JOBS: Job[] = MAINTENANCE_JOBS_FX.map(fx => toJob(fx, RUNS_BY_FIXTURE_ID.get(fx.id) ?? []))
const ALL_MAINT_RUNS: MaintenanceRun[] = MAINTENANCE_JOBS_FX.flatMap(fx => RUNS_BY_FIXTURE_ID.get(fx.id) ?? [])

// Merge free-form activity fixtures with one synthetic job.run event per maintenance run so
// Activity ↔ run-report deep links (?runId=) have real data on both sides in demo mode.
const ALL_AUDIT: AuditEvent[] = [
  ...DL.activity.map((a, i) => toAudit(a, i)),
  ...ALL_MAINT_RUNS.map(toJobRunAudit),
].sort((a, b) => b.startedAt.localeCompare(a.startedAt))

// ID-keyed maps for single-item lookups
const AGENT_BY_ID = new Map(ALL_AGENTS.map(a => [a.agentId, a]))
const NODE_BY_ID = new Map(ALL_NODES.map(n => [n.nodeId, n]))
const SERVICE_BY_ID = new Map(ALL_SERVICES.map(s => [s.serviceId, s]))
const TASK_BY_ID = new Map(ALL_TASKS.map(t => [t.taskId, t]))
const CONTAINER_BY_ID = new Map(ALL_CONTAINERS.map(c => [c.containerId, c]))

// Which fixture workload a container backs, by the container's own API id.
//
// Built from the dataset's explicit `workload` field rather than matched on names: a standalone
// container's name and the workload it backs are routinely different (`open-speed-test` backs
// `speedtest`), and a name match would silently drop that workload's image-policy state.
const DL_WORKLOAD_BY_CONTAINER_ID = new Map(
  DL.containers.map(c => [containerId(c.id), DL.workloads.find(w => w.id === c.workload)]),
)
const NETWORK_BY_ID = new Map(ALL_NETWORKS.map(n => [n.networkId, n]))
const CONFIG_BY_ID = new Map(ALL_CONFIGS.map(c => [c.configId, c]))
const SECRET_BY_ID = new Map(ALL_SECRETS.map(s => [s.secretId, s]))
const AUDIT_BY_ID = new Map(ALL_AUDIT.map(e => [e.operationId, e]))
const JOB_BY_NAME = new Map(ALL_JOBS.map(j => [j.name, j]))
const JOB_FIXTURE_BY_NAME = new Map(MAINTENANCE_JOBS_FX.map(fx => [JOB_NAME_BY_FIXTURE_ID[fx.id]!, fx]))
const MAINT_RUN_BY_ID = new Map(ALL_MAINT_RUNS.map(r => [r.runId, r]))

// ─── Public query functions ────────────────────────────────────────────────

function paginate<T>(items: T[], params: URLSearchParams): { items: T[]; total: number } {
  const limit = params.has('limit') ? Math.max(1, parseInt(params.get('limit')!, 10)) : 200
  const offset = params.has('offset') ? Math.max(0, parseInt(params.get('offset')!, 10)) : 0
  return { items: items.slice(offset, offset + limit), total: items.length }
}

export function listAgentsData(): Agent[] {
  return ALL_AGENTS
}

export function getMeData(): Me {
  return {
    subject: 'demo-admin',
    displayName: 'roberto',
    role: 'admin',
    source: 'demo',
  }
}

/**
 * Two live terminal sessions, one attached and one detached — the state the Settings list exists
 * to make visible, since a detached session is exactly the one nobody is looking at.
 *
 * No terminal output appears here, and none ever will: session contents leave the controller only
 * through an authenticated owner's terminal WebSocket.
 */
export function listTerminalSessionsData(): { items: TerminalSession[]; total: number } {
  const hosts = ALL_CONTAINERS.slice(0, 2)
  if (hosts.length < 2) return { items: [], total: 0 }

  const items: TerminalSession[] = [
    {
      sessionId: '4f1c0a2e-9d3b-4c77-8f21-0a1b2c3d4e5f',
      containerId: hosts[0].containerId,
      containerName: hosts[0].name,
      nodeId: hosts[0].nodeId ?? '',
      agentId: hosts[0].agentId ?? '',
      owner: { source: 'demo', actor: 'roberto' },
      shell: '/bin/bash',
      state: 'attached',
      startedAt: relativeToISO('-18m'),
      lastInputAt: relativeToISO('-40s'),
      attachedAt: relativeToISO('-18m'),
      attachCount: 1,
    },
    {
      sessionId: '7b2d5e14-3c86-4a90-9e55-6f7a8b9c0d1e',
      containerId: hosts[1].containerId,
      containerName: hosts[1].name,
      nodeId: hosts[1].nodeId ?? '',
      agentId: hosts[1].agentId ?? '',
      owner: { source: 'demo', actor: 'roberto' },
      shell: '/bin/sh',
      state: 'detached',
      startedAt: relativeToISO('-2h'),
      lastInputAt: relativeToISO('-26m'),
      attachedAt: relativeToISO('-52m'),
      detachedAt: relativeToISO('-26m'),
      attachCount: 3,
    },
  ]

  return { items, total: items.length }
}

export function getAgentData(id: string): Agent | undefined {
  return AGENT_BY_ID.get(id)
}

export function listNodesData(): Node[] {
  return ALL_NODES
}

export function getNodeData(id: string): Node | undefined {
  return NODE_BY_ID.get(id)
}

export function inspectNodeData(id: string): Record<string, unknown> | undefined {
  const n = NODE_BY_ID.get(id)
  if (!n) return undefined
  const src = DL.nodes.find(x => nodeId(x.id) === id)
  return {
    ID: n.nodeId,
    Description: {
      Hostname: n.hostname,
      Resources: { NanoCPUs: 4_000_000_000, MemoryBytes: 8_589_934_592 },
      Engine: { EngineVersion: n.engineVersion },
    },
    Spec: { Role: n.role, Availability: 'active' },
    Status: { State: n.status, Addr: n.addr },
    ManagerStatus: n.role === 'manager'
      ? { Leader: src?.leader ?? false, Reachability: 'reachable' }
      : null,
  }
}

// Node-scoped prune preview (POST /api/nodes/{id}/prune/plan) — the node detail page's "Prune
// preview" section. Reuses the prune job's fixture policy and the node's own `prune` fixture
// data, mirroring what internal/maintenance.Runner.PlanNodePrune computes for real.
export function nodePrunePlanData(id: string): NodePrunePlan | undefined {
  const src = DL.nodes.find(n => nodeId(n.id) === id)
  if (!src) return undefined

  const pruneFx = JOB_FIXTURE_BY_NAME.get('prune')
  const prunePolicy: PrunePolicy = pruneFx?.policy
    ? toPrunePolicy(pruneFx.policy)
    : { containers: true, networks: true, images: true, buildCache: true, allImages: false, volumes: false }

  if (src.agent === 'offline') {
    return {
      targetType: 'node', targetId: id, targetName: src.id,
      serviceId: id, service: src.id, node: id, image: '',
      result: 'failed', detail: 'agent offline', durationMs: 120,
      prunePolicy,
    }
  }

  const prune = pruneResultForNode(src.id)
  return {
    targetType: 'node', targetId: id, targetName: src.id,
    serviceId: id, service: src.id, node: id, image: '',
    result: 'would_prune', detail: formatPruneResultDetail(prune), durationMs: 180,
    prune,
    prunePolicy,
  }
}

// ─── Workloads projection ──────────────────────────────────────────────────
//
// Mirrors internal/api/workloads: Swarm services, Compose services grouped by (agent, project,
// service), and the standalone containers that back neither. Demo mode has to project it here for
// the same reason the server does — there is no workloads table on either side.

function nodeHostname(id: string | null | undefined): string {
  if (!id) return ''

  return NODE_BY_ID.get(id)?.hostname ?? id
}

function agentOffline(agentIds: string[]): boolean {
  return agentIds.some(id => AGENT_BY_ID.get(id)?.status === 'offline')
}

function serviceWorkloadStatus(svc: Service): Workload['status'] {
  const desired = svc.replicasDesired ?? 0
  const running = svc.replicasRunning ?? 0
  if (svc.mode === 'global') return running === 0 ? 'exited' : 'running'
  if (desired === 0) return 'exited'
  if (running === 0) return 'failed'

  return running < desired ? 'pending' : 'running'
}

const CONTAINER_WORKLOAD_STATUS: Record<string, Workload['status']> = {
  running: 'running',
  restarting: 'restarting',
  paused: 'paused',
  created: 'pending',
  exited: 'exited',
  dead: 'failed',
}

// The catalog key is runhold.prune.protect (internal/labels), and the projection reads exactly it.
function isProtectedFixture(labels?: Record<string, string> | null): boolean {
  return labels?.['runhold.prune.protect'] === 'true'
}

// runhold.group and runhold.description, exactly as the server lifts them: the fixtures carry the
// labels, and the projection reads them, so the demo shows the same thing a real cluster would.
// Absent rather than empty when the label is unset.
function declaredLabels(
  labels?: Record<string, string> | null,
): Pick<Workload, 'group' | 'description'> {
  const result: Pick<Workload, 'group' | 'description'> = {}
  const group = labels?.['runhold.group']
  const description = labels?.['runhold.description']

  if (group) result.group = group
  if (description) result.description = description

  return result
}

function uniqueStrings(values: (string | null | undefined)[]): string[] {
  return [...new Set(values)].filter((v): v is string => !!v)
}

// Where a service is actually running: its live tasks only, and the agent on the node executing
// each one — not the manager that reported the task, which is what task.agentId names.
function servicePlacement(svc: Service): { nodes: string[]; agentIds: string[] } {
  const live = ALL_TASKS.filter(t => t.serviceId === svc.serviceId && t.desiredState === 'running')

  return {
    nodes: uniqueStrings(live.map(t => nodeHostname(t.nodeId))),
    agentIds: uniqueStrings(live.map(t => ALL_AGENTS.find(a => a.nodeId === t.nodeId)?.agentId)),
  }
}

// A Swarm service's image and update facts. rolloutState is Docker's own rollout status, which the
// fixtures carry on the forensics block, and is a different question from image freshness.
function serviceImageFacts(
  svc: Service,
): Pick<Workload, 'imageRef' | 'imageDigest' | 'imageState' | 'updateState' | 'release' | 'rolloutState'> {
  return {
    imageRef: svc.imageRef,
    imageDigest: svc.imageDigest ?? null,
    imageState: 'uniform',
    updateState: svc.updateState ?? null,
    // Release detection answers per image reference, so a workload reports its service's answer
    // rather than one of its own.
    release: svc.release,
    rolloutState: (svc as { forensics?: DLWorkloadForensics }).forensics?.updateState ?? null,
  }
}

function serviceToWorkload(svc: Service): Workload {
  const { nodes, agentIds } = servicePlacement(svc)
  const flags = svc.flags ?? []
  const stale = flags.includes('agent-offline') || agentOffline(agentIds)

  return {
    ...serviceImageFacts(svc),
    id: swarmWorkloadId(svc.serviceId),
    type: 'swarm',
    name: svc.name,
    project: null,
    status: serviceWorkloadStatus(svc),
    replicasDesired: svc.replicasDesired ?? null,
    replicasRunning: svc.replicasRunning ?? null,
    refreshBlockedReason: stale ? 'an agent backing this workload is offline' : null,
    flags,
    nodes,
    agentIds,
    stale,
    protected: isProtectedFixture(svc.labels),
    ...declaredLabels(svc.labels),
    createdAt: null,
  }
}

// The identity of a container-backed workload: a Compose service is (agent, project, service), a
// standalone container is (agent, container), and its name is the one an operator would recognise.
function containerIdentity(cont: Container): Pick<Workload, 'id' | 'type' | 'name' | 'project'> {
  if (cont.composeProject && cont.composeService) {
    return {
      id: composeWorkloadId(cont.agentId ?? '', cont.composeProject, cont.composeService),
      type: 'compose',
      name: cont.composeService,
      project: cont.composeProject,
    }
  }

  return {
    id: standaloneWorkloadId(cont.agentId ?? '', cont.containerId),
    type: 'standalone',
    name: cont.name.replace(/^\//, ''),
    project: null,
  }
}

function groupStatus(cont: Container, group: Container[], running: number): Workload['status'] {
  if (running === 0) return CONTAINER_WORKLOAD_STATUS[cont.status] ?? 'pending'

  return running < group.length ? 'pending' : 'running'
}

// One image or a statement that there is not one. A group can run two references after a partial
// up, and naming either of them would be a confident answer to a question with no answer.
function groupImages(group: Container[]): Pick<Workload, 'imageRef' | 'imageState' | 'imageRefs'> {
  const refs = uniqueStrings(group.map(c => c.imageRef))

  if (refs.length > 1) return { imageRef: '', imageState: 'mixed', imageRefs: refs }

  return { imageRef: refs[0] ?? '', imageState: 'uniform' }
}

// COMPOSE_REFRESH_UNCONFIGURED are the fixture projects the agent has no compose_projects entry
// for, so the node reports it cannot refresh them.
//
// The refusal is per project rather than per node: an explicit configuration entry is the sole
// identity gate (roadmap §16.6), and a project nobody configured stays fully observable with the
// action disabled and its reason shown — which is the state most Compose projects are actually in.
const COMPOSE_REFRESH_UNCONFIGURED = new Set(['infra'])

// composeRefreshCommand is the argv the node would report for a configured project — the same shape
// internal/composecli builds, since the dialog that authorizes a refresh shows exactly this.
function composeRefreshCommand(project: string, service: string, scale: number): string[] {
  return [
    '/usr/local/lib/docker/cli-plugins/docker-compose',
    '--project-name', project,
    '--project-directory', `/srv/compose/${project}`,
    '--file', `/srv/compose/${project}/compose.yaml`,
    'up', '--detach', '--pull', 'always', '--no-deps', '--no-build',
    '--scale', `${service}=${scale}`,
    service,
  ]
}

// composeRefreshAvailability answers, for a Compose workload, what the server's projection would:
// either the sentence explaining why a refresh is unavailable, or the command a refresh would run.
function composeRefreshAvailability(
  workload: Pick<Workload, 'type' | 'project' | 'name' | 'imageState'>,
  stale: boolean,
  running: number,
): Pick<Workload, 'refreshBlockedReason' | 'refreshCommand'> {
  if (workload.imageState === 'mixed') {
    return {
      refreshBlockedReason:
        'the backing instances run different images; there is no single current digest to refresh',
    }
  }

  if (stale) return { refreshBlockedReason: 'an agent backing this workload is offline' }

  if (workload.type !== 'compose' || !workload.project) {
    // A standalone container has no declaration for a re-resolved digest to land in, so knowing its
    // image moved is as far as Runhold goes.
    return { refreshBlockedReason: 'digest refresh is not available for this workload type' }
  }

  if (COMPOSE_REFRESH_UNCONFIGURED.has(workload.project)) {
    return { refreshBlockedReason: 'this node cannot refresh this Compose project' }
  }

  if (running < 1) {
    // `--scale` is pinned to what is running, so there is nothing to pin and nothing to refresh —
    // the same answer derive.go gives below one instance.
    return { refreshBlockedReason: 'this workload has no running instance to refresh' }
  }

  return {
    refreshBlockedReason: null,
    refreshCommand: composeRefreshCommand(workload.project, workload.name, running),
  }
}

// The image answers for a container-backed workload, from the fixture workload behind its group.
// Mixed images have neither: release detection answers per image reference, and a group running
// several has no single one to answer about.
function containerImageAnswers(
  declared: (typeof DL.workloads)[number] | undefined,
  mixed: boolean,
): Pick<Workload, 'updateState' | 'release'> {
  if (mixed) return { updateState: null, release: undefined }

  const update = declared?.update ?? ''

  return {
    updateState: overlayRelease(getServiceUpdateState('', update), declared?.release, update),
    release: declared?.release,
  }
}

function containerToWorkload(cont: Container, group: Container[]): Workload {
  const agentIds = uniqueStrings(group.map(c => c.agentId))
  const running = group.filter(c => c.status === 'running').length
  const stale = agentOffline(agentIds)
  const images = groupImages(group)
  const identity = containerIdentity(cont)

  // The fixture workload behind this group, which is where its image-policy state lives. As of
  // v0.6 Phase 6.2 a Compose service and a standalone container both carry one, exactly as a Swarm
  // service does — the scan builds a check target per distinct image, platform and policy.
  const declared = DL_WORKLOAD_BY_CONTAINER_ID.get(cont.containerId)

  return {
    ...identity,
    ...images,
    ...composeRefreshAvailability(
      { ...identity, imageState: images.imageState },
      stale,
      running,
    ),
    status: groupStatus(cont, group, running),
    replicasDesired: group.length,
    replicasRunning: running,
    imageDigest: null,
    ...containerImageAnswers(declared, images.imageState === 'mixed'),
    rolloutState: null,
    flags: stale ? ['agent-offline'] : [],
    nodes: uniqueStrings(group.map(c => nodeHostname(c.nodeId))),
    agentIds,
    stale,
    protected: group.some(c => isProtectedFixture(c.labels)),
    // One instance's labels, the way the server reads them: they are the project's declaration and
    // identical across replicas.
    ...declaredLabels(cont.labels),
    createdAt: cont.createdAt ?? null,
  }
}

function containerWorkloads(): Workload[] {
  const groups = new Map<string, Container[]>()
  const result: Workload[] = []

  for (const cont of ALL_CONTAINERS) {
    // A container backing a Swarm task is an instance of a service already listed.
    if (cont.serviceId || cont.taskId) continue

    if (!cont.composeProject || !cont.composeService) {
      result.push(containerToWorkload(cont, [cont]))
      continue
    }

    const key = `${cont.agentId}\u0000${cont.composeProject}\u0000${cont.composeService}`
    const bucket = groups.get(key)
    if (bucket) bucket.push(cont)
    else groups.set(key, [cont])
  }

  for (const group of groups.values()) result.push(containerToWorkload(group[0]!, group))

  return result
}

// ALL_SERVICES holds Swarm fixtures only, so a Compose or standalone app is projected exactly once
// — from its containers, the way the server does it.
const ALL_WORKLOADS: Workload[] = [
  ...ALL_SERVICES.map(serviceToWorkload),
  ...containerWorkloads(),
]

function workloadMatchesSearch(w: Workload, search: string): boolean {
  if (!search) return true
  const needle = search.toLowerCase()

  return [w.name, w.imageRef, ...w.nodes, ...(w.imageRefs ?? [])]
    .some(v => v.toLowerCase().includes(needle))
}

const ACTIVE_ROLLBACK = new Set(['rollback_started', 'rollback_paused'])

function workloadNeedsAttention(w: Workload): boolean {
  return w.status === 'failed' || ACTIVE_ROLLBACK.has(w.rolloutState ?? '')
}

function workloadHasUpdate(w: Workload): boolean {
  return w.updateState === 'update-available'
}

// Read from the release object rather than from updateState: a newer minor or patch never changes
// the update state, so counting only major-available would undercount the chip.
const RELEASE_AVAILABLE = new Set(['patch-available', 'minor-available', 'major-available'])

function workloadHasRelease(w: Workload): boolean {
  return RELEASE_AVAILABLE.has(w.release?.status ?? '')
}

export function listWorkloadsData(params: URLSearchParams): {
  items: Workload[]
  total: number
  projects: string[]
  groups: string[]
  counts: {
    all: number
    needsAttention: number
    updatesAvailable: number
    releasesAvailable: number
  }
} {
  const type = params.get('type')
  const project = params.get('project')
  const group = params.get('group')
  const search = (params.get('search') ?? '').trim()

  const narrowed = ALL_WORKLOADS.filter(w =>
    (!type || w.type === type) &&
    (!project || w.project === project) &&
    (!group || w.group === group) &&
    workloadMatchesSearch(w, search),
  )

  const counts = {
    all: narrowed.length,
    needsAttention: narrowed.filter(workloadNeedsAttention).length,
    updatesAvailable: narrowed.filter(workloadHasUpdate).length,
    releasesAvailable: narrowed.filter(workloadHasRelease).length,
  }

  const chip = params.get('chip')
  let matched = narrowed
  if (chip === 'needsAttention') matched = narrowed.filter(workloadNeedsAttention)
  else if (chip === 'updatesAvailable') matched = narrowed.filter(workloadHasUpdate)
  else if (chip === 'newRelease') matched = narrowed.filter(workloadHasRelease)

  const sorted = [...matched].sort((a, b) => a.name.localeCompare(b.name))
  const page = paginate(sorted, params)

  const projects = [...new Set(ALL_WORKLOADS.map(w => w.project).filter(Boolean) as string[])].sort()
  // The whole fixture set, not the page: the picker has to offer a group whose only workload is on
  // a later page.
  const groups = [...new Set(ALL_WORKLOADS.map(w => w.group).filter(Boolean) as string[])].sort()

  return { items: page.items, total: page.total, projects, groups, counts }
}

export function getWorkloadData(id: string): Workload | undefined {
  return ALL_WORKLOADS.find(w => w.id === id)
}

export function listServicesData(params: URLSearchParams): { items: Service[]; total: number } {
  const stack = params.get('stack')
  const base = stack ? ALL_SERVICES.filter(s => s.stackName === stack) : ALL_SERVICES
  return paginate(base, params)
}

export function getServiceData(id: string): Service | undefined {
  return SERVICE_BY_ID.get(id)
}

function mapServiceEnv(envNames?: string[]): string[] {
  return envNames ? envNames.map(name => `${name}=`) : []
}

function mapServiceMounts(mounts?: { type: string; src: string; dest: string; ro: boolean }[]) {
  if (!mounts) return []
  return mounts.map(m => ({
    Type: m.type,
    Source: m.src,
    Target: m.dest,
    ReadOnly: m.ro,
  }))
}

function mapServiceConfigs(configs?: string[]) {
  if (!configs) return []
  return configs.map(name => ({
    ConfigName: name,
    File: { Name: name },
  }))
}

function mapServiceSecrets(secrets?: string[]) {
  if (!secrets) return []
  return secrets.map(name => ({
    SecretName: name,
    File: { Name: name },
  }))
}

function mapServiceNetworks(networks?: string[]) {
  if (!networks) return []
  return networks.map(name => ({
    Target: name,
  }))
}

function mapServicePorts(ports?: { published: number; target: number; proto: string }[]) {
  if (!ports) return []
  return ports.map(p => ({
    PublishedPort: p.published,
    TargetPort: p.target,
    Protocol: p.proto,
  }))
}

export function inspectServiceData(id: string): Record<string, unknown> | undefined {
  const s = SERVICE_BY_ID.get(id)
  if (!s) return undefined
  const w = DL.workloads.find(x => serviceId(x.id) === id)
  return {
    ID: s.serviceId,
    Spec: {
      Name: s.name,
      TaskTemplate: {
        ContainerSpec: {
          Image: s.imageRef,
          Env: mapServiceEnv(w?.envNames),
          Mounts: mapServiceMounts(w?.mounts),
          Configs: mapServiceConfigs(w?.configs),
          Secrets: mapServiceSecrets(w?.secrets),
        },
        Placement: {
          Constraints: w?.constraints ?? [],
        },
        LogDriver: w?.logDriver ? { Name: w.logDriver } : undefined,
        Networks: mapServiceNetworks(w?.networks),
        RestartPolicy: { Condition: 'on-failure' },
      },
      Mode: {
        Replicated: w?.mode === 'replicated' ? { Replicas: s.replicasDesired } : undefined,
        Global: w?.mode === 'global' ? {} : undefined,
      },
      EndpointSpec: {
        Ports: mapServicePorts(w?.ports),
      },
    },
    UpdateStatus: { State: w?.status ?? 'running' },
  }
}

export function listTasksData(params: URLSearchParams): { items: Task[]; total: number } {
  const svcId = params.get('service_id') ?? params.get('serviceId')
  const nId = params.get('node_id') ?? params.get('nodeId')
  let base = ALL_TASKS
  if (svcId) base = base.filter(t => t.serviceId === svcId)
  if (nId) base = base.filter(t => t.nodeId === nId)
  return paginate(base, params)
}

export function getTaskData(id: string): Task | undefined {
  return TASK_BY_ID.get(id)
}

export function listContainersData(params: URLSearchParams): { items: Container[]; total: number } {
  const svcId = params.get('service_id') ?? params.get('serviceId')
  const nId = params.get('node_id') ?? params.get('nodeId')
  const aId = params.get('agent_id') ?? params.get('agentId')
  const project = params.get('compose_project')
  const service = params.get('compose_service')
  let base = ALL_CONTAINERS
  if (svcId) base = base.filter(c => c.serviceId === svcId)
  if (nId) base = base.filter(c => c.nodeId === nId)
  if (aId) base = base.filter(c => c.agentId === aId)
  // The Compose filters narrow whatever the others returned, exactly as the server combines them:
  // a workload's instances are (agent, project, service), and any looser answer is another
  // workload's containers rendered as this one's.
  if (project) base = base.filter(c => c.composeProject === project)
  if (service) base = base.filter(c => c.composeService === service)
  return paginate(base, params)
}

export function getContainerData(id: string): Container | undefined {
  return CONTAINER_BY_ID.get(id)
}

function parseCpuQuota(cpuLimit?: string): number {
  const cpuNum = cpuLimit ? parseFloat(cpuLimit) : 0
  return isNaN(cpuNum) ? 0 : cpuNum * 100000
}

function parseMemLimit(limit?: string): number {
  if (!limit || limit === '—') return 0
  const m = limit.match(/^(\d+(?:\.\d+)?)\s*([GgMm])[Ii]?[Bb]/)
  if (!m) return 0
  const val = parseFloat(m[1])
  const unit = m[2].toLowerCase()
  if (unit === 'g') return val * 1024 * 1024 * 1024
  if (unit === 'm') return val * 1024 * 1024
  return 0
}

function buildPortBindings(publishedPorts?: { published: number; target: number; proto: string }[]): Record<string, unknown> {
  const PortBindings: Record<string, unknown> = {}
  if (publishedPorts) {
    for (const p of publishedPorts) {
      PortBindings[`${p.target}/${p.proto}`] = [{ HostPort: String(p.published) }]
    }
  }
  return PortBindings
}

function mapContainerMounts(mounts?: { type: string; src: string; dest: string; ro: boolean }[]) {
  if (!mounts) return []
  return mounts.map(m => ({
    Type: m.type,
    Source: m.src,
    Destination: m.dest,
    RW: !m.ro,
  }))
}

function mapContainerNetworks(networks?: { name: string; ip: string }[]) {
  return networks ? Object.fromEntries(networks.map(n => [n.name, { IPAddress: n.ip }])) : {}
}

function buildContainerInspectState(status: string, src?: (typeof DL.containers)[number]) {
  const running = status === 'running'
  if (!src) {
    return {
      Status: status,
      Running: running,
      Pid: running ? 12345 : 0,
      ExitCode: status === 'exited' ? 1 : 0,
      Error: '',
    }
  }

  const exitCode = src.exitCode ?? (status === 'exited' ? 1 : 0)
  return {
    Status: status,
    Running: running,
    Pid: running ? 12345 : 0,
    ExitCode: exitCode,
    Error: src.err || src.taskErr || '',
  }
}

function buildContainerInspectConfig(imageRef: string, src?: (typeof DL.containers)[number]) {
  return {
    Image: imageRef,
    Env: src?.envNames ? src.envNames.map(name => `${name}=`) : [],
    Entrypoint: src?.entrypoint ?? null,
    Cmd: src?.command ?? null,
    WorkingDir: src?.workdir ?? '/',
  }
}

function buildContainerInspectHostConfig(logDriver: string | undefined, cpuQuota: number, memBytes: number, PortBindings: Record<string, unknown>) {
  return {
    RestartPolicy: { Name: 'unless-stopped' },
    LogConfig: { Type: logDriver ?? 'json-file' },
    CpuQuota: cpuQuota,
    CpuPeriod: 100000,
    Memory: memBytes,
    PortBindings,
  }
}

function parsePlatform(platform?: string): [string, string] {
  const [os, arch] = (platform ?? 'linux/amd64').split('/')
  return [os ?? 'linux', arch ?? 'amd64']
}

export function inspectContainerData(id: string): Record<string, unknown> | undefined {
  const c = CONTAINER_BY_ID.get(id)
  if (!c) return undefined
  const src = DL.containers.find(x => containerId(x.id) === id)

  const cpuQuota = parseCpuQuota(src?.cpuLimit)
  const memBytes = parseMemLimit(src?.memLimit)
  const PortBindings = buildPortBindings(src?.publishedPorts)
  const [os, arch] = parsePlatform(src?.platform)

  return {
    Id: c.containerId,
    Name: '/' + (src?.name ?? c.containerId),
    State: buildContainerInspectState(c.status, src),
    Config: buildContainerInspectConfig(c.imageRef, src),
    HostConfig: buildContainerInspectHostConfig(src?.logDriver, cpuQuota, memBytes, PortBindings),
    Mounts: mapContainerMounts(src?.mounts),
    NetworkSettings: {
      Networks: mapContainerNetworks(src?.networks),
    },
    RepoDigests: src?.repoDigests ?? [],
    Os: os,
    Architecture: arch,
  }
}

// fallow-ignore-next-line complexity
function toImage(entry: DLImageEntry): Image {
  const updateMap: Record<string, Image['updateState']> = {
    available: 'update-available',
    current: 'current',
    major: 'major-available',
    pinned: 'pinned',
    monitor: 'monitor',
    'registry-auth': 'auth-failed',
  }
  const parts = entry.ref.split('/')
  const registry = parts.length > 1 ? parts[0] : 'docker.io'
  const repoTag = parts.length > 1 ? parts.slice(1).join('/') : parts[0]
  const [repository, tag] = repoTag.split(':')
  return {
    imageRef: entry.ref,
    registry,
    repository: repository ?? entry.ref,
    tag: tag ?? null,
    runningDigest: entry.digest ?? null,
    remoteDigest: entry.digest ?? null,
    indexDigest: null,
    platforms: entry.platform ? [entry.platform] : [],
    // Overlaid like every other surface: the controller applies the release rule per user and then
    // folds, and a single-user image that is current with a newer major comes back major-available.
    updateState: overlayRelease(
      updateMap[entry.update ?? ''] ?? null,
      entry.release,
      entry.update ?? '',
    ),
    // The fixture's own object, not one derived from the prototype's major/from/to shorthand: a
    // derivation could only ever say major-available, and the Images tab has to report the same
    // answer for a reference that every other surface reports.
    release: entry.release,
    policySource: entry.policy ? 'label' : 'default',
    failureClass: entry.update === 'registry-auth' ? 'auth' : null,
    failureDetail: entry.update === 'registry-auth' ? 'registry authentication failed' : null,
    lastCheckAt: DEMO_NOW,
    // Every non-auth-failure fixture represents a check that actually resolved a remote digest —
    // a genuine success, not merely an attempt — so lastSuccessAt tracks lastCheckAt for those;
    // the auth-failure fixture never succeeded, matching backend semantics (§9.10.4).
    lastSuccessAt: entry.update === 'registry-auth' ? null : DEMO_NOW,
    usedByServices: [],
    usedByContainers: [],
  }
}

const ALL_IMAGES: Image[] = DL.resources.images.map(toImage)

export function listImagesData(): { items: Image[]; total: number } {
  return { items: ALL_IMAGES, total: ALL_IMAGES.length }
}

export function listNetworksData(): { items: Network[]; total: number } {
  return { items: ALL_NETWORKS, total: ALL_NETWORKS.length }
}

export function getNetworkData(id: string): Network | undefined {
  return NETWORK_BY_ID.get(id)
}

export function listVolumesData(): { items: Volume[]; total: number } {
  return { items: ALL_VOLUMES, total: ALL_VOLUMES.length }
}

export function listConfigsData(): { items: SwarmConfig[]; total: number } {
  return { items: ALL_CONFIGS, total: ALL_CONFIGS.length }
}

export function getConfigData(id: string): SwarmConfig | undefined {
  return CONFIG_BY_ID.get(id)
}

export function listSecretsData(): { items: SwarmSecret[]; total: number } {
  return { items: ALL_SECRETS, total: ALL_SECRETS.length }
}

export function getSecretData(id: string): SwarmSecret | undefined {
  return SECRET_BY_ID.get(id)
}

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

export function listJobsData(): { items: Job[]; total: number } {
  return { items: ALL_JOBS, total: ALL_JOBS.length }
}

export function listMaintenanceRunsData(params: URLSearchParams): { items: MaintenanceRun[]; total: number } {
  const jobName = params.get('jobName')
  const jobType = params.get('jobType')
  const status = params.get('status')

  let base = ALL_MAINT_RUNS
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

export function demoActionData(): ActionAccepted {
  return {
    operationId: slugToId('op:' + Date.now()),
    status: 'accepted',
    message: 'Demo mode — no action taken',
  }
}

// The Compose refresh's 202 echoes back the argv the node will run, so the dialog that authorized
// it and the response describing it cannot disagree.
//
// A workload the projection refuses is refused here too, with that same sentence and the same 409
// the real endpoint answers — demo mode is where the refusal path is looked at, and answering
// "accepted" for something the product declines would teach the wrong thing about it.
export function demoComposeRefreshData(
  workloadId: string,
): ActionAccepted & { command?: string[] } {
  const workload = getWorkloadData(workloadId)

  if (!workload) throw new ApiError(404, 'not_found', `demo: workload '${workloadId}' not found`)

  if (workload.refreshBlockedReason) {
    throw new ApiError(409, 'refresh_blocked', workload.refreshBlockedReason)
  }

  return { ...demoActionData(), command: workload.refreshCommand }
}

function demoRefreshRuns(id: string): RefreshRun[] {
  const base = slugToId('run:' + id)
  const now = new Date()
  const ago = (secs: number) => new Date(now.getTime() - secs * 1000).toISOString()
  const runs: RefreshRun[] = [
    {
      id: base + '-1',
      targetType: 'service',
      targetId: id,
      serviceId: id,
      imageRef: 'nginx:latest',
      outcome: 'applied',
      decision: 'applied',
      actor: 'admin',
      startedAt: ago(3600),
      finishedAt: ago(3595),
      oldDigest: 'sha256:aaaa1111',
      newDigest: 'sha256:bbbb2222',
    },
    {
      id: base + '-2',
      targetType: 'service',
      targetId: id,
      serviceId: id,
      imageRef: 'nginx:latest',
      outcome: 'skipped',
      decision: 'skipped',
      actor: 'scheduler',
      startedAt: ago(7200),
      finishedAt: ago(7195),
    },
    {
      id: base + '-3',
      targetType: 'service',
      targetId: id,
      serviceId: id,
      imageRef: 'nginx:latest',
      outcome: 'failed',
      decision: 'unknown',
      actor: 'admin',
      startedAt: ago(10800),
      finishedAt: ago(10795),
      failureDetail: 'dial tcp: connect: connection refused',
    },
  ]
  return runs
}

export function listServiceRefreshHistoryData(serviceId: string): RefreshHistoryList {
  const runs = demoRefreshRuns(serviceId)
  return { items: runs, total: runs.length }
}

// data.js timeline lanes → the API's source enum. The prototype splits Runhold's own records
// into "op" (the action) and "audit" (its record); the API models both as the single audit lane.
const TIMELINE_SOURCE: Record<string, ServiceTimelineEntry['source']> = {
  task: 'task',
  event: 'docker',
  op: 'audit',
  audit: 'audit',
  notify: 'notify',
}

export function listServiceTimelineData(id: string): ServiceTimelineList {
  const workload = DL.workloads.find(w => serviceId(w.id) === id)
  const rows = (workload ? DL.timeline[workload.id] : undefined) ?? []
  const items = rows.map((row, idx) => {
    const entry = row as { t: string; kind: string; src: string; text: string }
    return {
      id: `${id}-tl-${idx}`,
      at: relativeToISO(entry.t),
      source: TIMELINE_SOURCE[entry.src] ?? 'docker',
      kind: (entry.kind as ServiceTimelineEntry['kind']) ?? 'info',
      action: entry.text,
    }
  })
  return { items, total: items.length }
}

// data.js carries CPU as a fraction of one core and memory as a display string ("98 MiB"). The
// API speaks percent-of-host and bytes, so the demo converts rather than inventing new numbers —
// the fixtures stay the single source for what the console shows.
const MEM_UNIT_BYTES: Record<string, number> = {
  B: 1,
  KIB: 1024,
  MIB: 1024 ** 2,
  GIB: 1024 ** 3,
  KB: 1000,
  MB: 1000 ** 2,
  GB: 1000 ** 3,
}

function parseDemoMem(mem: string): number | null {
  const match = /^([\d.]+)\s*([A-Za-z]+)$/.exec(mem.trim())
  if (!match) return null
  const unit = MEM_UNIT_BYTES[match[2].toUpperCase()]
  if (!unit) return null
  return Math.round(Number(match[1]) * unit)
}

const CPU_FRACTION_TO_PERCENT = 100
// Demo containers have no limit in the fixtures; a fixed ceiling keeps the "used / limit" tile
// exercised without pretending the fixtures know each workload's real cgroup limit.
const DEMO_MEM_LIMIT_BYTES = 2 * 1024 ** 3

export function getServiceStatsData(id: string): ServiceStats {
  const workload = DL.workloads.find(w => serviceId(w.id) === id)
  const running = workload?.replicas?.[0] ?? 0
  const memoryBytes = workload ? parseDemoMem(workload.mem) : null

  return {
    serviceId: id,
    cpuPercent: workload ? workload.cpu * CPU_FRACTION_TO_PERCENT : null,
    memoryBytes,
    memoryLimitBytes: memoryBytes == null ? null : DEMO_MEM_LIMIT_BYTES * Math.max(running, 1),
    containers: running,
    sampled: memoryBytes == null ? 0 : running,
    sampledAt: new Date().toISOString(),
  }
}

export function getContainerStatsData(id: string): ContainerStats {
  const source = DL.containers.find(c => containerId(c.id) === id)
  const workload = DL.workloads.find(w => w.id === source?.workload)
  const replicas = Math.max(workload?.replicas?.[0] ?? 1, 1)
  const serviceMem = workload ? parseDemoMem(workload.mem) : null
  const sampled = source?.state === 'running' && workload !== undefined

  return {
    containerId: id,
    name: source ? getContainerName(source) : undefined,
    // The fixtures only describe the workload, so a replica gets an even share of it.
    cpuPercent: sampled ? (workload.cpu * CPU_FRACTION_TO_PERCENT) / replicas : null,
    memoryBytes: sampled && serviceMem != null ? Math.round(serviceMem / replicas) : null,
    memoryLimitBytes: sampled && serviceMem != null ? DEMO_MEM_LIMIT_BYTES : null,
    sampledAt: new Date().toISOString(),
    error: sampled ? undefined : 'container is not running',
  }
}

export function listImageRefreshHistoryData(imageRef: string): RefreshHistoryList {
  const runs = demoRefreshRuns(imageRef)
  return { items: runs, total: runs.length }
}

export function listFailedRefreshHistoryData(): RefreshHistoryList {
  return { items: [], total: 0 }
}

// The controller's own health, in demo: healthy, because the fixture controller is not broken and
// the console's three connection states are shown by the states of the data, not by pretending the
// demo backend is failing. Agent counts come from the same fixtures the Nodes page reads, so the
// popover and that page cannot disagree.
export function controllerStatusData(): ControllerStatus {
  const counts = ALL_AGENTS.reduce(
    (acc, agent) => {
      if (agent.status === 'online') acc.online += 1
      else if (agent.status === 'degraded') acc.degraded += 1
      else acc.offline += 1

      return acc
    },
    { online: 0, degraded: 0, offline: 0 },
  )

  // Matched on the job id, not the label: `job` holds display text ("Scan images (monitor-only)").
  const lastScanRun = DL.maintenanceRuns.find(run => run.jobId === 'image-scan')

  return {
    version: 'v0.7.0-demo',
    startedAt: relativeToISO('6h'),
    uptimeSeconds: 6 * 60 * 60,
    db: { ok: true, latencyMs: 0.8 },
    agents: { total: ALL_AGENTS.length, ...counts },
    lastScan: lastScanRun
      ? {
        runId: maintRunId(`${lastScanRun.jobId}:status`),
        // The API vocabulary, through the same mapping the run projection uses: the fixture's own
        // ok/warn/fail is not a word this endpoint ever emits.
        status: mapRunStatus(lastScanRun.outcome),
        finishedAt: relativeToISO('12m'),
      }
      : null,
    auditSinks: [{ type: 'file', target: '/var/log/runhold/audit.jsonl', healthy: true }],
    stream: { heartbeatIntervalSeconds: 15 },
  }
}

export function getServerInfoData(): ServerInfo {
  return {
    authMode: 'api_tokens',
    apiTokens: [
      { name: 'admin-token', role: 'admin' },
      { name: 'ci-viewer', role: 'viewer' },
    ],
    imagePolicyDefault: 'digest-refresh',
    registryHosts: ['registry.example.com', 'ghcr.io'],
  }
}
