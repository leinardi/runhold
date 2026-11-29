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

// URL router for demo mode. Matches method + path, returns response payload.

import { ApiError } from '@/api/errors'
import { dispatchLogChunk, dispatchLogEnd, type LogLine } from '@/api/logEvents'
import * as adapter from './adapter'
import { problemsData } from './problems'
import { DL } from './dataset'

type Handler = (match: RegExpMatchArray, params: URLSearchParams, body?: unknown) => unknown

function notFound(kind: string, id: string): never {
  throw new ApiError(404, 'not_found', `demo: ${kind} '${id}' not found`)
}

function req<T>(val: T | undefined, kind: string, id: string): T {
  if (val === undefined) notFound(kind, id)
  return val
}

const DEMO_STREAM_ID = 'demo-stream'

type LogTargetKind = 'agent' | 'container' | 'service'
type Attribution = Pick<LogLine, 'task' | 'slot' | 'node'>

// Which task wrote each line of a service's stream, drawn from that service's own demo tasks and
// the nodes they run on, as a manager's agent would resolve them. Only a service stream carries
// it; a container's and an agent's own lines are never attributed.
function serviceAttribution(serviceId: string): Attribution[] {
  const tasks = adapter.listTasksData(new URLSearchParams({ serviceId, limit: '1000' })).items
  return tasks.map((task) => ({
    task: task.taskId,
    slot: task.slot ?? undefined,
    node: (task.nodeId && adapter.getNodeData(task.nodeId)?.hostname) || task.nodeId || undefined,
  }))
}

function startLogs(kind: LogTargetKind, targetId: string): { streamId: string } {
  const attribution = kind === 'service' ? serviceAttribution(targetId) : []
  setTimeout(() => {
    const lines: LogLine[] = DL.logLines.map((l, idx) => ({
      line: `${l.t} [${l.lvl.toUpperCase()}] ${l.msg}`,
      ts: l.t,
      stream: 'stdout' as const,
      ...(attribution.length ? attribution[idx % attribution.length] : {}),
    }))
    dispatchLogChunk(DEMO_STREAM_ID, lines)
    setTimeout(() => dispatchLogEnd(DEMO_STREAM_ID), 200)
  }, 150)
  return { streamId: DEMO_STREAM_ID }
}

