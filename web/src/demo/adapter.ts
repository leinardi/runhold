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
import type { DLWorkloadForensics, DLImageEntry } from './dataset'
import { DL } from './dataset'

type Agent = components['schemas']['Agent']
type Node = components['schemas']['Node']
type Service = components['schemas']['Service']
type Task = components['schemas']['Task']
type Container = components['schemas']['Container']
type Network = components['schemas']['Network']
type Volume = components['schemas']['Volume']
type SwarmConfig = components['schemas']['SwarmConfig']
type SwarmSecret = components['schemas']['SwarmSecret']
type AuditEvent = components['schemas']['AuditEvent']
type PaginationMeta = components['schemas']['PaginationMeta']
type ActionAccepted = components['schemas']['ActionAccepted']
type Image = components['schemas']['Image']
type RefreshRun = components['schemas']['RefreshRun']
type RefreshHistoryList = components['schemas']['RefreshHistoryList']
type ServerInfo = components['schemas']['ServerInfo']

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

function toNode(n: (typeof DL.nodes)[number]): Node {
  return {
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
  'current', 'update-available', 'pinned', 'semver-pinned', 'monitor', 'auth-failed',
])

function getServiceUpdateState(_status: string, update: string): UpdateState {
  // Transient Docker service update states (updating/paused/complete) are not image
  // intelligence states — omit them until a dedicated service-update-status field exists.
  if (!update || update === 'current') return null
  return validUpdateStates.has(update) ? (update as NonNullable<UpdateState>) : null
}

