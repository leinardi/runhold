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

/**
 * The demo's stand-in for internal/problems: the same projection, over the fixture dataset.
 *
 * It exists because the console no longer decides what a problem is — the controller does, and the
 * demo has no controller. Every rule here mirrors one in internal/problems/problems.go, so what the
 * demo shows is what a real deployment in the fixture's state would show, rather than a second
 * opinion the production API could never return.
 */

import type { components } from '@/api/types.gen'
import {
  listAgentsData,
  listContainersData,
  listFailedRefreshHistoryData,
  listImagesData,
  listJobsData,
  listNodesData,
  listServicesData,
} from './adapter'

type Problem = components['schemas']['Problem']
type ProblemKind = Problem['kind']
type Service = components['schemas']['Service']
type Container = components['schemas']['Container']
type Node = components['schemas']['Node']
type Agent = components['schemas']['Agent']
type Image = components['schemas']['Image']
type Job = components['schemas']['Job']

// The controller's own defaults (config.yaml telemetry.disk). The demo compares against the same
// numbers because a demo that flagged pressure at a different level would be teaching the wrong
// threshold.
const DISK_WARN_PERCENT = 85
const DISK_CRITICAL_PERCENT = 95

// internal/problems/agent.go's degraded detail: a fixed base, then the recorded Docker error with URL
// userinfo redacted, line breaks collapsed and the whole line capped at 160 runes.
const DEGRADED_DETAIL_BASE = 'docker daemon unreachable'
const MAX_DETAIL_RUNES = 160

// kindRank orders kinds within a severity band, mirroring internal/problems.
const KIND_RANK: Record<ProblemKind, number> = {
  replica_deficit: 0,
  rollback_active: 1,
  task_failed: 2,
  container_unhealthy: 3,
  container_restarting: 4,
  node_disk_pressure: 5,
  agent_offline: 6,
  agent_degraded: 7,
  image_refresh_failed: 8,
  registry_auth_failed: 9,
  registry_check_failed: 10,
  prune_failed: 11,
}

function problemId(kind: ProblemKind, targetType: Problem['targetType'], targetId: string): string {
  return `${kind}:${targetType}:${targetId}`
}

function isJobMode(mode: Service['mode']): boolean {
  return mode === 'replicated-job' || mode === 'global-job'
}

// fallow-ignore-next-line complexity
function serviceProblem(svc: Service): Problem | undefined {
  const desired = svc.replicasDesired ?? 0
  const running = svc.replicasRunning ?? 0
  const deficit = !isJobMode(svc.mode) && desired > 0 && running < desired
  const phase = svc.forensics?.rollbackPhase
  const failure = svc.forensics?.failures?.[0]?.reason

  // The three are mutually exclusive per service, as in the projection: a service mid-rollback is
  // short of replicas *because* it is rolling back, and the rollback is what says what is going on.
  if (phase === 'started' || phase === 'paused') {
    return {
      id: problemId('rollback_active', 'service', svc.serviceId),
      kind: 'rollback_active',
      severity: 'danger',
      title: svc.name,
      detail: deficit ? `rollback ${phase} · ${running}/${desired} replicas running` : `rollback ${phase}`,
      targetType: 'service',
      targetId: svc.serviceId,
    }
  }

  if (deficit) {
    return {
      id: problemId('replica_deficit', 'service', svc.serviceId),
      kind: 'replica_deficit',
      severity: 'danger',
      title: svc.name,
      detail: `${running}/${desired} replicas running${failure ? ` · ${failure}` : ''}`,
      targetType: 'service',
      targetId: svc.serviceId,
    }
  }

  if (failure) {
    return {
      id: problemId('task_failed', 'service', svc.serviceId),
      kind: 'task_failed',
      severity: 'danger',
      title: svc.name,
      detail: `tasks failing · ${failure}`,
      targetType: 'service',
      targetId: svc.serviceId,
    }
  }

  return undefined
}

