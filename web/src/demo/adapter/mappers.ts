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

import type { components } from '@/api/types.gen'
import { slugToId } from '../ids'
import { fixtureDateToISO, relativeToISO, DEMO_NOW } from '../time'
import type { DLWorkloadForensics, DLRelease } from '../dataset'
import { DL } from '../dataset'

export type Agent = components['schemas']['Agent']
export type Me = components['schemas']['Me']
export type Node = components['schemas']['Node']
type NodeTelemetry = components['schemas']['NodeTelemetry']
export type Service = components['schemas']['Service']
export type Task = components['schemas']['Task']
export type Container = components['schemas']['Container']
export type Workload = components['schemas']['Workload']
export type WorkloadFacets = components['schemas']['WorkloadFacets']
export type AuditFacets = components['schemas']['AuditFacets']
export type FacetCount = components['schemas']['FacetCount']
export type Network = components['schemas']['Network']
type ResourceConsumer = components['schemas']['ResourceConsumer']
type SafeToRemove = components['schemas']['SafeToRemove']
export type Volume = components['schemas']['Volume']
export type SwarmConfig = components['schemas']['SwarmConfig']
export type SwarmSecret = components['schemas']['SwarmSecret']
export type TerminalSession = components['schemas']['TerminalSession']
export type AuditEvent = components['schemas']['AuditEvent']
export type PaginationMeta = components['schemas']['PaginationMeta']
export type ActionAccepted = components['schemas']['ActionAccepted']
export type Image = components['schemas']['Image']
export type RefreshRun = components['schemas']['RefreshRun']
export type RefreshHistoryList = components['schemas']['RefreshHistoryList']
export type ServiceTimelineEntry = components['schemas']['ServiceTimelineEntry']
export type ServiceTimelineList = components['schemas']['ServiceTimelineList']
export type ServiceStats = components['schemas']['ServiceStats']
export type ContainerStats = components['schemas']['ContainerStats']
export type ServerInfo = components['schemas']['ServerInfo']
export type ControllerStatus = components['schemas']['ControllerStatus']
export type Job = components['schemas']['Job']
export type JobTargetNode = components['schemas']['JobTargetNode']
export type MaintenanceRun = components['schemas']['MaintenanceRun']
export type TargetResult = components['schemas']['TargetResult']
export type RunSummary = components['schemas']['RunSummary']
export type JobRunAccepted = components['schemas']['JobRunAccepted']
export type PrunePolicy = components['schemas']['PrunePolicy']
export type PruneResult = components['schemas']['PruneResult']
export type PruneCategoryResult = components['schemas']['PruneCategoryResult']
export type NodePrunePlan = components['schemas']['NodePrunePlan']

export function nodeId(slug: string) { return slugToId('node:' + slug) }
function agentId(slug: string) { return slugToId('agent:' + slug) }
// A Swarm service is addressed by the ID data.js gives it, as the API addresses it by Docker's; a
// slug data.js gives none still gets a stable id.
const DATA_SERVICE_IDS = new Map(DL.workloads.flatMap(w => (w.serviceId && w.serviceId !== '—' ? [[w.id, w.serviceId]] : [])) as [string, string][])
export function serviceId(slug: string) { return DATA_SERVICE_IDS.get(slug) ?? slugToId('service:' + slug) }
// A container is addressed by the Docker ID the agent reports (internal/inventorystore), which
// data.js carries as fullId; a slug data.js holds no container for still gets a stable id.
const CONTAINER_FULL_IDS = new Map(DL.containers.map(c => [c.id, c.fullId]))
export function containerId(slug: string) { return CONTAINER_FULL_IDS.get(slug) ?? slugToId('container:' + slug) }
function taskId(slot: string) { return slugToId('task:' + slot) }
export function networkId(name: string) { return slugToId('network:' + name) }
function configId(name: string) { return slugToId('config:' + name) }
function secretId(name: string) { return slugToId('secret:' + name) }
export function auditId(index: number) { return slugToId('audit:' + index) }
export function maintRunId(slug: string) { return slugToId('maintrun:' + slug) }

