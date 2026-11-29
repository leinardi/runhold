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
import { ApiError } from '@/api/errors'
import { createStreamTicket, streamUrl } from '@/api/streamTickets'
import { createInvalidationQueue, type InvalidationQueue } from '@/lib/queryInvalidationQueue'
import { buildHandlers, invalidateProblems } from './eventStreamHandlers'
import {
  beginStreamGrace,
  heartbeatDeadlineMs,
  heartbeatOverdue,
  isReconnecting,
  recordHeartbeat,
  resetRetry,
  scheduleRetry,
  streamConnected,
} from './useConnectionState'

let ws: WebSocket | null = null
// The live socket and the invalidation queues that belong to it. Held at module level because
// disconnect() has no access to connect()'s closure and must flush the queues on teardown; the
// socket callbacks close over their own queues instead, so a late onclose from a superseded socket flushes
// only what it queued itself and never touches the connection that replaced it.
let connection: { socket: WebSocket; queues: InvalidationQueue[] } | null = null
let reconnectTimer: ReturnType<typeof setTimeout> | null = null
let refCount = 0
// A ticket request is in flight: connect() must not start a second one.
let connecting = false
// Bumped by disconnect(), so a ticket that arrives after the last consumer left opens nothing.
let generation = 0
// Set while the console needs a sign-in: nothing may open a socket, because every ticket would be
// refused and every reconnect would be a request made on behalf of an identity that is gone. Only
// session recovery clears it (resumeEventStream), or the last consumer leaving.
let suspendedForAuth = false
// The query client of the consumer that opened the stream, so a resume from outside a component
// can reconnect.
let streamClient: ReturnType<typeof useQueryClient> | null = null

// Every invalidation a stream message asks for goes through the connection's queue and lands in
// one pass per window (createInvalidationQueue). Only invalidateQueries is coalesced. Everything
// else a handler does runs immediately and in order — refreshControllerStatus(), heartbeat
// recording, toasts, and dispatchLogChunk/dispatchLogEnd, because a log stream must stay live and
// ordered.
const INVALIDATION_WINDOW_MS = 250
// The Resources lists get a window of their own. inventory.updated says only that something moved,
// and a rollout sends dozens of them: at the 250 ms window, one forced update of a three-replica
// service refetched all four lists 13 times. Five seconds cuts that to three, and still shows a
// network removed outside the console within seconds.
const RESOURCE_INVALIDATION_WINDOW_MS = 5000

// Every connection — the first and each reconnect — fetches its own single-use ticket first: the
// upgrade is authenticated by nothing else, and a ticket is spent by the socket it opened.
async function connect(queryClient: ReturnType<typeof useQueryClient>) {
  if (suspendedForAuth || connecting || (ws && ws.readyState < WebSocket.CLOSING)) return

  connecting = true
  const started = generation
  let ticket: string | null = null

  try {
    ticket = (await createStreamTicket({ route: 'events' })).ticket
  } catch (err) {
    // A refused ticket is the console signed out, not a stream to retry. The client has already
    // raised the auth-required state, and the shell suspends the stream on it; suspending here too
    // means no consumer is ever left retrying against a sign-in it cannot complete.
    if (err instanceof ApiError && err.failure === 'auth-required') suspendEventStream()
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
  const resourceQueue = createInvalidationQueue(queryClient, { windowMs: RESOURCE_INVALIDATION_WINDOW_MS })
  const handlers = buildHandlers(queue, resourceQueue, () => {
    recordHeartbeat()
    armOverdueTimer()
  })
  ws = socket
  connection = { socket, queues: [queue, resourceQueue] }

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
    resourceQueue.flush()
    // A socket that was torn down on purpose has nothing more to report: close() is asynchronous,
    // and by the time it lands a resumed stream may already be live on a newer socket.
    if (connection?.socket !== socket) return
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
  if (suspendedForAuth || reconnectTimer) return
  isReconnecting.value = true
  const delay = scheduleRetry()
  reconnectTimer = setTimeout(() => {
    reconnectTimer = null
    if (refCount > 0) void connect(queryClient)
  }, delay)
}

// Closes the stream and abandons everything in flight: a pending reconnect, a ticket on its way
// (the generation bump), the socket and its overdue timer.
function teardown() {
  generation++
  if (reconnectTimer) {
    clearTimeout(reconnectTimer)
    reconnectTimer = null
  }
  // Synchronously, before the socket goes: close() is asynchronous in a browser, so waiting for
  // onclose could strand the pending batch.
  connection?.queues.forEach((pending) => pending.flush())
  connection = null
  ws?.close()
  ws = null
  streamConnected.value = false
  isReconnecting.value = false
  clearOverdueTimer()
  resetRetry()
}

function disconnect() {
  suspendedForAuth = false
  teardown()
}

/**
 * suspendEventStream closes the stream for a sign-in, whether or not its socket is healthy, and
 * keeps it closed — no reconnect, no ticket — until resumeEventStream. A stream left open would go
 * on delivering events to an identity the controller no longer recognises.
 */
export function suspendEventStream(): void {
  suspendedForAuth = true
  teardown()
}

/**
 * resumeEventStream is session recovery's, called once the identity is restored. It reconnects only
 * while a consumer is mounted, and connect's own guards make a second resume a no-op.
 */
export function resumeEventStream(): void {
  suspendedForAuth = false
  resetRetry()

  if (refCount > 0 && streamClient) void connect(streamClient)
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

  // Before the first render, not on mount: begun on mount, the shell's first painted frame had
  // already read the stream that had not opened yet as paused (QA-104). It runs once per load.
  beginStreamGrace()

  onMounted(() => {
    refCount++
    if (refCount === 1) {
      streamClient = queryClient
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
