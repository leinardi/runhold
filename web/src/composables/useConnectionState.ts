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

import { computed, ref } from 'vue'

/**
 * The console's model of its own connection (D7).
 *
 * REST is authoritative and the event stream is one diagnostic among several. A closed WebSocket
 * means live updates paused, not that the controller is gone: the data still loads, every action
 * still dispatches, and telling an operator the controller is unreachable because a socket dropped
 * sends them looking for a problem that is not there.
 */
type ConnectionState = 'connected' | 'degraded' | 'unauthenticated' | 'unreachable'

/**
 * How the controller wants the console to sign in, from the challenge of the response that asked:
 * a Basic challenge is answered by the browser's own prompt, a Bearer one by nothing the console has
 * (D-4), and anything else — a proxy's redirect to its login page, a 401 with no challenge — by the
 * proxy in front of the controller.
 */
export type AuthScheme = 'basic' | 'bearer' | 'proxy'

/** streamConnected is the WebSocket, and only the WebSocket. */
export const streamConnected = ref(false)
export const isReconnecting = ref(false)
const retryAt = ref<number | null>(null)
const retryAttempt = ref(0)

/** restReachable is the authoritative half: did the controller answer HTTP at all, last we asked. */
export const restReachable = ref(true)
const lastProbeAt = ref<number | null>(null)
/** lastProbeError is the reason the last probe failed, cleared by any REST success after it. */
const lastProbeError = ref<string | null>(null)
const lastRestErrorAt = ref<number | null>(null)
const lastRestSuccessAt = ref<number | null>(null)
/** lastHeartbeatAt is when the stream last proved it still carries data. */
const lastHeartbeatAt = ref<number | null>(null)
/** heartbeatOverdue is set by the stream's own timer: wall-clock staleness is not reactive. */
export const heartbeatOverdue = ref(false)
/**
 * controllerHealthy is what the controller says about itself — its database answered and its audit
 * sinks are delivering. A controller that is answering while its database is not is degraded, not
 * connected, and not unreachable either.
 */
export const controllerHealthy = ref(true)
/**
 * authRequired is set by a response that said the console is no longer signed in, and cleared only
 * by session recovery once /api/me has said who the console is now. No other success clears it: a
 * 200 on some endpoint proves the controller answered, not whose session it answered.
 */
const authRequired = ref(false)
export const authScheme = ref<AuthScheme>('proxy')
export const isAuthRequired = computed(() => authRequired.value)

// Session recovery is useSession's; it registers itself here so this module, which every request
// reports to, does not import the module that makes requests.
let sessionRecovery: () => void = () => undefined

/** heartbeatIntervalMs is the server's own interval, so "overdue" is not a constant duplicated here. */
const heartbeatIntervalMs = ref(15_000)

const BASE_DELAY_MS = 2000
const MAX_DELAY_MS = 16000

/** overdueGraceMs is D7's allowance on top of two intervals, for a slow network rather than a dead one. */
const overdueGraceMs = 5000

/**
 * setHeartbeatIntervalSeconds takes the interval from the controller's own status, so "overdue" is
 * the server's definition rather than a constant this file would have to keep in step with it.
 */
export function setHeartbeatIntervalSeconds(seconds: number): void {
  if (seconds > 0) heartbeatIntervalMs.value = seconds * 1000
}

export function heartbeatDeadlineMs(): number {
  return 2 * heartbeatIntervalMs.value + overdueGraceMs
}

/**
 * streamGracePending covers the page's first moments (QA-104). Before the stream's first connect
 * nothing has failed yet: reading the closed socket as "live updates paused" flashed the Degraded
 * pill and banner on every load. So until the first connect, a first failure (isReconnecting) or
 * STREAM_GRACE_MS, the not-yet-open stream does not degrade. Off unless begun, so every later drop
 * reads exactly as it did.
 */
const STREAM_GRACE_MS = 3000
const streamGracePending = ref(false)
let streamGraceBegun = false

/** beginStreamGrace is the event stream's, once, as its first consumer mounts. */
export function beginStreamGrace(): void {
  if (streamGraceBegun) return
  streamGraceBegun = true
  streamGracePending.value = true
  setTimeout(() => { streamGracePending.value = false }, STREAM_GRACE_MS)
}

/** Test-only: the grace is once per page load, and module state outlives a test. */
export function __resetStreamGrace(): void {
  streamGraceBegun = false
  streamGracePending.value = false
}

/** streamDown is a stream that is not open, unless it simply has not opened yet. */
const streamDown = computed(() => !streamConnected.value
  && !(streamGracePending.value && !isReconnecting.value))

/**
 * restErroredSinceSuccess reports a REST call that failed with something other than unreachability
 * — a 500 on one endpoint while the rest of the app loads. It degrades rather than disconnects.
 */