// A container is read only while the engine is running it, and only while its own node's agent is
// still reporting: a stopped container keeps its last health verdict, and the row of an offline or
// degraded agent is frozen at whatever it last said.
// fallow-ignore-next-line complexity
function containerProblem(cont: Container, unreportingAgents: Set<string>): Problem | undefined {
  if (cont.agentId && unreportingAgents.has(cont.agentId)) return undefined
  if (cont.status !== 'running' && cont.status !== 'restarting') return undefined

  const restarting = cont.status === 'restarting'

  if (cont.healthStatus === 'unhealthy') {
    return {
      id: problemId('container_unhealthy', 'container', cont.containerId),
      kind: 'container_unhealthy',
      severity: 'danger',
      title: cont.name,
      detail: restarting ? 'container unhealthy · restarting' : 'container unhealthy',
      targetType: 'container',
      targetId: cont.containerId,
      ...(cont.nodeId ? { nodeId: cont.nodeId } : {}),
    }
  }

  if (restarting) {
    return {
      id: problemId('container_restarting', 'container', cont.containerId),
      kind: 'container_restarting',
      severity: 'warn',
      title: cont.name,
      detail: 'container restarting',
      targetType: 'container',
      targetId: cont.containerId,
      ...(cont.nodeId ? { nodeId: cont.nodeId } : {}),
    }
  }

  return undefined
}

function isUnreporting(status: Agent['status'] | null | undefined): boolean {
  return status === 'offline' || status === 'degraded'
}

