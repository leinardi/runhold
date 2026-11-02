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

import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import {
  __resetStreamGrace,
  authScheme,
  beginStreamGrace,
  clearAuthRequired,
  connectionState,
  controllerHealthy,
  isAuthRequired,
  heartbeatOverdue,
  isReconnecting,
  isUnreachable,
  recordHeartbeat,
  recordProbeFailure,
  recordAuthRequired,
  recordProbeSuccess,
  recordRestAnswered,
  recordRestError,
  recordRestSuccess,
  registerSessionRecovery,
  streamConnected,
  streamDegraded,
} from './useConnectionState'

// The module holds one app-wide state, so each case starts from the healthy baseline rather than
// from whatever the previous one left behind. recordRestSuccess is what clears the error and probe
// history, which is the same thing a working request does in production.
function reset(): void {
  clearAuthRequired()
  registerSessionRecovery(() => undefined)
  streamConnected.value = true
  isReconnecting.value = false
  heartbeatOverdue.value = false
  controllerHealthy.value = true
  recordHeartbeat(1_000)
  recordRestSuccess(1_000)
}

describe('connectionState', () => {
  beforeEach(reset)

  it('is connected when REST answers, the stream is open and the beat is fresh', () => {
    expect(connectionState.value).toBe('connected')
    expect(isUnreachable.value).toBe(false)
  })

  // The case D7 exists for. A dropped socket means the page will not update itself; the controller
  // is still there, every query still loads and every action still dispatches.
  it('is degraded, not unreachable, when only the stream is down', () => {
    streamConnected.value = false

    expect(connectionState.value).toBe('degraded')
    expect(isUnreachable.value).toBe(false)
    expect(streamDegraded.value).toBe(true)
  })

  it('is degraded while the stream is reconnecting', () => {
    isReconnecting.value = true

    expect(connectionState.value).toBe('degraded')
  })

  // An open socket that stopped beating is a socket that proves nothing. Silence on a quiet
  // cluster looks identical to a dead connection, which is what the beat is there to separate.
  it('is degraded when the heartbeat is overdue even with the socket open', () => {
    heartbeatOverdue.value = true

    expect(connectionState.value).toBe('degraded')
    expect(streamDegraded.value).toBe(true)
  })

  // A controller answering while its database is not is a real state, and it is neither healthy
  // nor gone: showing it as connected would hide it, showing it as unreachable would disable a
  // console that still works.
  it('is degraded when the controller reports itself unhealthy', () => {
    recordProbeSuccess(false)

    expect(connectionState.value).toBe('degraded')
    expect(isUnreachable.value).toBe(false)
    expect(streamDegraded.value).toBe(false)
  })

  // Timestamps do not decide this: a failing request records its error in the same millisecond the
  // console last succeeded, and comparing the two would make the verdict a coin flip.
  it('is degraded when a REST call has errored since the last success', () => {
    recordRestError()

    expect(connectionState.value).toBe('degraded')
  })

  // A request that failed while the console was otherwise fine degrades it and nothing more.
  it('stays reachable when a request fails while the controller is answering', () => {
    recordRestError()

    expect(isUnreachable.value).toBe(false)
  })

  it('clears that degradation once a later call succeeds', () => {
    recordRestError()
    recordRestSuccess()

    expect(connectionState.value).toBe('connected')
  })

  it('is unreachable when the probe fails', () => {
    recordProbeFailure('network error', 2_000)

    expect(connectionState.value).toBe('unreachable')
    expect(isUnreachable.value).toBe(true)
  })

  // Any successful REST call answers the same question the probe asks, so the console recovers on
  // the first request that works rather than waiting out the poll interval.
  it('recovers on the next REST success, not only on the next probe', () => {
    recordProbeFailure('network error', 2_000)
    recordRestSuccess(2_500)

    expect(connectionState.value).toBe('connected')
  })

  // Unreachable outranks everything: a controller that is not answering is not "degraded because
  // the stream is down" — the stream is down because the controller is gone.
  it('reports unreachable even when the stream is also down', () => {
    streamConnected.value = false
    recordProbeFailure('timeout', 2_000)

    expect(connectionState.value).toBe('unreachable')
    expect(streamDegraded.value).toBe(false)
  })

  // Only a call that succeeded ends the unreachable verdict. A failed one is not evidence of life:
  // behind a reverse proxy a dead controller answers every request with 502, and letting that clear
  // the verdict would hide an outage behind "live updates paused".
  it('stays unreachable while later requests keep failing', () => {
    recordProbeFailure('HTTP 503', 2_000)
    recordRestError(2_100)

    expect(connectionState.value).toBe('unreachable')

    recordRestSuccess(2_500)

    expect(connectionState.value).toBe('connected')
  })

  // A response only the controller could have produced — a 4xx, or a 5xx carrying its envelope —
  // ends the unreachable verdict. Whether it also degrades is the classifier's call: the
  // controller's own internal_error does.
  it('is reachable but degraded once the controller answers with its own failure', () => {
    recordProbeFailure('HTTP 503', 2_000)
    recordRestAnswered()
    recordRestError(2_100)

    expect(connectionState.value).toBe('degraded')
  })

  // A missing workload, or an agent that refused an action, is an answer and not a health problem:
  // the console is connected again, with nothing to degrade it.
  it('is connected once the controller answers with a refusal that does not degrade', () => {
    recordProbeFailure('HTTP 503', 2_000)
    recordRestAnswered()

    expect(connectionState.value).toBe('connected')
  })
})

