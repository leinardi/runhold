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
import { DL, type DLRefreshRun, type DLWorkload } from '../dataset'
import { serviceId, networkId, paginate, parseDemoMem, CPU_FRACTION_TO_PERCENT, DEMO_MEM_LIMIT_BYTES, type Service, type RefreshRun, type RefreshHistoryList, type ServiceTimelineEntry, type ServiceTimelineList, type ServiceStats } from './mappers'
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
  // As the controller serves it: the name kept, the value redacted (redact.InspectEnv).
  return envNames ? envNames.map(name => `${name}=[redacted]`) : []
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

// The daemon stores each attachment by network id; the console turns it back into a name through
// the network list, so a network the fixture lists is targeted by its id, as a real service is.
function mapServiceNetworks(networks?: string[]) {
  if (!networks) return []
  return networks.map(name => ({
    Target: DL.resources.networks.some(n => n.name === name) ? networkId(name) : name,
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
        // A fixture whose logs are unavailable stands for a forwarding driver with its cache disabled.
        LogDriver: w?.logDriver ? { Name: w.logDriver, Options: w.logsAvailable === false ? { 'cache-disabled': 'true' } : {} } : undefined,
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

// The policy decision class each refresh outcome is recorded with.
const REFRESH_DECISION: Record<DLRefreshRun['outcome'], RefreshRun['decision']> = {
  applied: 'applied',
  skipped: 'skipped',
  failed: 'unknown',
  partial: 'unknown',
  timeout: 'unknown',
}

/** A workload's data.js refresh runs as the API returns them, newest first as the fixture lists them. */
export function refreshRunsOf(w: DLWorkload): RefreshRun[] {
  const id = serviceId(w.id)
  return (w.refreshHistory ?? []).map(run => ({
    id: slugToId(`refresh-run:${w.id}:${run.t}`),
    targetType: 'service',
    targetId: id,
    targetName: w.id,
    serviceId: id,
    imageRef: w.image,
    outcome: run.outcome,
    decision: REFRESH_DECISION[run.outcome],
    actor: run.actor,
    startedAt: relativeToISO(run.t),
    oldDigest: run.oldDigest ?? null,
    newDigest: run.newDigest ?? null,
    failureDetail: run.failureDetail ?? null,
  }))
}

export function listServiceRefreshHistoryData(id: string): RefreshHistoryList {
  const w = DL.workloads.find(x => serviceId(x.id) === id)
  const runs = w ? refreshRunsOf(w) : []
  return { items: runs, total: runs.length }
}

// data.js timeline lanes → the API's source enum: the prototype calls the Docker lane "event".
const TIMELINE_SOURCE: Record<string, ServiceTimelineEntry['source']> = {
  task: 'task',
  event: 'docker',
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
    unconfirmed: 0,
    sampledAt: new Date().toISOString(),
  }
}
