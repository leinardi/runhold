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
import { serviceId, paginate, parseDemoMem, CPU_FRACTION_TO_PERCENT, DEMO_MEM_LIMIT_BYTES, type Service, type RefreshRun, type RefreshHistoryList, type ServiceTimelineEntry, type ServiceTimelineList, type ServiceStats } from './mappers'
import { ALL_SERVICES, SERVICE_BY_ID } from './indexes'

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

export function demoRefreshRuns(id: string): RefreshRun[] {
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
  const items = rows.map((entry, idx): ServiceTimelineEntry => {
    // An audit-lane fixture carries the same structured fields the real endpoint returns, so demo
    // mode renders the phrase through the app's own formatter. Every other lane has only its
    // sentence, which is the action token the kit shows.
    const source = TIMELINE_SOURCE[entry.src] ?? 'docker'

    return {
      id: `${id}-tl-${idx}`,
      at: relativeToISO(entry.t),
      source,
      kind: (entry.kind as ServiceTimelineEntry['kind']) ?? 'info',
      action: entry.action ?? entry.text,
      ...(entry.summary ? { summary: entry.summary } : {}),
      ...(entry.node ? { node: entry.node } : {}),
      ...(entry.result ? { result: entry.result as ServiceTimelineEntry['result'] } : {}),
      ...(entry.outcome ? { outcome: entry.outcome as ServiceTimelineEntry['outcome'] } : {}),
    }
  })
  return { items, total: items.length }
}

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