// QA-104: a page that has not opened its stream yet has lost nothing, so the first moments of a load
// do not flash Degraded. The grace ends at the first connect, the first failure, or after 3 s.
describe('connectionState before the stream first connects', () => {
  beforeEach(() => {
    reset()
    vi.useFakeTimers()
    __resetStreamGrace()
    streamConnected.value = false
    beginStreamGrace()
  })

  afterEach(() => {
    vi.useRealTimers()
    __resetStreamGrace()
  })

  it('stays connected inside the grace', () => {
    vi.advanceTimersByTime(2_999)

    expect(connectionState.value).toBe('connected')
    expect(streamDegraded.value).toBe(false)
  })

  it('degrades as soon as the first attempt fails', () => {
    isReconnecting.value = true

    expect(connectionState.value).toBe('degraded')
    expect(streamDegraded.value).toBe(true)
  })

  it('degrades once 3 s pass with no connect', () => {
    vi.advanceTimersByTime(3_000)

    expect(connectionState.value).toBe('degraded')
    expect(streamDegraded.value).toBe(true)
  })

  it('reads a drop after a connect as degraded at once', () => {
    streamConnected.value = true
    expect(connectionState.value).toBe('connected')

    streamConnected.value = false
    isReconnecting.value = true

    expect(connectionState.value).toBe('degraded')
  })

  it('is begun once per page load', () => {
    vi.advanceTimersByTime(3_000)
    beginStreamGrace()

    expect(connectionState.value).toBe('degraded')
  })
})

describe('connectionState while a sign-in is needed', () => {
  beforeEach(reset)

  it('is unauthenticated, ranked above degraded and below unreachable', () => {
    streamConnected.value = false
    recordAuthRequired('basic')

    expect(connectionState.value).toBe('unauthenticated')
    expect(isAuthRequired.value).toBe(true)
    expect(authScheme.value).toBe('basic')
    expect(streamDegraded.value).toBe(false)

    recordProbeFailure('timeout', 2_000)

    expect(connectionState.value).toBe('unreachable')
  })

  // A 200 on some endpoint proves the controller answered, not who it answered for: only session
  // recovery, which asks /api/me, may end the state.
  it.each([
    ['a REST success', () => recordRestSuccess()],
    ['a probe success', () => recordProbeSuccess(true)],
  ])('asks for session recovery on %s and does not clear the flag', (_name, succeed) => {
    const recover = vi.fn()
    registerSessionRecovery(recover)
    recordAuthRequired('proxy')

    succeed()

    expect(recover).toHaveBeenCalledTimes(1)
    expect(isAuthRequired.value).toBe(true)
    expect(connectionState.value).toBe('unauthenticated')
  })

  it('asks for nothing while signed in', () => {
    const recover = vi.fn()
    registerSessionRecovery(recover)

    recordRestSuccess()

    expect(recover).not.toHaveBeenCalled()
  })
})