// Pre-build all IDs (populates reverse map in ids.ts so lookups work both ways)
DL.nodes.forEach(n => { nodeId(n.id); agentId(n.id) })
DL.agents.forEach(a => agentId(a.hostname))
DL.workloads.forEach(w => serviceId(w.id))
DL.containers.forEach(c => containerId(c.id))
Object.entries(DL.tasks).forEach(([, tasks]) => tasks.forEach(t => taskId(t.slot)))
DL.resources.networks.forEach(n => networkId(n.name))
DL.resources.configs.forEach(c => configId(c.name))
DL.resources.secrets.forEach(s => secretId(s.name))
DL.activity.forEach((_, i) => auditId(i))

// The design fixture states disk as human strings ("120 GB", "8.2 GB", "—"), because the mock was
// read by a human. The API states it as a percentage and two byte counts, so the demo converts
// rather than inventing a second set of numbers: what the console renders in demo is then the same
// arithmetic it does against a real agent's reading. Decimal units, matching lib/pruneFormat; the
// fixture's memory figures are IEC ("32 GiB"), so those units are understood too.
const SIZE_UNITS: Record<string, number> = {
  B: 1,
  KB: 1e3,
  MB: 1e6,
  GB: 1e9,
  TB: 1e12,
  KiB: 1024,
  MiB: 1024 ** 2,
  GiB: 1024 ** 3,
  TiB: 1024 ** 4,
}

export function parseSize(value: string | undefined): number | null {
  if (!value) return null
  const match = /^([\d.]+)\s*([A-Za-z]+)$/.exec(value.trim())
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

export function toNode(n: (typeof DL.nodes)[number]): Node {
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
    cpuCount: n.cpus,
    memBytes: parseSize(n.memTotal),
    serviceCount: n.services,
    containerCount: n.containers,
    agentId: agentId(n.id),
    agentStatus: n.agent as Node['agentStatus'],
    lastSeenAt: relativeToISO(n.lastSeen),
  }
}

