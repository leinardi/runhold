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

import { onMounted, onUnmounted, ref } from 'vue'

import { ApiError } from '@/api/errors'
import { getControllerStatus, type ControllerStatus } from '@/api/server'
import {
  recordProbeFailure,
  recordProbeSuccess,
  recordRestError,
  restReachable,
  setHeartbeatIntervalSeconds,
  streamConnected,
} from './useConnectionState'

/**
 * Poll intervals per D7. Sixty seconds is background reassurance; ten seconds is what an operator
 * watching a reconnect expects, and only applies while something already looks wrong.
 */
const HEALTHY_INTERVAL_MS = 60_000
const UNHEALTHY_INTERVAL_MS = 10_000

// The probe is the answer to "is the controller there", so it cannot wait as long as an ordinary
// query: a request still in flight when the next tick comes has already failed to answer in time.
const PROBE_TIMEOUT_MS = 5000

function nextDelay(): number {
  const suspect = !streamConnected.value || !restReachable.value

  return suspect ? UNHEALTHY_INTERVAL_MS : HEALTHY_INTERVAL_MS
}

/**
 * controllerStatus is the last answer the controller gave about itself.
 *
 * Kept here so the diagnostics popover renders the very response the health indicator was derived
 * from. A second poller would produce a second answer, and the two would disagree for as long as
 * their intervals differ — a green dot above a panel saying the database is down.
 */
export const controllerStatus = ref<ControllerStatus | null>(null)

// The probe's own request: ask, remember the interval the controller advertises, and record what
// it said about itself.
async function requestStatus(signal: AbortSignal): Promise<void> {
  const status = await getControllerStatus(signal)

  controllerStatus.value = status
  setHeartbeatIntervalSeconds(status.stream?.heartbeatIntervalSeconds ?? 0)
  recordProbeSuccess(isHealthy(status))
}

// What a failed probe means, which is not "any error means the controller is gone" (D7).
//
//   * A timeout is unreachability, and the one this endpoint exists to catch: a controller that
//     accepts the connection and never answers looks identical to a healthy one otherwise.
//   * An abort that is not the timeout is this composable stopping or superseding itself. Reporting
//     it would flash the banner on every navigation.
//   * An HTTP failure was already classified and recorded by the client, once. The probe adds only
//     what follows from the request being the health check: see probeEffect.
//   * Everything else — a refused socket, DNS — is the controller failing to serve.
function reportProbeError(err: unknown, outcome: ProbeOutcome): void {
  if (outcome.stopped) return

  if (outcome.timedOut) {
    failProbe('timeout')

    return
  }

  if (outcome.aborted) return

  if (err instanceof ApiError) {
    probeEffect(err)

    return
  }

  failProbe(err instanceof Error ? err.message : 'probe failed')
}

// The probe's column of the classification table, on top of what the client recorded.
//
//   * A 4xx other than 401, or a 5xx reporting trouble beyond the controller, came from a
//     controller that answered — but the probe still got no status, so the console is degraded
//     rather than healthy. Recording a success here would claim an answer nobody received.
//   * A 5xx without the controller's envelope is no answer at all: unreachable, as it always was.
//   * A 401 and the controller's own internal_error add nothing: the client's record is the whole
//     story.
function probeEffect(err: ApiError): void {
  switch (err.failure) {
    case 'rejected':
    case 'downstream-error':
      recordRestError()

      return
    case 'unstructured':
      failProbe(err.message || 'probe failed')

      return
    case 'auth-required':
    case 'controller-error':
      return
  }
}

// A failed probe drops the last body along with the verdict. Keeping it would leave the popover
// asserting "database: answering" and a healthy sink list under a dot that reads "unreachable" —
// the readings are from a controller nobody can reach, and stale readings stated as current are
// worse than none.
function failProbe(message: string): void {
  controllerStatus.value = null
  recordProbeFailure(message)
}

// ProbeOutcome separates the three ways a probe can end without an answer, because they mean
// different things and only one of them is the controller's fault.
interface ProbeOutcome {
  stopped: boolean
  timedOut: boolean
  aborted: boolean
}

// A controller is healthy when it says its database answered and no audit sink is failing. Anything
// else is degraded — reachable, and not to be trusted with a green dot.
function isHealthy(status: Awaited<ReturnType<typeof getControllerStatus>>): boolean {
  const sinksHealthy = (status.auditSinks ?? []).every(sink => sink.healthy)

  return status.db.ok && sinksHealthy
}

// The mounted probe's "ask now", or null when none is running. Module-level for the same reason
// controllerStatus is: one poller for the whole console.
let probeNow: (() => void) | null = null

/**
 * refreshControllerStatus asks the controller now instead of waiting out the poll interval.
 *
 * The healthy interval is a minute, which is fine for noticing an outage but not for a popover an
 * operator opens right after an agent enrolled: the Dashboard, driven by the event stream, would
 * already say 1/1 while the popover still reported 0 of 0. A no-op when no probe is mounted, and
 * safe to call in bursts — a new probe aborts the one in flight and reschedules the timer.
 */
export function refreshControllerStatus(): void {
  probeNow?.()
}

/**
 * useControllerProbe keeps the console's REST-authoritative view of the controller current.
 *
 * It runs on its own timer rather than through TanStack Query on purpose: a query's retries and
 * caching would blur exactly the signal being measured, and the answer is not data the UI renders
 * from — it is whether the controller answered at all.
 */
export function useControllerProbe(): void {
  let timer: ReturnType<typeof setTimeout> | undefined
  let stopped = false
  let inFlight: AbortController | undefined

  function schedule(delay: number): void {
    clearTimeout(timer)
    if (stopped) return

    timer = setTimeout(() => void probe(), delay)
  }

  async function probe(): Promise<void> {
    if (stopped || document.hidden) return

    inFlight?.abort()

    const controller = new AbortController()
    inFlight = controller

    let timedOut = false

    const timeout = setTimeout(() => {
      timedOut = true
      controller.abort()
    }, PROBE_TIMEOUT_MS)

    try {
      await requestStatus(controller.signal)
    } catch (err) {
      reportProbeError(err, { stopped, timedOut, aborted: controller.signal.aborted })
    } finally {
      clearTimeout(timeout)

      if (inFlight === controller) inFlight = undefined
    }

    schedule(nextDelay())
  }

  // A hidden tab is not a diagnostic: polling it burns requests to describe a window nobody is
  // reading, and the answer is stale by the time it is looked at. Coming back asks immediately,
  // because that is the moment the answer matters again.
  function onVisibility(): void {
    if (document.hidden) {
      clearTimeout(timer)

      return
    }

    void probe()
  }

  onMounted(() => {
    stopped = false
    probeNow = () => void probe()
    document.addEventListener('visibilitychange', onVisibility)
    void probe()
  })

  onUnmounted(() => {
    stopped = true
    probeNow = null
    clearTimeout(timer)
    inFlight?.abort()
    document.removeEventListener('visibilitychange', onVisibility)
  })
}