function degradedDetail(lastError: string | null | undefined): string {
  if (!lastError?.trim()) return DEGRADED_DETAIL_BASE

  const prefix = `${DEGRADED_DETAIL_BASE}: `
  const clean = lastError.replace(/:\/\/[^\s"']*@/g, '://***@').replace(/[\r\n\t]+/g, ' ').trim()
  const runes = Array.from(clean)
  const limit = MAX_DETAIL_RUNES - Array.from(prefix).length

  return prefix + (runes.length <= limit ? clean : `${runes.slice(0, limit).join('')}…`)
}

// Offline and degraded are separate kinds, as in the projection. A degraded agent is still
// heartbeating and nothing dates when it became degraded, so its row carries no since.
function agentProblem(agent: Agent): Problem | undefined {
  // A revoked agent is offline by construction — revoking ends its session — but that is an
  // operator's decision, not a fault, and no action would clear the row. The controller projection
  // this mirrors excludes them for the same reason.
  if (agent.revokedAt) return undefined

  if (!isUnreporting(agent.status)) return undefined

  const offline = agent.status === 'offline'
  const kind: ProblemKind = offline ? 'agent_offline' : 'agent_degraded'

  return {
    id: problemId(kind, 'agent', agent.agentId),
    kind,
    severity: 'warn',
    title: agent.displayName || agent.hostname,
    detail: offline ? 'agent offline' : degradedDetail(agent.lastError),
    targetType: 'agent',
    targetId: agent.agentId,
    ...(agent.nodeId ? { nodeId: agent.nodeId } : {}),
    ...(offline && agent.lastSeenAt ? { since: agent.lastSeenAt } : {}),
  }
}

function agentProblems(): Problem[] {
  return listAgentsData().map(agentProblem).filter((problem) => problem !== undefined)
}

function diskProblem(node: Node): Problem | undefined {
  const percent = node.telemetry?.diskUsedPercent
  if (isUnreporting(node.agentStatus) || typeof percent !== 'number' || percent < DISK_WARN_PERCENT) {
    return undefined
  }

  return {
    id: problemId('node_disk_pressure', 'node', node.nodeId),
    kind: 'node_disk_pressure',
    severity: percent >= DISK_CRITICAL_PERCENT ? 'danger' : 'warn',
    title: node.hostname,
    detail: `disk ${Math.round(percent)}% used`,
    targetType: 'node',
    targetId: node.nodeId,
    nodeId: node.nodeId,
    ...(node.telemetry?.collectedAt ? { since: node.telemetry.collectedAt } : {}),
  }
}

// fallow-ignore-next-line complexity
function pruneProblem(job: Job): Problem | undefined {
  const run = job.lastRun
  if (job.type !== 'prune' || !run || (run.status !== 'failed' && run.status !== 'partial')) {
    return undefined
  }

  const failed = run.summary?.failed

  return {
    id: problemId('prune_failed', 'job', job.name),
    kind: 'prune_failed',
    severity: run.status === 'failed' ? 'danger' : 'warn',
    title: job.name,
    detail: failed
      ? `prune ${run.status} · ${failed} target${failed === 1 ? '' : 's'} failed`
      : `prune ${run.status}`,
    targetType: 'job',
    targetId: job.name,
    ...(run.startedAt ? { since: run.startedAt } : {}),
  }
}

// Mirrors imagecheck.FailureStateOK: only a class the registry check itself assigns maps to an
// update state, so a refresh that failed for its own reason accounts for nothing.
function failureClassState(failureClass: string | null | undefined): string | undefined {
  switch (failureClass) {
    case 'auth': return 'auth-failed'
    case 'forbidden': return 'forbidden'
    case 'no_credential': return 'no-credential'
    case 'manifest_mismatch': return 'manifest-mismatch'
    case 'not_found':
    case 'rate_limited':
    case 'tls':
    case 'transport':
      return 'registry-error'
    default:
      return undefined
  }
}

function refreshDetail(outcome: string, failureDetail: string | null | undefined): string {
  if (outcome === 'timeout') return 'refresh outcome unknown — it may or may not have taken effect'
  if (outcome === 'partial' && failureDetail) return `refresh partially applied · ${failureDetail}`
  if (failureDetail) return failureDetail
  if (outcome === 'partial') return 'refresh partially applied — some instances refreshed and some did not'

  return 'digest refresh failed'
}

// Returns the refresh-failure rows and, per image reference, the update states those failures
// already account for — the same suppression the projection applies so one incident seen from two
// sides is not reported twice.
function refreshProblems(): { problems: Problem[]; accounted: Map<string, Set<string>> } {
  const seen = new Set<string>()
  const accounted = new Map<string, Set<string>>()
  const problems: Problem[] = []

  for (const run of listFailedRefreshHistoryData().items) {
    if (seen.has(run.targetId)) continue
    seen.add(run.targetId)

    const state = failureClassState(run.failureClass)
    if (state) {
      const states = accounted.get(run.imageRef) ?? new Set<string>()
      states.add(state)
      accounted.set(run.imageRef, states)
    }

    const targetType: Problem['targetType'] = run.targetType === 'compose_service' ? 'compose_service' : 'service'

    problems.push({
      id: problemId('image_refresh_failed', targetType, run.targetId),
      kind: 'image_refresh_failed',
      severity: 'warn',
      title: run.imageRef,
      detail: refreshDetail(run.outcome, run.failureDetail),
      targetType,
      targetId: run.targetId,
      ...(run.startedAt ? { since: run.startedAt } : {}),
    })
  }

  return { problems, accounted }
}

const REGISTRY_FAILURE_STATES = new Set([
  'auth-failed',
  'no-credential',
  'forbidden',
  'registry-error',
  'manifest-mismatch',
])

function registryProblem(img: Image, accounted: Map<string, Set<string>>): Problem | undefined {
  const state = img.updateState
  if (!state || !REGISTRY_FAILURE_STATES.has(state)) return undefined
  if (accounted.get(img.imageRef)?.has(state)) return undefined

  const auth = state === 'auth-failed' || state === 'no-credential'
  const kind: ProblemKind = auth ? 'registry_auth_failed' : 'registry_check_failed'
  const fallback = state === 'no-credential'
    ? 'no registry credential configured'
    : auth ? 'registry auth failed' : `registry check failed (${state})`

  return {
    id: problemId(kind, 'image', img.imageRef),
    kind,
    severity: 'warn',
    title: img.imageRef,
    detail: img.failureDetail ?? fallback,
    targetType: 'image',
    targetId: img.imageRef,
  }
}

// Exported for the test that pins the severity ladder: the design fixture's nodes all sit below
// the warning threshold, so the positive case has no fixture to come from.
export { diskProblem as diskProblemForTest }

export function problemsData(): { items: Problem[]; total: number } {
  const unreportingAgents = new Set(
    listAgentsData().filter((agent) => isUnreporting(agent.status)).map((agent) => agent.agentId),
  )

  const { problems: refreshFailures, accounted } = refreshProblems()

  const items = [
    ...listServicesData(new URLSearchParams({ limit: '500' })).items
      .map(serviceProblem)
      .filter((problem) => problem !== undefined),
    ...listContainersData(new URLSearchParams({ limit: '500' })).items
      .map((cont) => containerProblem(cont, unreportingAgents))
      .filter((problem) => problem !== undefined),
    ...agentProblems(),
    ...refreshFailures,
    ...listImagesData().items
      .map((img) => registryProblem(img, accounted))
      .filter((problem) => problem !== undefined),
    ...listJobsData().items.map(pruneProblem).filter((problem) => problem !== undefined),
    ...listNodesData().map(diskProblem).filter((problem) => problem !== undefined),
  ]

  items.sort((left, right) => {
    if ((left.severity === 'danger') !== (right.severity === 'danger')) {
      return left.severity === 'danger' ? -1 : 1
    }
    if (KIND_RANK[left.kind] !== KIND_RANK[right.kind]) return KIND_RANK[left.kind] - KIND_RANK[right.kind]
    if (left.title !== right.title) return left.title < right.title ? -1 : 1

    return left.id < right.id ? -1 : 1
  })

  return { items, total: items.length }
}