// The fleet list is keyed by enrolled agent, so it includes the agent bound to no node; a bound one
// takes its engine facts from the node it runs on.
export function toAgent(a: (typeof DL.agents)[number]): Agent {
  const node = a.node ? DL.nodes.find(n => n.id === a.node) : undefined
  return {
    agentId: agentId(a.hostname),
    displayName: a.hostname,
    hostname: a.hostname,
    os: 'linux',
    arch: 'amd64',
    engineVersion: node?.engine ?? '',
    swarmRole: (node?.role ?? 'none') as Agent['swarmRole'],
    nodeId: a.node ? nodeId(a.node) : null,
    status: a.status as Agent['status'],
    enrolledAt: `${a.enrolled}T00:00:00Z`,
    lastSeenAt: relativeToISO(a.lastSeen),
    lastError: a.lastError,
    // Revoked is a separate fact from the status above: the fixture's retired host still reports
    // the connection state it had when its session ended.
    revokedAt: a.revoked ? relativeToISO(a.revoked) : null,
    version: a.version,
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

export function getServiceUpdateState(_status: string, update: string): UpdateState {
  // Transient Docker service update states (updating/paused/complete) are not image
  // intelligence states — omit them until a dedicated service-update-status field exists. A
  // current workload stays 'current', as the controller reports a checked, up-to-date image.
  if (!update) return null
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
// whose fixture names no update at all, and one whose transient Docker state getServiceUpdateState
// omits. Only the first is settled on its reference, and only a settled workload is raised.
export function overlayRelease(
  state: UpdateState,
  release: DLRelease | undefined,
  update: string,
): UpdateState {
  if (release?.status !== 'major-available') return state

  const known = state ?? null
  const settled = known === null
    ? update === ''
    : OVERLAY_ELIGIBLE.has(known)

  return settled ? 'major-available' : state
}

type ServiceForensics = Omit<DLWorkloadForensics, 'lastStart' | 'lastEnd'> & { lastStart: string | null; lastEnd: string | null }

export function toService(w: (typeof DL.workloads)[number]): Service & { forensics?: ServiceForensics } {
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
    createdAt: fixtureDateToISO(w.created),
    flags: w.flags as Service['flags'],
    forensics: w.forensics ? {
      ...w.forensics,
      lastStart: formatFixtureDateTime(w.forensics.lastStart),
      lastEnd: formatFixtureDateTime(w.forensics.lastEnd),
    } : undefined,
  }
}

// The fixtures write a missing time as "—", where the API sends null; the console renders null as
// the dash and could not parse the dash itself.
function formatFixtureDateTime(value: string): string | null {
  if (value === '—') return null
  return relativeToISO(value).replace('T', ' ').replace(/\.\d{3}Z$/, ' UTC')
}

function getTaskDesiredState(state: string, desired?: string): string {
  return desired ?? (state === 'failed' ? 'shutdown' : 'running')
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

export function toTask(t: (typeof DL.tasks)[string][number], workloadSlug: string): Task & { imageDigest?: string | null } {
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

// As the agent writes a published port (internal/dockerclient/containers.go): host IP, public
// port, private port and protocol, as text.
function mapContainerPorts(publishedPorts?: { published: number; target: number; proto: string }[]): string[] {
  if (!publishedPorts) return []
  return publishedPorts.map(p => `0.0.0.0:${p.published}->${p.target}/${p.proto}`)
}

// serviceId is the Swarm service a container is a task of. A Compose container has none — it is
// identified by its project and service labels — and giving it one made the projection treat every
// Compose container as a Swarm task instance, so demo mode minted no Compose workload at all.
function getServiceId(c: (typeof DL.containers)[number]): string | null {
  return c.owner === 'Swarm service' ? serviceId(c.workload) : null
}

// Without Docker's leading slash: the agent strips it (internal/dockerclient/containers.go), so the
// API never returns one. Only the inspect document keeps it, as docker inspect does.
export function getContainerName(c: (typeof DL.containers)[number]): string {
  return c.name ?? c.id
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

/** data.js's absolute stamp ("2026-06-01 09:14:00") when it has one, else the fallback. */
function stampOr(stamp: string | undefined, fallback: string): string {
  return stamp && /^\d{4}-\d{2}-\d{2} \d{2}:\d{2}/.test(stamp) ? stamp : fallback
}

/** What a demo container runs when the dataset does not say, as the fake inspect used to report. */
const DEMO_PLATFORM = 'linux/amd64'

// A task container carries its task's current and desired state, as the containers list projects
// them, so a replaced task reads replaced rather than failed.
function containerTaskStates(c: (typeof DL.containers)[number]): Pick<Container, 'taskState' | 'taskDesiredState'> {
  const task = c.taskId ? Object.values(DL.tasks).flat().find(t => t.taskId === c.taskId) : undefined
  if (!task) return { taskState: null, taskDesiredState: null }

  return { taskState: task.state, taskDesiredState: getTaskDesiredState(task.state, task.desired) }
}

export function toContainer(c: (typeof DL.containers)[number]): Container {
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
    // A container that data.js dates is created a few seconds before it starts; one it does not is
    // dated from its uptime alone.
    createdAt: relativeToISO(stampOr(c.created, c.since)),
    // "—" is a start data.js does not know (the agent is offline), not one that happened just now.
    startedAt: c.since === '—' ? null : relativeToISO(stampOr(c.started, c.since)),
    collectedAt: DEMO_NOW,
    // The container's own exit code and OOM flag, as the agent's inspect reports them. data.js
    // records no engine error per container, so it stays unknown rather than being read out of
    // prose.
    exitCode: c.exitCode ?? null,
    oomKilled: c.oomKilled ?? null,
    error: null,
    ...containerTaskStates(c),
    // The inventory row carries these, as the real API does: a container inspect has neither. The
    // running digest is the one the first repo digest names, as the agent reports it.
    imageDigest: c.repoDigests?.[0]?.split('@')[1] ?? null,
    repoDigests: c.repoDigests?.length ? c.repoDigests : null,
    platform: c.platform ?? DEMO_PLATFORM,
  }
}

/**
 * data.js derives every resource's consumers from the workloads that declare it (consumersOf), and
 * its "used by" count and safety from those, with null for a count the evidence cannot establish.
 * The API's two answers are independent: `safeToRemove` is about whether anything is using the
 * resource, `removalEligible` about whether Runhold supports removing that kind at all — which for
 * every kind the demo lists it does, so data.js's `removable` (in use, system or protected) is not
 * read here.
 */
type ConsumerKind = 'network' | 'volume' | 'config' | 'secret' | 'image'

export function demoConsumers(kind: ConsumerKind, resource: string): ResourceConsumer[] {
  return DL.consumersOf(kind, resource).map(({ w }) => {
    if (w.type === 'Swarm') return { type: 'service' as const, id: serviceId(w.id), name: w.id }
    const backing = DL.containers.find((c) => c.workload === w.id)
    return { type: 'container' as const, id: containerId(backing?.id ?? w.id), name: w.id }
  })
}

function demoSafety(usedBy: number | null): SafeToRemove {
  if (usedBy == null) return 'unknown'
  return usedBy > 0 ? 'in-use' : 'safe'
}

export function toNetwork(n: (typeof DL.resources.networks)[number]): Network {
  return {
    networkId: networkId(n.name),
    name: n.name,
    driver: n.driver,
    scope: n.scope as Network['scope'],
    attachable: n.attachable,
    internal: n.internal,
    labels: {},
    usedBy: demoConsumers('network', n.name),
    safeToRemove: demoSafety(n.usedBy),
    removalEligible: true,
  }
}

export function toVolume(v: (typeof DL.resources.volumes)[number]): Volume {
  return {
    volumeName: v.name,
    agentId: agentId(DL.nodes[0].id),
    driver: v.driver,
    scope: 'local',
    labels: {},
    mountPoint: v.mountpoint,
    usedBy: demoConsumers('volume', v.name),
    safeToRemove: demoSafety(v.usedBy),
    removalEligible: true,
    lastSeenUsedAt: relativeToISO(v.lastUsed),
    protected: v.protected,
    reclaimCandidate: v.reclaim,
  }
}

// The prototype writes labels as "key=value" strings; the API answers with a map.
function labelMap(list: readonly string[] | undefined): Record<string, string> {
  const labels: Record<string, string> = {}
  for (const label of list ?? []) {
    const eq = label.indexOf('=')
    if (eq >= 0) labels[label.slice(0, eq)] = label.slice(eq + 1)
    else labels[label] = ''
  }
  return labels
}

export function toConfig(c: (typeof DL.resources.configs)[number]): SwarmConfig {
  const labels = labelMap(c.labels)
  return {
    configId: configId(c.name),
    name: c.name,
    labels,
    createdAt: fixtureDateToISO(c.created),
    updatedAt: fixtureDateToISO(c.created),
    usedBy: demoConsumers('config', c.name),
    safeToRemove: demoSafety(c.usedBy),
    removalEligible: true,
  }
}

export function toSecret(s: (typeof DL.resources.secrets)[number]): SwarmSecret {
  return {
    secretId: secretId(s.name),
    name: s.name,
    labels: labelMap(s.labels),
    createdAt: fixtureDateToISO(s.created),
    updatedAt: fixtureDateToISO(s.created),
    usedBy: demoConsumers('secret', s.name),
    safeToRemove: demoSafety(s.usedBy),
    removalEligible: true,
  }
}

export function paginate<T>(items: T[], params: URLSearchParams): { items: T[]; total: number } {
  const limit = params.has('limit') ? Math.max(1, parseInt(params.get('limit')!, 10)) : 200
  const offset = params.has('offset') ? Math.max(0, parseInt(params.get('offset')!, 10)) : 0
  return { items: items.slice(offset, offset + limit), total: items.length }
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

export function parseDemoMem(mem: string): number | null {
  const match = /^([\d.]+)\s*([A-Za-z]+)$/.exec(mem.trim())
  if (!match) return null
  const unit = MEM_UNIT_BYTES[match[2].toUpperCase()]
  if (!unit) return null
  return Math.round(Number(match[1]) * unit)
}

export const CPU_FRACTION_TO_PERCENT = 100
// Demo containers have no limit in the fixtures; a fixed ceiling keeps the "used / limit" tile
// exercised without pretending the fixtures know each workload's real cgroup limit.
export const DEMO_MEM_LIMIT_BYTES = 2 * 1024 ** 3

// countFacet tallies one filter-bar facet the way the server does: sorted by value, empty values skipped.
export function countFacet<T>(rows: readonly T[], get: (row: T) => string | null | undefined): FacetCount[] {
  const counts = new Map<string, number>()
  for (const row of rows) {
    const value = get(row)
    if (value) counts.set(value, (counts.get(value) ?? 0) + 1)
  }
  return [...counts.entries()]
    .sort(([a], [b]) => (a < b ? -1 : a > b ? 1 : 0))
    .map(([value, count]) => ({ value, count }))
}
