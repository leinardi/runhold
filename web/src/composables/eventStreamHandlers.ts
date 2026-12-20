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

import { toast } from 'vue-sonner'
import { agentReadKeys } from '@/api/agentReads'
import { serviceKeys } from '@/api/services'
import { workloadKeys } from '@/api/workloads'
import { nodeKeys } from '@/api/nodes'
import { containerKeys } from '@/api/containers'
import { agentKeys } from '@/api/agents'
import { auditKeys } from '@/api/audit'
import { imageKeys } from '@/api/images'
import { maintenanceKeys } from '@/api/maintenance'
import { problemKeys } from '@/api/problems'
import { terminalSessionKeys } from '@/api/terminal'
import { taskKeys } from '@/api/tasks'
import { configKeys, networkKeys, secretKeys } from '@/api/swarmResources'
import { volumeKeys } from '@/api/volumes'
import { dispatchLogChunk, dispatchLogEnd, type LogLine } from '@/api/logEvents'
import { i18n } from '@/i18n'
import { showReleaseToast } from '@/lib/releaseToast'
import type { InvalidationQueue } from '@/lib/queryInvalidationQueue'
import { refreshControllerStatus } from './useControllerProbe'

// What each event-stream message does to the console: which queries it invalidates, and the few
// side effects that cannot wait for an invalidation pass. The connection itself — tickets,
// reconnects, the heartbeat deadline — is useEventStream's.

interface GenericPayload {
  id?: string
  serviceId?: string
  containerId?: string
  nodeId?: string
  agentId?: string
}

interface JobRunPayload {
  jobName?: string
  jobType?: string
  runId?: string
  status?: string
  trigger?: string
  reason?: string
}

interface DockerEventPayload {
  agentId?: string
  type?: string
  action?: string
  actorId?: string
  serviceId?: string
  containerId?: string
  occurredAt?: string
}

interface LogsChunkPayload {
  streamId: string
  lines: LogLine[]
}

interface LogsEndPayload {
  streamId: string
  reason?: string
  code?: string
  message?: string
}

type EventHandler = (payload: unknown) => void

// Three events say the same thing about one service — this service changed, and so did every list
// that derives from it. Written out three times it was three chances to update two of them.
function invalidateService(queue: InvalidationQueue, serviceId?: string) {
  if (serviceId) queue.add(serviceKeys.detail(serviceId))
  queue.add(serviceKeys.all)
  queue.add(workloadKeys.all)
  // A service that changed state, or took a digest refresh, has replaced or moved tasks: the
  // Instances table reads them, and no other event refreshes it.
  queue.add(taskKeys.all)
}

// The events that can change what the current-problems projection answers. It reads services,
// containers, agents, node telemetry, image checks, refresh history and maintenance runs, so an
// event that moves any of those moves the Problems list and the sidebar badge with it.
//
// One set, checked once after dispatch, rather than a line in each handler: the badge is mounted
// for the whole session, and a handler that forgot its line would freeze it silently — visible only
// as a count that stops changing, which is exactly the kind of bug nobody reports.
const PROBLEM_EVENTS = new Set([
  'inventory.updated',
  'service.status_changed',
  'service.update_status_changed',
  'container.status_changed',
  'agent.status_changed',
  'agent.revoked',
  'image.check_completed',
  'registry.auth_failed',
  'digest_refresh.applied',
  'digest_refresh.failed',
  'digest_refresh.skipped',
  'job.run_started',
  'job.run_completed',
  'job.run_skipped',
])

export function invalidateProblems(queue: InvalidationQueue, eventType: string) {
  if (!PROBLEM_EVENTS.has(eventType)) return

  queue.add(problemKeys.all)
}