function toService(w: (typeof DL.workloads)[number]): Service & { flags?: string[]; forensics?: DLWorkloadForensics } {
  return {
    serviceId: serviceId(w.id),
    name: w.id,
    imageRef: w.image,
    imageDigest: w.running !== '—' ? w.running : null,
    mode: getServiceMode(w.mode),
    replicasDesired: w.replicas[1],
    replicasRunning: w.replicas[0],
    updateState: getServiceUpdateState(w.status, w.update),
    stackName: w.stack ?? w.compose ?? null,
    labels: w.labels ?? {},
    collectedAt: DEMO_NOW,
    flags: w.flags,
    forensics: w.forensics,
  }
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

function getServiceId(c: (typeof DL.containers)[number]): string | null {
  return (c.owner === 'Swarm service' || c.owner === 'Compose service')
    ? serviceId(c.workload)
    : null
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

function toNetwork(n: (typeof DL.resources.networks)[number]): Network {
  return {
    networkId: networkId(n.name),
    name: n.name,
    driver: n.driver,
    scope: n.scope as Network['scope'],
    internal: n.internal,
    labels: {},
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
  }
}

function toSecret(s: (typeof DL.resources.secrets)[number]): SwarmSecret {
  return {
    secretId: secretId(s.name),
    name: s.name,
    labels: {},
    createdAt: relativeToISO(s.created),
    updatedAt: relativeToISO(s.created),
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

// ─── Pre-computed collections ──────────────────────────────────────────────

const NODE_SLUGS = new Set(DL.nodes.map(n => n.id))

const ALL_AGENTS: Agent[] = DL.nodes.map(toAgent)
const ALL_NODES: Node[] = DL.nodes.map(toNode)
const ALL_SERVICES: Service[] = DL.workloads.map(toService)

const ALL_TASKS: Task[] = Object.entries(DL.tasks).flatMap(([wid, tasks]) =>
  tasks.map(t => toTask(t, wid)),
)

const ALL_CONTAINERS: Container[] = DL.containers.map(toContainer)
const ALL_NETWORKS: Network[] = DL.resources.networks.map(toNetwork)
const ALL_VOLUMES: Volume[] = DL.resources.volumes.map(toVolume)
const ALL_CONFIGS: SwarmConfig[] = DL.resources.configs.map(toConfig)
const ALL_SECRETS: SwarmSecret[] = DL.resources.secrets.map(toSecret)
const ALL_AUDIT: AuditEvent[] = DL.activity.map((a, i) => toAudit(a, i))

// ID-keyed maps for single-item lookups
const AGENT_BY_ID = new Map(ALL_AGENTS.map(a => [a.agentId, a]))
const NODE_BY_ID = new Map(ALL_NODES.map(n => [n.nodeId, n]))
const SERVICE_BY_ID = new Map(ALL_SERVICES.map(s => [s.serviceId, s]))
const TASK_BY_ID = new Map(ALL_TASKS.map(t => [t.taskId, t]))
const CONTAINER_BY_ID = new Map(ALL_CONTAINERS.map(c => [c.containerId, c]))
const NETWORK_BY_ID = new Map(ALL_NETWORKS.map(n => [n.networkId, n]))
const CONFIG_BY_ID = new Map(ALL_CONFIGS.map(c => [c.configId, c]))
const SECRET_BY_ID = new Map(ALL_SECRETS.map(s => [s.secretId, s]))
const AUDIT_BY_ID = new Map(ALL_AUDIT.map(e => [e.operationId, e]))

// ─── Public query functions ────────────────────────────────────────────────

function paginate<T>(items: T[], params: URLSearchParams): { items: T[]; total: number } {
  const limit = params.has('limit') ? Math.max(1, parseInt(params.get('limit')!, 10)) : 200
  const offset = params.has('offset') ? Math.max(0, parseInt(params.get('offset')!, 10)) : 0
  return { items: items.slice(offset, offset + limit), total: items.length }
}

export function listAgentsData(): Agent[] {
  return ALL_AGENTS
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
  let base = ALL_CONTAINERS
  if (svcId) base = base.filter(c => c.serviceId === svcId)
  if (nId) base = base.filter(c => c.nodeId === nId)
  if (aId) base = base.filter(c => c.agentId === aId)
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
    pinned: 'pinned',
    monitor: 'monitor',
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
    updateState: updateMap[entry.update ?? ''] ?? null,
    policySource: entry.policy ? 'label' : 'default',
    failureClass: null,
    failureDetail: null,
    lastCheckAt: DEMO_NOW,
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
  const limit = params.has('limit') ? Math.max(1, parseInt(params.get('limit')!, 10)) : 100
  const offset = params.has('offset') ? Math.max(0, parseInt(params.get('offset')!, 10)) : 0

  let base = ALL_AUDIT
  if (targetId) base = base.filter(e => e.targetId === targetId)
  if (actor) base = base.filter(e => e.actor === actor)

  return {
    events: base.slice(offset, offset + limit),
    meta: { total: base.length, limit, offset },
  }
}

export function getAuditData(id: string): AuditEvent | undefined {
  return AUDIT_BY_ID.get(id)
}

export function demoActionData(): ActionAccepted {
  return {
    operationId: slugToId('op:' + Date.now()),
    status: 'accepted',
    message: 'Demo mode — no action taken',
  }
}

function demoRefreshRuns(id: string): RefreshRun[] {
  const base = slugToId('run:' + id)
  const now = new Date()
  const ago = (secs: number) => new Date(now.getTime() - secs * 1000).toISOString()
  const runs: RefreshRun[] = [
    {
      id: base + '-1',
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

export function listImageRefreshHistoryData(imageRef: string): RefreshHistoryList {
  const runs = demoRefreshRuns(imageRef)
  return { items: runs, total: runs.length }
}

export function listFailedRefreshHistoryData(): RefreshHistoryList {
  const items: RefreshRun[] = [
    {
      id: 'failed-run-1',
      serviceId: 'svc-demo-1',
      imageRef: 'registry.example.com/app:stable',
      outcome: 'failed',
      decision: 'unknown',
      actor: 'scheduler',
      startedAt: relativeToISO('30m'),
      finishedAt: relativeToISO('29m'),
      failureDetail: 'connection refused: registry.example.com:443',
      failureClass: 'registry-error',
    },
  ]
  return { items, total: items.length }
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