// Order matters: more specific paths (with segments) must come before catch-alls.
const ROUTES: [string, RegExp, Handler][] = [
  // Identity
  ['GET', /^\/api\/me$/, () => adapter.getMeData()],
  // Agents
  ['GET', /^\/api\/agents$/, () => adapter.listAgentsData()],
  ['GET', /^\/api\/agents\/([^/]+)$/, m => req(adapter.getAgentData(m[1]), 'agent', m[1])],
  ['POST', /^\/api\/agents\/([^/]+)\/logs$/, m => startLogs('agent', m[1])],
  ['POST', /^\/api\/agents\/([^/]+)\/revoke$/, () => null],
  // Nodes
  ['GET', /^\/api\/nodes$/, () => adapter.listNodesData()],
  ['GET', /^\/api\/nodes\/([^/]+)\/inspect$/, m => req(adapter.inspectNodeData(m[1]), 'node', m[1])],
  ['POST', /^\/api\/nodes\/([^/]+)\/prune\/plan$/, m => req(adapter.nodePrunePlanData(m[1]), 'node', m[1])],
  ['GET', /^\/api\/nodes\/([^/]+)$/, m => req(adapter.getNodeData(m[1]), 'node', m[1])],
  // Workloads
  ['GET', /^\/api\/workloads$/, (_, p) => adapter.listWorkloadsData(p)],
  ['POST', /^\/api\/workloads\/([^/]+)\/refresh-digest$/, m => adapter.demoComposeRefreshData(m[1])],
  ['GET', /^\/api\/workloads\/([^/]+)$/, m => req(adapter.getWorkloadData(m[1]), 'workload', m[1])],
  // Services
  ['GET', /^\/api\/services$/, (_, p) => adapter.listServicesData(p)],
  ['GET', /^\/api\/services\/([^/]+)\/inspect$/, m => req(adapter.inspectServiceData(m[1]), 'service', m[1])],
  ['GET', /^\/api\/services\/([^/]+)$/, m => req(adapter.getServiceData(m[1]), 'service', m[1])],
  ['POST', /^\/api\/services\/([^/]+)\/logs$/, m => startLogs('service', m[1])],
  ['POST', /^\/api\/services\/([^/]+)\/restart$/, () => adapter.demoActionData()],
  ['POST', /^\/api\/services\/([^/]+)\/refresh-digest$/, () => adapter.demoActionData()],
  ['POST', /^\/api\/services\/([^/]+)\/check$/, () => adapter.demoActionData()],
  ['GET', /^\/api\/services\/([^/]+)\/refresh-history$/, m => adapter.listServiceRefreshHistoryData(m[1])],
  ['GET', /^\/api\/services\/([^/]+)\/timeline$/, m => adapter.listServiceTimelineData(m[1])],
  ['GET', /^\/api\/services\/([^/]+)\/stats$/, m => adapter.getServiceStatsData(m[1])],
  ['DELETE', /^\/api\/services\/([^/]+)$/, () => adapter.demoActionData()],
  // Tasks
  ['GET', /^\/api\/tasks$/, (_, p) => adapter.listTasksData(p)],
  ['GET', /^\/api\/tasks\/([^/]+)$/, m => req(adapter.getTaskData(m[1]), 'task', m[1])],
  // Containers
  ['GET', /^\/api\/containers$/, (_, p) => adapter.listContainersData(p)],
  ['GET', /^\/api\/containers\/([^/]+)\/inspect$/, m => req(adapter.inspectContainerData(m[1]), 'container', m[1])],
  ['GET', /^\/api\/containers\/([^/]+)\/stats$/, m => adapter.getContainerStatsData(m[1])],
  ['GET', /^\/api\/containers\/([^/]+)\/health$/, m => req(adapter.getContainerHealthData(m[1]), 'container', m[1])],
  ['GET', /^\/api\/containers\/([^/]+)$/, m => req(adapter.getContainerData(m[1]), 'container', m[1])],
  ['POST', /^\/api\/containers\/([^/]+)\/logs$/, m => startLogs('container', m[1])],
  ['POST', /^\/api\/containers\/([^/]+)\/restart$/, () => adapter.demoActionData()],
  ['POST', /^\/api\/containers\/([^/]+)\/stop$/, () => adapter.demoActionData()],
  ['DELETE', /^\/api\/containers\/([^/]+)$/, () => adapter.demoActionData()],
  // Streams
  ['DELETE', /^\/api\/streams\/([^/]+)$/, () => null],
  // Resources
  ['GET', /^\/api\/networks$/, () => adapter.listNetworksData()],
  ['GET', /^\/api\/networks\/([^/]+)$/, m => req(adapter.getNetworkData(m[1]), 'network', m[1])],
  ['GET', /^\/api\/volumes$/, () => adapter.listVolumesData()],
  ['GET', /^\/api\/configs$/, () => adapter.listConfigsData()],
  ['GET', /^\/api\/configs\/([^/]+)$/, m => req(adapter.getConfigData(m[1]), 'config', m[1])],
  ['GET', /^\/api\/secrets$/, () => adapter.listSecretsData()],
  ['GET', /^\/api\/secrets\/([^/]+)$/, m => req(adapter.getSecretData(m[1]), 'secret', m[1])],
  // Server info
  ['GET', /^\/api\/server\/info$/, () => adapter.getServerInfoData()],
  ['GET', /^\/api\/controller\/status$/, () => adapter.controllerStatusData()],
  // Images
  ['GET', /^\/api\/images$/, () => adapter.listImagesData()],
  ['GET', /^\/api\/images\/refresh-history\/failed$/, () => adapter.listFailedRefreshHistoryData()],
  ['GET', /^\/api\/images\/([^/]+)\/refresh-history$/, m => adapter.listImageRefreshHistoryData(m[1])],
  ['POST', /^\/api\/images\/check$/, (_m, _p, body) => (body === undefined ? adapter.demoImageSweepData() : adapter.demoActionData())],
  // Terminal sessions
  ['GET', /^\/api\/terminal\/sessions$/, () => adapter.listTerminalSessionsData()],
  ['DELETE', /^\/api\/terminal\/sessions\/([^/]+)$/, () => null],
  // Problems
  ['GET', /^\/api\/problems$/, () => problemsData()],
  // Audit
  ['GET', /^\/api\/audit$/, (_, p) => adapter.listAuditData(p)],
  ['GET', /^\/api\/audit\/([^/]+)$/, m => req(adapter.getAuditData(m[1]), 'audit', m[1])],
  // Maintenance
  ['GET', /^\/api\/jobs$/, () => adapter.listJobsData()],
  ['POST', /^\/api\/jobs\/([^/]+)\/run$/, (m, _p, body) => {
    const dryRun = (body as { dryRun?: boolean } | undefined)?.dryRun ?? false
    return req(adapter.runJobData(m[1], dryRun), 'job', m[1])
  }],
  ['GET', /^\/api\/maintenance\/runs$/, (_, p) => adapter.listMaintenanceRunsData(p)],
  ['GET', /^\/api\/maintenance\/runs\/([^/]+)$/, m => req(adapter.getMaintenanceRunData(m[1]), 'maintenance run', m[1])],
]

export function dispatch(method: string, pathname: string, params: URLSearchParams, body?: unknown): unknown {
  for (const [m, re, handler] of ROUTES) {
    if (m !== method) continue
    const match = pathname.match(re)
    if (match) return handler(match, params, body)
  }
  console.warn('[demo] no handler for', method, pathname)
  throw new ApiError(404, 'not_found', `demo: no handler for ${method} ${pathname}`)
}
