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

import type { DLWorkloadForensics } from '../dataset'
import { ApiError } from '@/api/errors'
import { DL } from '../dataset'
import { composeWorkloadId, standaloneWorkloadId, swarmWorkloadId } from '@/lib/workloadId'
import { isRolloutPaused } from '@/lib/workloadStatus'
import { containerStatus } from '@/lib/containerStatus'
import { countFacet, getServiceUpdateState, overlayRelease, paginate, type Service, type Container, type Task, type Workload, type WorkloadFacets, type ActionAccepted } from './mappers'
import { ALL_AGENTS, ALL_SERVICES, ALL_TASKS, ALL_CONTAINERS, AGENT_BY_ID, NODE_BY_ID, DL_WORKLOAD_BY_CONTAINER_ID } from './indexes'
import { demoActionData } from './server'
import { auditLastActionAt } from './audit'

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

// A job's state comes from its tasks, as jobStatus derives it: a finished job runs nothing by
// design, so its replica counts would call every completed job failed.
function jobWorkloadStatus(tasks: Task[]): Workload['status'] {
  if (tasks.some(t => t.currentState === 'failed')) return 'failed'
  if (tasks.some(t => t.currentState === 'running')) return 'running'
  if (tasks.length === 0) return 'exited'

  return tasks.every(t => t.currentState === 'complete') ? 'complete' : 'pending'
}

// A job's completions, standing in for the daemon's count of its current run: the fixtures hold
// one run, so a replicated job's are its completed tasks, and a global job's the nodes whose newest
// attempt completed. A replicated job's total is its desired count; a global job's adds the
// completed to the nodes the daemon still wants.
function jobProgress(svc: Service): Workload['jobProgress'] {
  if (!svc.mode?.endsWith('-job')) return undefined
  const tasks = ALL_TASKS.filter(t => t.serviceId === svc.serviceId)
  const desired = svc.replicasDesired ?? 0
  if (!svc.mode.startsWith('global')) {
    return { completed: tasks.filter(t => t.currentState === 'complete').length, total: desired }
  }
  const newest = new Map<string, Task>()
  for (const t of tasks) {
    const key = t.nodeId ?? t.taskId
    const seen = newest.get(key)
    if (!seen || (t.createdAt ?? '') > (seen.createdAt ?? '')) newest.set(key, t)
  }
  const completed = [...newest.values()].filter(t => t.currentState === 'complete').length

  return { completed, total: desired + completed }
}

