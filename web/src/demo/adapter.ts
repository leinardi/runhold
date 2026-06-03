// Maps the data.js prototype dataset to the real OpenAPI schema types.
// One-way only: prototype shape → API shape. Called from handlers.ts.

import type { components } from '@/api/types.gen'
import { slugToId } from './ids'
import { relativeToISO, DEMO_NOW } from './time'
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
    agentStatus: n.agent === 'online' ? 'online' : 'offline',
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
    status: n.agent === 'online' ? 'online' : 'offline',
    enrolledAt: relativeToISO('90d'),
    lastSeenAt: relativeToISO(n.lastSeen),
    lastError: n.agent === 'offline' ? 'agent unreachable' : null,
  }
}

function toService(w: (typeof DL.workloads)[number]): Service {
  return {
    serviceId: serviceId(w.id),
    name: w.id,
    imageRef: w.image,
    imageDigest: w.running !== '—' ? w.running : null,
    mode: 'replicated',
    replicasDesired: w.replicas[1],
    replicasRunning: w.replicas[0],
    updateState: w.status === 'running' ? null : w.status,
    stackName: w.compose ?? null,
    labels: {},
    collectedAt: DEMO_NOW,
  }
}

function toTask(t: (typeof DL.tasks)[string][number], workloadSlug: string): Task {
  const svcId = serviceId(workloadSlug)
  const slotNum = parseInt(t.slot.match(/\.(\d+)$/)?.[1] ?? '1', 10)
  const w = DL.workloads.find(x => x.id === workloadSlug)
  return {
    taskId: taskId(t.slot),
    serviceId: svcId,
    slot: slotNum,
    nodeId: nodeId(t.node),
    desiredState: t.state === 'failed' ? 'shutdown' : 'running',
    currentState: t.state,
    error: t.err ?? null,
    exitCode: t.state === 'failed' ? 1 : null,
    image: w?.image ?? '',
    containerId: null,
    createdAt: relativeToISO(t.since),
    startedAt: relativeToISO(t.since),
    finishedAt: t.state === 'failed' ? relativeToISO('2m') : null,
  }
}

function toContainer(c: (typeof DL.containers)[number]): Container {
  const w = DL.workloads.find(x => x.id === c.workload)
  const svcId = (c.owner === 'Swarm service' || c.owner === 'Compose service')
    ? serviceId(c.workload)
    : null
  return {
    containerId: containerId(c.id),
    name: '/' + c.id,
    agentId: agentId(c.node),
    nodeId: nodeId(c.node),
    imageRef: c.image,
    imageId: null,
    status: c.state === 'failed' ? 'exited' : c.state,
    healthStatus: null,
    restartCount: 0,
    taskId: null,
    serviceId: svcId,
    composeProject: c.owner === 'Compose service' ? (w?.compose ?? c.workload) : null,
    composeService: c.owner === 'Compose service' ? c.workload : null,
    labels: {},
    ports: [],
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

function resolveAuditTargetType(action: string): AuditEvent['targetType'] {
  if (action.startsWith('node_')) return 'node'
  if (action.startsWith('container_')) return 'container'
  return 'service'
}

function resolveAuditTargetId(action: string, target: string): string {
  const type = resolveAuditTargetType(action)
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
    targetType: resolveAuditTargetType(a.action),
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

export function inspectServiceData(id: string): Record<string, unknown> | undefined {
  const s = SERVICE_BY_ID.get(id)
  if (!s) return undefined
  const w = DL.workloads.find(x => serviceId(x.id) === id)
  return {
    ID: s.serviceId,
    Spec: {
      Name: s.name,
      TaskTemplate: {
        ContainerSpec: { Image: s.imageRef },
        RestartPolicy: { Condition: 'on-failure' },
      },
      Mode: { Replicated: { Replicas: s.replicasDesired } },
    },
    UpdateStatus: { State: w?.status ?? 'running' },
  }
}

export function listTasksData(params: URLSearchParams): { items: Task[]; total: number } {
  const svcId = params.get('serviceId')
  const nId = params.get('nodeId')
  let base = ALL_TASKS
  if (svcId) base = base.filter(t => t.serviceId === svcId)
  if (nId) base = base.filter(t => t.nodeId === nId)
  return paginate(base, params)
}

export function getTaskData(id: string): Task | undefined {
  return TASK_BY_ID.get(id)
}

export function listContainersData(params: URLSearchParams): { items: Container[]; total: number } {
  const svcId = params.get('serviceId')
  const nId = params.get('nodeId')
  const aId = params.get('agentId')
  let base = ALL_CONTAINERS
  if (svcId) base = base.filter(c => c.serviceId === svcId)
  if (nId) base = base.filter(c => c.nodeId === nId)
  if (aId) base = base.filter(c => c.agentId === aId)
  return paginate(base, params)
}

export function getContainerData(id: string): Container | undefined {
  return CONTAINER_BY_ID.get(id)
}

export function inspectContainerData(id: string): Record<string, unknown> | undefined {
  const c = CONTAINER_BY_ID.get(id)
  if (!c) return undefined
  const src = DL.containers.find(x => containerId(x.id) === id)
  return {
    Id: c.containerId,
    Name: c.name,
    State: {
      Status: c.status,
      Running: c.status === 'running',
      Pid: c.status === 'running' ? 12345 : 0,
      ExitCode: c.status === 'exited' ? 1 : 0,
      Error: src?.err ?? '',
    },
    Config: { Image: c.imageRef },
    HostConfig: { RestartPolicy: { Name: 'unless-stopped' } },
    NetworkSettings: { Networks: {} },
  }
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
  const targetId = params.get('targetId')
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
