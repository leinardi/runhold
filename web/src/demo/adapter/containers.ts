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

import { DL } from '../dataset'
import { containerId, getContainerName, paginate, parseDemoMem, CPU_FRACTION_TO_PERCENT, DEMO_MEM_LIMIT_BYTES, type Container, type ContainerStats } from './mappers'
import type { components } from '@/api/types.gen'
import { ALL_CONTAINERS, CONTAINER_BY_ID } from './indexes'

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

function parseNanoCpus(cpuLimit?: string): number {
  const cpuNum = cpuLimit ? parseFloat(cpuLimit) : 0
  return isNaN(cpuNum) ? 0 : Math.round(cpuNum * 1e9)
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
      ExitCode: 0,
      Error: '',
    }
  }

  // The dataset's own code; Docker reports 0 for a container that has not exited, and inventing a
  // failure for one whose code data.js does not record would contradict the list's unknown.
  const exitCode = src.exitCode ?? 0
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
    // As the controller serves it: the name kept, the value redacted (redact.InspectEnv).
    Env: src?.envNames ? src.envNames.map(name => `${name}=[redacted]`) : [],
    Entrypoint: src?.entrypoint ?? null,
    Cmd: src?.command ?? null,
    WorkingDir: src?.workdir ?? '/',
    // As the daemon stores EXPOSE: each "port/proto" a key to an empty object.
    ExposedPorts: Object.fromEntries((src?.exposedPorts ?? []).map(port => [port, {}])),
  }
}

function buildContainerInspectHostConfig(
  logs: { logDriver?: string | undefined; logsAvailable?: boolean | undefined } | undefined,
  nanoCpus: number,
  memory: { limit: number; reservation: number },
  PortBindings: Record<string, unknown>,
) {
  return {
    RestartPolicy: { Name: 'unless-stopped' },
    // A fixture whose logs are unavailable stands for a forwarding driver with its cache disabled.
    LogConfig: { Type: logs?.logDriver ?? 'json-file', Config: logs?.logsAvailable === false ? { 'cache-disabled': 'true' } : {} },
    // --cpus, the common form, as the daemon stores it: NanoCpus, with the quota left at zero.
    NanoCpus: nanoCpus,
    CpuQuota: 0,
    CpuPeriod: 0,
    Memory: memory.limit,
    MemoryReservation: memory.reservation,
    PortBindings,
  }
}

export function inspectContainerData(id: string): Record<string, unknown> | undefined {
  const c = CONTAINER_BY_ID.get(id)
  if (!c) return undefined
  const src = DL.containers.find(x => containerId(x.id) === id)

  const nanoCpus = parseNanoCpus(src?.cpuLimit)
  const memory = { limit: parseMemLimit(src?.memLimit), reservation: parseMemLimit(src?.memReservation) }
  const PortBindings = buildPortBindings(src?.publishedPorts)

  return {
    Id: c.containerId,
    Name: '/' + (src?.name ?? c.containerId),
    State: buildContainerInspectState(c.status, src),
    Config: buildContainerInspectConfig(c.imageRef, src),
    HostConfig: buildContainerInspectHostConfig(src, nanoCpus, memory, PortBindings),
    Mounts: mapContainerMounts(src?.mounts),
    NetworkSettings: {
      Networks: mapContainerNetworks(src?.networks),
    },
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

// The fixtures carry a health status only, so the probes are made up from it: a healthy container's
// last probes passed, an unhealthy one's failed, and a starting one has not run any yet.
const DEMO_PROBE_COUNT = 3
const DEMO_PROBE_INTERVAL_MS = 30_000

export function getContainerHealthData(id: string): components['schemas']['ContainerHealth'] | undefined {
  const c = CONTAINER_BY_ID.get(id)
  if (!c) return undefined
  const status = c.healthStatus ?? null
  if (status !== 'healthy' && status !== 'unhealthy') return { status, failingStreak: status ? 0 : null, probes: [] }
  const failing = status === 'unhealthy'
  const now = Date.now()
  const probes = Array.from({ length: DEMO_PROBE_COUNT }, (_, index) => {
    const end = new Date(now - (DEMO_PROBE_COUNT - 1 - index) * DEMO_PROBE_INTERVAL_MS)
    return {
      start: new Date(end.getTime() - 40).toISOString(),
      end: end.toISOString(),
      exitCode: failing ? 1 : 0,
      output: failing ? 'curl: (7) Failed to connect to localhost port 8080: Connection refused\n' : 'ok\n',
      truncated: false,
    }
  })
  return { status, failingStreak: failing ? DEMO_PROBE_COUNT : 0, probes }
}