const restErroredSinceSuccess = computed(() => lastRestErrorAt.value !== null)

/**
 * connectionState is the one answer the UI keys off.
 *
 * `unreachable` is deliberately narrow: the last probe failed and nothing has succeeded since. It
 * is the only state that disables actions, because it is the only one where dispatching them would
 * fail anyway.
 */
export const connectionState = computed<ConnectionState>(() => {
  if (!restReachable.value) return 'unreachable'
  if (authRequired.value) return 'unauthenticated'

  const degraded = streamDown.value
    || isReconnecting.value
    || heartbeatOverdue.value
    || !controllerHealthy.value
    || restErroredSinceSuccess.value

  return degraded ? 'degraded' : 'connected'
})

/** isUnreachable is the gate for actions: nothing else may disable them (D7). */
export const isUnreachable = computed(() => connectionState.value === 'unreachable')

/**
 * streamDegraded is the "live updates paused" case specifically — REST works, the stream does not.
 * It is a different banner from a controller that stopped answering.
 */
export const streamDegraded = computed(
  () => connectionState.value === 'degraded'
    && (streamDown.value || isReconnecting.value || heartbeatOverdue.value),
)

/**
 * recordRestSuccess is called for any successful REST response, not only the probe: an app that is
 * loading data is talking to the controller, which is the question `unreachable` asks.
 */
export function recordRestSuccess(at: number = Date.now()): void {
  restReachable.value = true
  lastRestSuccessAt.value = at
  lastProbeError.value = null
  // A call that worked answers the earlier one that did not: the degradation an errored query
  // caused is over, and comparing timestamps to decide that would turn two events in the same
  // millisecond into a coin flip.
  lastRestErrorAt.value = null

  // Not a sign-in: the success says the controller answered, and recovery asks it who for.
  if (authRequired.value) sessionRecovery()
}

/**
 * recordProbeFailure marks the controller unreachable: a network error, a timeout or a 5xx without
 * the controller's envelope, which are the failures that say nothing about the request and
 * everything about the connection.
 */
export function recordProbeFailure(message: string, at: number = Date.now()): void {
  restReachable.value = false
  lastProbeAt.value = at
  lastProbeError.value = message
}

/** recordProbeSuccess additionally carries what the controller said about itself. */
export function recordProbeSuccess(healthy: boolean, at: number = Date.now()): void {
  recordRestSuccess(at)
  lastProbeAt.value = at
  controllerHealthy.value = healthy
}

/**
 * recordRestError degrades the console: something the console asked for did not work.
 *
 * It deliberately does not touch reachability. A failed response is not evidence the controller is
 * alive — behind a reverse proxy, a dead controller answers every request with 502 — and D7 defines
 * the exit from `unreachable` as a REST call that *succeeded*.
 */
export function recordRestError(at: number = Date.now()): void {
  lastRestErrorAt.value = at
}

/**
 * recordRestAnswered is for a failure that could only have come from the application itself — a
 * 4xx, which a proxy standing in for a dead controller does not produce, or a 5xx carrying the
 * controller's error envelope. It restores reachability without claiming anything worked.
 */
export function recordRestAnswered(): void {
  restReachable.value = true
  lastProbeError.value = null
}

/** recordAuthRequired is the client's, for a response classified auth-required. */
export function recordAuthRequired(scheme: AuthScheme): void {
  authScheme.value = scheme
  authRequired.value = true
}

/** clearAuthRequired is session recovery's alone, once the identity has been restored. */
export function clearAuthRequired(): void {
  authRequired.value = false
}

/**
 * registerSessionRecovery names what a success while signed out triggers. requestSessionRecovery
 * must be single-flight: every success while authRequired calls it.
 */
export function registerSessionRecovery(requestSessionRecovery: () => void): void {
  sessionRecovery = requestSessionRecovery
}

export function recordHeartbeat(at: number = Date.now()): void {
  lastHeartbeatAt.value = at
  heartbeatOverdue.value = false
}

export function scheduleRetry(): number {
  retryAttempt.value += 1
  const delay = Math.min(BASE_DELAY_MS * 2 ** (retryAttempt.value - 1), MAX_DELAY_MS)
  retryAt.value = Date.now() + delay
  return delay
}

export function resetRetry() {
  retryAttempt.value = 0
  retryAt.value = null
}

export function useConnectionState() {
  return {
    streamConnected,
    isReconnecting,
    restReachable,
    lastProbeAt,
    lastProbeError,
    lastRestErrorAt,
    lastHeartbeatAt,
    heartbeatOverdue,
    controllerHealthy,
    heartbeatIntervalMs,
    connectionState,
    isUnreachable,
    isAuthRequired,
    authScheme,
    streamDegraded,
    retryAt,
    retryAttempt,
    scheduleRetry,
    resetRetry,
  }
}