// invalidateAgentViews refreshes everything an agent's departure moves, whether it dropped off or
// had its credential withdrawn.
function invalidateAgentViews(queue: InvalidationQueue) {
  // The diagnostics popover's agent counts come from the controller probe, not a query, so
  // invalidation alone would leave them a poll interval behind the lists refreshed here.
  refreshControllerStatus()
  queue.add(agentKeys.all)
  queue.add(nodeKeys.all)
  // The agent-offline condition badge on services/containers is derived server-side from the
  // owning node's agent status, so those grids go stale the moment an agent's status changes —
  // not just the agents/nodes lists themselves.
  queue.add(serviceKeys.all)
  queue.add(containerKeys.all)
  queue.add(workloadKeys.all)
}

// onBeat is the stream's own heartbeat bookkeeping: the overdue timer belongs to the connection,
// not to the handlers.
export function buildHandlers(
  queue: InvalidationQueue,
  resourceQueue: InvalidationQueue,
  onBeat: () => void,
): Record<string, EventHandler> {
  return {
    'inventory.updated': () => {
      queue.add(serviceKeys.all)
      queue.add(nodeKeys.all)
      queue.add(containerKeys.all)
      queue.add(workloadKeys.all)
      queue.add(taskKeys.all)
      // The resource tabs read the same inventory, and no other event names them. Configs and
      // secrets move only when the agent resyncs, which the spec allows (navigation.md). They go
      // through the slower queue: a rollout's burst names no resource kind, yet every Resources tab
      // keeps all four lists active for its counts.
      resourceQueue.add(networkKeys.all)
      resourceQueue.add(volumeKeys.all)
      resourceQueue.add(configKeys.all)
      resourceQueue.add(secretKeys.all)
    },
    'service.status_changed': (payload) => {
      invalidateService(queue, (payload as GenericPayload | undefined)?.serviceId)
    },
    // A Swarm rollout transition (updating → paused → rollback_*). It feeds both the forensics
    // panel and the timeline's swarm lane, neither of which is refreshed by any other event.
    'service.update_status_changed': (payload) => {
      const p = payload as GenericPayload | undefined
      if (p?.serviceId) {
        queue.add(serviceKeys.detail(p.serviceId))
        queue.add(serviceKeys.timeline(p.serviceId))
      }
      // The rollback-detected condition badge is derived server-side, so the grid is stale too,
      // and a rollout replaces the tasks the Instances table lists.
      queue.add(serviceKeys.all)
      queue.add(workloadKeys.all)
      queue.add(taskKeys.all)
    },
    'container.status_changed': (payload) => {
      const p = payload as GenericPayload | undefined
      if (p?.containerId) queue.add(containerKeys.detail(p.containerId))
      queue.add(containerKeys.all)
      queue.add(workloadKeys.all)
    },
    'agent.status_changed': () => {
      invalidateAgentViews(queue)
    },
    // A revoked agent is gone for a different reason, but everything that showed it is just as
    // stale: its session ended, it leaves the fleet counts and joins the revoked one, and the
    // condition badges derived from its status change with it.
    'agent.revoked': () => {
      invalidateAgentViews(queue)
    },
    // Audit entries are one of the service timeline's lanes. The payload does not name the
    // service in a stable shape, so every open timeline is refreshed rather than one.
    'audit.event': () => {
      queue.add(auditKeys.all)
      queue.add(serviceKeys.timelines())
    },
    // A raw Docker daemon event forwarded by an agent. The controller has already persisted it
    // before publishing, so invalidating here re-reads a timeline that includes this event.
    'docker.event': (payload) => {
      const p = payload as DockerEventPayload | undefined
      if (p?.serviceId) {
        queue.add(serviceKeys.detail(p.serviceId))
        queue.add(serviceKeys.timeline(p.serviceId))
      }
      if (p?.containerId) queue.add(containerKeys.detail(p.containerId))
    },
    // A terminal session started, was attached, was detached, or ended. The payload carries no
    // terminal output — session contents leave the controller only through the owner's terminal
    // WebSocket — so the list is refetched rather than patched from the event.
    'terminal.session_changed': () => {
      queue.add(terminalSessionKeys.all)
    },
    // A notification-dispatch attempt was persisted (the timeline's `notify` lane). The
    // controller only publishes this after the write succeeds, so refetching here is safe.
    'notification.dispatched': (payload) => {
      const p = payload as GenericPayload | undefined
      if (p?.serviceId) queue.add(serviceKeys.timeline(p.serviceId))
    },
    'image.check_completed': () => {
      queue.add(imageKeys.all)
      // The image-digest-drift condition badge is derived server-side from the image check
      // result, so services/containers go stale too — not just the images list.
      queue.add(serviceKeys.all)
      queue.add(containerKeys.all)
      queue.add(workloadKeys.all)
    },
    // The beat proves this socket still carries data. A quiet cluster produces no events of its
    // own, so silence alone cannot tell a healthy stream from a dead one.
    'stream.heartbeat': () => {
      onBeat()
    },
    // Release detection answers per image reference, and three surfaces read that answer: the
    // Images tab, a service's Image panel and the workload projection the lists and the dashboard
    // row are built from. None of them is refreshed by any other event.
    'release.detected': () => {
      queue.add(imageKeys.all)
      queue.add(serviceKeys.all)
      queue.add(workloadKeys.all)
    },
    // A notification whose route asked for no external delivery. The controller has already worded
    // it for an operator, so the summary is shown as it was sent rather than re-derived here.
    // Only release events are rendered as the violet release toast. The channel carries no other
    // notification today, and a future one titled "New release available" would be worse than one
    // the browser drops.
    'notification.ui': (payload) => {
      const p = payload as { event?: string; summary?: string; imageRef?: string } | undefined
      if (!p?.event?.startsWith('release.')) return

      showReleaseToast({ summary: p.summary, imageRef: p.imageRef })
    },
    'digest_refresh.applied': (payload) => {
      const serviceId = (payload as GenericPayload | undefined)?.serviceId
      invalidateService(queue, serviceId)
      // The one event that refetches an inspect: an applied refresh rewrote the image in the spec.
      // An inspect document changes when the spec changes, not when a task moves, so no other
      // event here touches agentReadKeys.
      if (serviceId) queue.add(agentReadKeys.inspectService(serviceId))
      queue.add(imageKeys.all)
      queue.add(auditKeys.all)
    },
    'digest_refresh.skipped': (payload) => {
      invalidateService(queue, (payload as GenericPayload | undefined)?.serviceId)
    },
    'digest_refresh.failed': (payload) => {
      const p = payload as GenericPayload | undefined
      if (p?.serviceId) queue.add(serviceKeys.detail(p.serviceId))
      queue.add(auditKeys.all)
    },
    'registry.auth_failed': (payload) => {
      const p = payload as { imageRef?: string; registry?: string } | undefined
      // Named `t` like everywhere else in the app: the i18n tooling reads that call shape.
      const t = i18n.global.t
      const name = p?.registry ?? p?.imageRef
      toast.error(name ? t('toast.registryAuthFailed', { name }) : t('toast.registryAuthFailedUnnamed'))
      queue.add(imageKeys.all)
      queue.add(serviceKeys.all)
      queue.add(workloadKeys.all)
    },
    'job.run_started': () => queue.add(maintenanceKeys.all),
    'job.run_completed': (payload) => {
      const p = payload as JobRunPayload | undefined
      queue.add(maintenanceKeys.all)
      if (p?.runId) queue.add(maintenanceKeys.run(p.runId))
      queue.add(auditKeys.all)
    },
    'job.run_skipped': (payload) => {
      const p = payload as JobRunPayload | undefined
      queue.add(maintenanceKeys.all)
      if (p?.runId) queue.add(maintenanceKeys.run(p.runId))
      queue.add(auditKeys.all)
    },
    'logs.chunk': (payload) => {
      const chunk = payload as LogsChunkPayload | undefined
      if (chunk?.streamId) dispatchLogChunk(chunk.streamId, chunk.lines ?? [])
    },
    'logs.end': (payload) => {
      const end = payload as LogsEndPayload | undefined
      if (end?.streamId) {
        dispatchLogEnd(end.streamId, { reason: end.reason, code: end.code, message: end.message })
      }
    },
  }
}