function serviceWorkloadStatus(svc: Service): Workload['status'] {
  if (svc.mode?.endsWith('-job')) return jobWorkloadStatus(liveTasks(svc))
  // A paused rollout outranks its replicas, as derive.go's swarmStatus reads it.
  if (isRolloutPaused(dockerRolloutState((svc as { forensics?: DLWorkloadForensics }).forensics?.updateState))) {
    return 'update-paused'
  }
  const desired = svc.replicasDesired ?? 0
  const running = svc.replicasRunning ?? 0
  if (svc.mode === 'global') return running === 0 ? 'exited' : 'running'
  // Scaled to zero on purpose: nothing exited (QA-132), as derive.go reads it.
  if (desired === 0) return running > 0 ? 'running' : 'scaled-down'
  if (running === 0) return 'failed'

  return running < desired ? 'pending' : 'running'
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

// A service's live tasks, as buildLookups keeps them: those Swarm still schedules towards running,
// or towards complete, which is the desired state of every job task.
function liveTasks(svc: Service): Task[] {
  return ALL_TASKS.filter(t => t.serviceId === svc.serviceId && (t.desiredState === 'running' || t.desiredState === 'complete'))
}

// Where a service is actually running: its live tasks only, and the agent on the node executing
// each one — not the manager that reported the task, which is what task.agentId names.
function servicePlacement(svc: Service): { nodes: string[]; agentIds: string[] } {
  const live = liveTasks(svc)

  return {
    nodes: uniqueStrings(live.map(t => nodeHostname(t.nodeId))),
    agentIds: uniqueStrings(live.map(t => ALL_AGENTS.find(a => a.nodeId === t.nodeId)?.agentId)),
  }
}

// The fixtures spell Docker's rollout states for reading ("rollback paused"); the API carries them
// verbatim from Docker ("rollback_paused"), and every check on rolloutState compares that form.
function dockerRolloutState(state: string | undefined): string | null {
  return state ? state.replaceAll(' ', '_') : null
}

// A Swarm service's image and update facts. rolloutState is Docker's own rollout status, which the
// fixtures carry on the forensics block, and is a different question from image freshness.
function serviceImageFacts(
  svc: Service,
): Pick<Workload, 'imageRef' | 'imageDigest' | 'remoteDigest' | 'imageState' | 'updateState' | 'release' | 'rolloutState' | 'runningDigests'> {
  const running = svc.replicasRunning ?? 0
  return {
    imageRef: svc.imageRef,
    imageDigest: svc.imageDigest ?? null,
    // The fixtures run every task on the service's digest, so its running tasks are all on it.
    runningDigests: running > 0 && svc.imageDigest ? [{ digest: svc.imageDigest, count: running }] : undefined,
    remoteDigest: svc.remoteDigest ?? null,
    imageState: 'uniform',
    updateState: svc.updateState ?? null,
    // Release detection answers per image reference, so a workload reports its service's answer
    // rather than one of its own.
    release: svc.release,
    rolloutState: dockerRolloutState((svc as { forensics?: DLWorkloadForensics }).forensics?.updateState),
  }
}

const HEALTH_RANK: Record<string, number> = { unhealthy: 3, starting: 2, healthy: 1 }

// derive.go's workload health: the worst verdict over the live instances, a Swarm service's from its
// task containers. A stopped container's last verdict is history.
function worstHealth(instances: Container[]): Workload['health'] {
  let worst: Workload['health'] = null
  for (const c of instances) {
    const live = c.status === 'running' || c.status === 'restarting'
    const health = c.healthStatus ?? null
    if (live && health && (HEALTH_RANK[health] ?? 0) > (HEALTH_RANK[worst ?? ''] ?? 0)) worst = health
  }

  return worst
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
    // The stack namespace, as the server projects it: the Swarm analogue of a Compose project.
    project: svc.stackName ?? null,
    status: serviceWorkloadStatus(svc),
    replicasDesired: svc.replicasDesired ?? null,
    replicasRunning: svc.replicasRunning ?? null,
    jobProgress: jobProgress(svc),
    refreshBlockedReason: stale ? 'An agent backing this workload is offline' : null,
    flags,
    nodes,
    agentIds,
    stale,
    protected: isProtectedFixture(svc.labels),
    health: worstHealth(ALL_CONTAINERS.filter(c => c.serviceId === svc.serviceId)),
    ...declaredLabels(svc.labels),
    createdAt: svc.createdAt ?? null,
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

// derive.go's group status: each instance read as the containers list reads it, so an OOM kill or
// an error exit is failed on both, and a group whose every instance was stopped deliberately reads
// stopped. A mix of stopped and finished instances stays exited.
// fallow-ignore-next-line complexity
function groupStatus(group: Container[], running: number): Workload['status'] {
  const readings = group.map(c => containerStatus(c))
  if (readings.includes('failed')) return 'failed'
  if (group.length === 0) return 'exited'
  if (group.some(c => c.status === 'restarting')) return 'restarting'
  if (group.every(c => c.status === 'paused')) return 'paused'
  if (running === 0 && group.some(c => c.status !== 'exited')) return 'pending'
  if (running === 0) return readings.every(r => r === 'stopped') ? 'stopped' : 'exited'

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
  if (workload.type !== 'compose') {
    // A standalone container has no declaration for a re-resolved digest to land in, so knowing its
    // image moved is as far as Runhold goes. Answered first, as derive.go does.
    return { refreshBlockedReason: 'Unavailable — nothing declares a standalone container' }
  }

  if (workload.imageState === 'mixed') {
    return {
      refreshBlockedReason:
        'The backing instances run different images; there is no single current digest to refresh',
    }
  }

  if (stale) return { refreshBlockedReason: 'An agent backing this workload is offline' }

  if (!workload.project || COMPOSE_REFRESH_UNCONFIGURED.has(workload.project)) {
    return { refreshBlockedReason: 'This node cannot refresh this Compose project' }
  }

  if (running < 1) {
    // `--scale` is pinned to what is running, so there is nothing to pin and nothing to refresh —
    // the same answer derive.go gives below one instance.
    return { refreshBlockedReason: 'This workload has no running instance to refresh' }
  }

  return {
    refreshBlockedReason: null,
    refreshCommand: composeRefreshCommand(workload.project, workload.name, running),
  }
}

// The image answers for a container-backed workload, from the fixture workload behind its group.
// Mixed images have none: release detection answers per image reference, and a group running
// several has no single one to answer about.
function containerImageAnswers(
  declared: (typeof DL.workloads)[number] | undefined,
  mixed: boolean,
): Pick<Workload, 'updateState' | 'release' | 'remoteDigest'> {
  if (mixed) return { updateState: null, release: undefined, remoteDigest: null }

  const update = declared?.update ?? ''

  return {
    updateState: overlayRelease(getServiceUpdateState('', update), declared?.release, update),
    release: declared?.release,
    remoteDigest: declared?.remote && declared.remote !== '—' ? declared.remote : null,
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
    status: groupStatus(group, running),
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
    health: worstHealth(group),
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

// The newest audit event against each workload or any container behind it — the server's
// lastActionAt, which is a sort key only and never serialized.
const LAST_ACTION_AT = new Map<string, string>(ALL_WORKLOADS.map((w) => {
  if (w.type === 'swarm') {
    const containers = ALL_CONTAINERS.filter(c => c.serviceId === w.id).map(c => c.containerId)
    const own = auditLastActionAt('service', [w.id])
    const instances = auditLastActionAt('container', containers)

    return [w.id, own > instances ? own : instances]
  }
  const containers = ALL_CONTAINERS
    .filter(c => containerIdentity(c).id === w.id)
    .map(c => c.containerId)
  const instances = auditLastActionAt('container', containers)
  const own = w.type === 'compose' ? auditLastActionAt('compose_service', [w.id]) : ''

  return [w.id, own > instances ? own : instances]
}))

// The node IDs behind each workload's hostnames, which the node filter matches on as the server's
// nodeIDs do: a hostname is what an operator reads, an ID is what names one node.
const NODE_IDS = new Map<string, string[]>([
  ...ALL_SERVICES.map((svc): [string, string[]] => [swarmWorkloadId(svc.serviceId), uniqueStrings(liveTasks(svc).map(t => t.nodeId))]),
  ...containerNodeIds(),
])

function containerNodeIds(): [string, string[]][] {
  const byWorkload = new Map<string, string[]>()

  for (const cont of ALL_CONTAINERS) {
    if (cont.serviceId || cont.taskId) continue
    const id = containerIdentity(cont).id
    byWorkload.set(id, uniqueStrings([...(byWorkload.get(id) ?? []), cont.nodeId]))
  }

  return [...byWorkload]
}

// Attention tiers, as internal/api/workloads/sort.go buckets them.
const REGISTRY_AUTH = new Set(['auth-failed', 'forbidden', 'no-credential'])

// fallow-ignore-next-line complexity
function attentionTier(w: Workload): number {
  if (w.status === 'failed') return 0
  if (ACTIVE_ROLLBACK.has(w.rolloutState ?? '')) return 1
  if (w.rolloutState === 'paused' || REGISTRY_AUTH.has(w.updateState ?? '')) return 2
  if (w.flags.length > 0 || w.stale || w.health === 'unhealthy') return 3
  if (w.rolloutState === 'updating') return 4

  return 5
}

function compareEmptyLast(a: string, b: string, dir: number): number {
  if (a === b) return 0
  if (!a) return 1
  if (!b) return -1

  return dir * (a < b ? -1 : 1)
}

// Mirrors sortWorkloads: attention by default, name as the final tie-break, dir overriding a key's
// natural direction, and empty values last either way.
function sortWorkloads(rows: Workload[], key: string | null, dirParam: string | null): Workload[] {
  const direction = (natural: 'asc' | 'desc') => ((dirParam === 'asc' || dirParam === 'desc' ? dirParam : natural) === 'desc' ? -1 : 1)
  const byName = (a: Workload, b: Workload) => a.name.localeCompare(b.name, undefined, { sensitivity: 'base' })

  if (key === 'name') return [...rows].sort((a, b) => direction('asc') * byName(a, b))

  const byKey = (a: Workload, b: Workload): number => {
    if (key === 'project') return compareEmptyLast(a.project ?? '', b.project ?? '', direction('asc'))
    if (key === 'lastAction') {
      return compareEmptyLast(LAST_ACTION_AT.get(a.id) ?? '', LAST_ACTION_AT.get(b.id) ?? '', direction('desc'))
    }

    return direction('asc') * (attentionTier(a) - attentionTier(b))
  }

  return [...rows].sort((a, b) => byKey(a, b) || byName(a, b))
}

function workloadMatchesSearch(w: Workload, search: string): boolean {
  if (!search) return true
  const needle = search.toLowerCase()

  return [w.name, w.project ?? '', w.imageRef, ...w.nodes, ...(w.imageRefs ?? [])]
    .some(v => v.toLowerCase().includes(needle))
}

const ACTIVE_ROLLBACK = new Set(['rollback_started', 'rollback_paused'])

function workloadNeedsAttention(w: Workload): boolean {
  return w.status === 'failed' || w.health === 'unhealthy' || ACTIVE_ROLLBACK.has(w.rolloutState ?? '')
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
  facets: WorkloadFacets
} {
  const type = params.get('type')
  const project = params.get('project')
  const group = params.get('group')
  const node = params.get('node')
  const search = (params.get('search') ?? '').trim()

  const matches = (w: Workload, f: { type: string | null; project: string | null; group: string | null }) =>
    (!f.type || w.type === f.type) &&
    (!f.project || w.project === f.project) &&
    (!f.group || w.group === f.group) &&
    (!node || (NODE_IDS.get(w.id) ?? []).includes(node)) &&
    workloadMatchesSearch(w, search)

  const narrowed = ALL_WORKLOADS.filter(w => matches(w, { type, project, group }))

  const counts = {
    all: narrowed.length,
    needsAttention: narrowed.filter(workloadNeedsAttention).length,
    updatesAvailable: narrowed.filter(workloadHasUpdate).length,
    releasesAvailable: narrowed.filter(workloadHasRelease).length,
  }

  const chip = params.get('chip')
  const byChip = (rows: Workload[]) => {
    if (chip === 'needsAttention') return rows.filter(workloadNeedsAttention)
    if (chip === 'updatesAvailable') return rows.filter(workloadHasUpdate)
    if (chip === 'newRelease') return rows.filter(workloadHasRelease)
    return rows
  }
  const matched = byChip(narrowed)

  // Each facet with every other filter applied but not its own, as the server counts them.
  const facets: WorkloadFacets = {
    types: countFacet(byChip(ALL_WORKLOADS.filter(w => matches(w, { type: null, project, group }))), w => w.type),
    projects: countFacet(byChip(ALL_WORKLOADS.filter(w => matches(w, { type, project: null, group }))), w => w.project),
    groups: countFacet(byChip(ALL_WORKLOADS.filter(w => matches(w, { type, project, group: null }))), w => w.group),
  }

  const sorted = sortWorkloads(matched, params.get('sort'), params.get('dir'))
  const page = paginate(sorted, params)

  const projects = [...new Set(ALL_WORKLOADS.map(w => w.project).filter(Boolean) as string[])].sort()
  // The whole fixture set, not the page: the picker has to offer a group whose only workload is on
  // a later page.
  const groups = [...new Set(ALL_WORKLOADS.map(w => w.group).filter(Boolean) as string[])].sort()

  return { items: page.items, total: page.total, projects, groups, counts, facets }
}


export function getWorkloadData(id: string): Workload | undefined {
  return ALL_WORKLOADS.find(w => w.id === id)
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
