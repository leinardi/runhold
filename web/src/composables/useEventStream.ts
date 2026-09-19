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

import { onMounted, onUnmounted } from 'vue'
import { useQueryClient } from '@tanstack/vue-query'
import { toast } from 'vue-sonner'
import { createStreamTicket, streamUrl } from '@/api/streamTickets'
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
import { dispatchLogChunk, dispatchLogEnd, type LogLine } from '@/api/logEvents'
import { showReleaseToast } from '@/lib/releaseToast'
import { createInvalidationQueue, type InvalidationQueue } from '@/lib/queryInvalidationQueue'
import {
  heartbeatDeadlineMs,
  heartbeatOverdue,
  isReconnecting,
  recordHeartbeat,
  resetRetry,
  scheduleRetry,
  streamConnected,
} from './useConnectionState'
import { refreshControllerStatus } from './useControllerProbe'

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

let ws: WebSocket | null = null
// The live socket and the invalidation queue that belongs to it. Held at module level because
// disconnect() has no access to connect()'s closure and must flush the queue on teardown; the socket
// callbacks close over their own queue instead, so a late onclose from a superseded socket flushes
// only what it queued itself and never touches the connection that replaced it.
let connection: { socket: WebSocket; queue: InvalidationQueue } | null = null
let reconnectTimer: ReturnType<typeof setTimeout> | null = null
let refCount = 0
// A ticket request is in flight: connect() must not start a second one.
let connecting = false
// Bumped by disconnect(), so a ticket that arrives after the last consumer left opens nothing.
let generation = 0

// Every invalidation a stream message asks for goes through the connection's queue and lands in
// one pass per window (createInvalidationQueue). Only invalidateQueries is coalesced. Everything
// else a handler does runs immediately and in order — refreshControllerStatus(), heartbeat
// recording, toasts, and dispatchLogChunk/dispatchLogEnd, because a log stream must stay live and
// ordered.
const INVALIDATION_WINDOW_MS = 250

// Three events say the same thing about one service — this service changed, and so did every list
// that derives from it. Written out three times it was three chances to update two of them.
function invalidateService(queue: InvalidationQueue, serviceId?: string) {
  if (serviceId) queue.add(serviceKeys.detail(serviceId))
  queue.add(serviceKeys.all)
  queue.add(workloadKeys.all)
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

function invalidateProblems(queue: InvalidationQueue, eventType: string) {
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

function buildHandlers(queue: InvalidationQueue): Record<string, EventHandler> {
  return {
    'inventory.updated': () => {
      queue.add(serviceKeys.all)
      queue.add(nodeKeys.all)
      queue.add(containerKeys.all)
      queue.add(workloadKeys.all)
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
      // The rollback-detected condition badge is derived server-side, so the grid is stale too.
      queue.add(serviceKeys.all)
      queue.add(workloadKeys.all)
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
      recordHeartbeat()
      armOverdueTimer()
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
      const label = p?.registry ?? p?.imageRef ?? 'registry'
      toast.error(`Registry auth failed for ${label}`)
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

// Every connection — the first and each reconnect — fetches its own single-use ticket first: the
// upgrade is authenticated by nothing else, and a ticket is spent by the socket it opened.
async function connect(queryClient: ReturnType<typeof useQueryClient>) {
  if (connecting || (ws && ws.readyState < WebSocket.CLOSING)) return

  connecting = true
  const started = generation
  let ticket: string | null = null

  try {
    ticket = (await createStreamTicket({ route: 'events' })).ticket
  } catch {
    // Handled below with the other outcomes.
  }

  connecting = false

  // Torn down while the ticket was on its way. If a consumer has come back since, it found a
  // request in flight and relied on it, so this one starts afresh on its behalf.
  if (started !== generation) {
    if (refCount > 0) void connect(queryClient)
    return
  }

  if (refCount === 0) return

  if (ticket === null) {
    schedule(queryClient)
    return
  }

  const socket = new WebSocket(streamUrl('/api/stream/events', ticket))
  const queue = createInvalidationQueue(queryClient, { windowMs: INVALIDATION_WINDOW_MS })
  const handlers = buildHandlers(queue)
  ws = socket
  connection = { socket, queue }

  ws.onopen = () => {
    streamConnected.value = true
    isReconnecting.value = false
    resetRetry()
    // An open socket has not proved anything yet, but it is not overdue either: the first beat is
    // one interval away, and carrying a stale verdict across a reconnect would report the fresh
    // connection as broken.
    recordHeartbeat()
    armOverdueTimer()
  }

  ws.onmessage = (event: MessageEvent<string>) => {
    let envelope: { type: string; payload?: unknown }
    try {
      envelope = JSON.parse(event.data) as { type: string; payload?: unknown }
    } catch {
      return
    }
    handlers[envelope.type]?.(envelope.payload)
    invalidateProblems(queue, envelope.type)
  }

  ws.onclose = () => {
    // A queued invalidation lost here would leave a page showing what the stream already said
    // was stale.
    queue.flush()
    streamConnected.value = false
    clearOverdueTimer()
    if (refCount > 0) {
      schedule(queryClient)
    }
  }

  ws.onerror = () => {
    ws?.close()
  }
}

// The stream is overdue when the beats stop, and wall-clock staleness is not reactive on its own —
// so a timer decides it. Rearmed by every beat, so a talkative stream never trips it.
let overdueTimer: ReturnType<typeof setTimeout> | null = null

function clearOverdueTimer() {
  if (overdueTimer) {
    clearTimeout(overdueTimer)
    overdueTimer = null
  }

  heartbeatOverdue.value = false
}

function armOverdueTimer() {
  if (overdueTimer) clearTimeout(overdueTimer)

  overdueTimer = setTimeout(() => {
    overdueTimer = null
    heartbeatOverdue.value = true
  }, heartbeatDeadlineMs())
}

function schedule(queryClient: ReturnType<typeof useQueryClient>) {
  if (reconnectTimer) return
  isReconnecting.value = true
  const delay = scheduleRetry()
  reconnectTimer = setTimeout(() => {
    reconnectTimer = null
    if (refCount > 0) void connect(queryClient)
  }, delay)
}

function disconnect() {
  generation++
  if (reconnectTimer) {
    clearTimeout(reconnectTimer)
    reconnectTimer = null
  }
  // Synchronously, before the socket goes: close() is asynchronous in a browser, so waiting for
  // onclose could strand the pending batch.
  connection?.queue.flush()
  connection = null
  ws?.close()
  ws = null
  streamConnected.value = false
  isReconnecting.value = false
  clearOverdueTimer()
  resetRetry()
}

export function useEventStream() {
  if (import.meta.env.VITE_DEMO) {
    // Demo mode has no controller to lose: it reports a live stream so the console shows the
    // states an operator would actually see, rather than a permanent reconnect banner.
    onMounted(() => {
      streamConnected.value = true
      recordHeartbeat()
    })

    return
  }

  const queryClient = useQueryClient()

  onMounted(() => {
    refCount++
    if (refCount === 1) {
      void connect(queryClient)
    }
  })

  onUnmounted(() => {
    refCount--
    if (refCount === 0) {
      disconnect()
    }
  })
}
