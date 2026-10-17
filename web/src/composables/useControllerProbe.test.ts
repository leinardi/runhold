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
import { defineComponent } from 'vue'
import { mount } from '@vue/test-utils'

import { ApiError } from '@/api/errors'
import { controllerStatus, refreshControllerStatus, useControllerProbe } from './useControllerProbe'
import {
  connectionState,
  controllerHealthy,
  heartbeatDeadlineMs,
  recordRestAnswered,
  recordRestError,
  recordRestSuccess,
  streamConnected,
} from './useConnectionState'

const getControllerStatus = vi.hoisted(() => vi.fn())

vi.mock('./useConnectionState', async (importOriginal) => {
  const actual = await importOriginal<typeof import('./useConnectionState')>()

  return {
    ...actual,
    recordRestAnswered: vi.fn(actual.recordRestAnswered),
    recordRestError: vi.fn(actual.recordRestError),
  }
})

vi.mock('@/api/server', () => ({ getControllerStatus }))

function healthyStatus(heartbeatSeconds = 15) {
  return {
    version: 'devel',
    startedAt: '2026-09-03T10:00:00Z',
    uptimeSeconds: 60,
    db: { ok: true },
    agents: { total: 1, online: 1, degraded: 0, offline: 0, revoked: 0 },
    lastScan: null,
    auditSinks: [],
    stream: { heartbeatIntervalSeconds: heartbeatSeconds },
  }
}

function mountProbe() {
  return mount(defineComponent({
    setup() {
      useControllerProbe()
    },
    template: '<div/>',
  }))
}

// The probe schedules itself, so a test asserts on the delay it asked for rather than waiting it
// out. flush lets the in-flight promise settle before that delay is inspected.
async function flush(): Promise<void> {
  await Promise.resolve()
  await Promise.resolve()
  await Promise.resolve()
}

function scheduledDelays(spy: { mock: { calls: unknown[][] } }): number[] {
  return spy.mock.calls.map(call => call[1] as number)
}

describe('useControllerProbe', () => {
  let timeoutSpy: ReturnType<typeof vi.spyOn>

  beforeEach(() => {
    vi.useFakeTimers()
    getControllerStatus.mockReset().mockResolvedValue(healthyStatus())
    streamConnected.value = true
    controllerHealthy.value = true
    recordRestSuccess(1_000)
    timeoutSpy = vi.spyOn(globalThis, 'setTimeout')
  })

  afterEach(() => {
    timeoutSpy.mockRestore()
    vi.useRealTimers()
  })

  // An agent that enrolled seconds after page load must not wait out the healthy interval.
  it('asks again on demand, with the fresh answer replacing the old one', async () => {
    getControllerStatus.mockResolvedValue({ ...healthyStatus(), agents: { total: 0, online: 0, degraded: 0, offline: 0, revoked: 0 } })
    const wrapper = mountProbe()
    await flush()

    expect(controllerStatus.value?.agents?.total).toBe(0)

    getControllerStatus.mockResolvedValue(healthyStatus())
    refreshControllerStatus()
    await flush()

    expect(getControllerStatus).toHaveBeenCalledTimes(2)
    expect(controllerStatus.value?.agents?.total).toBe(1)

    wrapper.unmount()
    refreshControllerStatus()
    expect(getControllerStatus).toHaveBeenCalledTimes(2)
  })

  it('asks on mount, keeps the answer and reports the controller healthy', async () => {
    const wrapper = mountProbe()
    await flush()

    expect(getControllerStatus).toHaveBeenCalledTimes(1)
    expect(connectionState.value).toBe('connected')
    // The popover renders this body rather than fetching its own, so storing it is the contract.
    expect(controllerStatus.value?.version).toBe('devel')

    wrapper.unmount()
  })

  // Readings from a controller nobody can reach are not current readings. Keeping them would put
  // "database: answering" under a dot that says the controller is gone.
  it('drops the last answer once the controller stops answering', async () => {
    const wrapper = mountProbe()
    await flush()

    expect(controllerStatus.value).not.toBeNull()

    getControllerStatus.mockRejectedValue(new Error('Failed to fetch'))

    await vi.advanceTimersByTimeAsync(60_000)
    await flush()

    expect(connectionState.value).toBe('unreachable')
    expect(controllerStatus.value).toBeNull()

    wrapper.unmount()
  })

  // The controller states its own beat interval, so the console's idea of "overdue" follows the
  // server rather than a constant that would drift from it.
  it('takes the heartbeat interval from the controller', async () => {
    getControllerStatus.mockResolvedValue(healthyStatus(30))

    const wrapper = mountProbe()
    await flush()

    expect(heartbeatDeadlineMs()).toBe(2 * 30_000 + 5_000)

    wrapper.unmount()
  })

  // Sixty seconds while everything is fine, ten while something already looks wrong: the faster
  // poll is what an operator watching a reconnect expects, and the slower one is what keeps a
  // healthy console from talking to itself all day.
  it('polls slowly while healthy and quickly while the stream is down', async () => {
    const wrapper = mountProbe()
    await flush()

    expect(scheduledDelays(timeoutSpy)).toContain(60_000)

    streamConnected.value = false
    timeoutSpy.mockClear()

    await vi.advanceTimersByTimeAsync(60_000)
    await flush()

    expect(scheduledDelays(timeoutSpy)).toContain(10_000)

    wrapper.unmount()
  })

  it('reports the controller degraded when it says its database is down', async () => {
    getControllerStatus.mockResolvedValue({ ...healthyStatus(), db: { ok: false, error: 'timeout' } })

    const wrapper = mountProbe()
    await flush()

    expect(connectionState.value).toBe('degraded')

    wrapper.unmount()
  })

  it('reports the controller degraded when an audit sink is failing', async () => {
    getControllerStatus.mockResolvedValue({
      ...healthyStatus(),
      auditSinks: [{ type: 'webhook', target: 'https://example', healthy: false }],
    })

    const wrapper = mountProbe()
    await flush()

    expect(connectionState.value).toBe('degraded')

    wrapper.unmount()
  })

  it('marks the controller unreachable when the probe fails outright', async () => {
    getControllerStatus.mockRejectedValue(new Error('Failed to fetch'))

    const wrapper = mountProbe()
    await flush()

    expect(connectionState.value).toBe('unreachable')

    wrapper.unmount()
  })

  // A controller that accepts the connection and never answers looks healthy to everything else.
  // The timeout is the only thing that catches it, so an aborted-by-timeout probe must not be
  // mistaken for the composable cancelling its own request.
  it('marks the controller unreachable when the probe times out', async () => {
    getControllerStatus.mockImplementation((signal: AbortSignal) => new Promise((_resolve, reject) => {
      signal.addEventListener('abort', () => reject(new DOMException('aborted', 'AbortError')))
    }))

    const wrapper = mountProbe()
    await flush()

    await vi.advanceTimersByTimeAsync(5_000)
    await flush()

    expect(connectionState.value).toBe('unreachable')

    wrapper.unmount()
  })

  // An HTTP failure reaches the probe already classified and recorded by the client, once. The
  // probe adds only its own column: a request that got no health answer degrades the console, a
  // response with no controller envelope is no answer at all, and the rest adds nothing.
  it.each<[string, ApiError, string, number]>([
    ['a 401', new ApiError(401, 'unauthorized', 'sign in'), 'connected', 0],
    ['a 403', new ApiError(403, 'forbidden', 'nope'), 'degraded', 1],
    ['a 404', new ApiError(404, 'not_found', 'nope'), 'degraded', 1],
    ['the controller\'s internal_error', new ApiError(500, 'internal_error', 'boom'), 'connected', 0],
    ['an agent code', new ApiError(502, 'no_agent', 'no agent'), 'degraded', 1],
    ['an unknown structured code', new ApiError(500, 'some_future_code', 'new'), 'degraded', 1],
    ['an unstructured 5xx', new ApiError(503, '503', 'Service Unavailable', undefined, 'unstructured'), 'unreachable', 0],
  ])('adds the probe column for %s, without recording the response again', async (_name, err, state, errors) => {
    vi.mocked(recordRestAnswered).mockClear()
    vi.mocked(recordRestError).mockClear()
    getControllerStatus.mockRejectedValue(err)

    const wrapper = mountProbe()
    await flush()

    expect(connectionState.value).toBe(state)
    expect(recordRestAnswered).not.toHaveBeenCalled()
    expect(recordRestError).toHaveBeenCalledTimes(errors)

    wrapper.unmount()
  })

  // A controller that answered keeps its last readings; one that did not answer loses them.
  it('keeps the last answer on a structured failure and drops it on an unstructured one', async () => {
    const wrapper = mountProbe()
    await flush()

    getControllerStatus.mockRejectedValue(new ApiError(502, 'no_agent', 'no agent'))
    refreshControllerStatus()
    await flush()

    expect(controllerStatus.value).not.toBeNull()

    getControllerStatus.mockRejectedValue(new ApiError(502, '502', 'Bad Gateway', undefined, 'unstructured'))
    refreshControllerStatus()
    await flush()

    expect(controllerStatus.value).toBeNull()

    wrapper.unmount()
  })

  // A hidden tab is describing a window nobody is reading, and the answer is stale by the time it
  // is looked at.
  it('stops polling while the tab is hidden and asks again on return', async () => {
    const wrapper = mountProbe()
    await flush()

    const hidden = vi.spyOn(document, 'hidden', 'get').mockReturnValue(true)
    document.dispatchEvent(new Event('visibilitychange'))

    await vi.advanceTimersByTimeAsync(120_000)
    await flush()

    expect(getControllerStatus).toHaveBeenCalledTimes(1)

    hidden.mockReturnValue(false)
    document.dispatchEvent(new Event('visibilitychange'))
    await flush()

    expect(getControllerStatus).toHaveBeenCalledTimes(2)

    hidden.mockRestore()
    wrapper.unmount()
  })

  it('stops asking once unmounted', async () => {
    const wrapper = mountProbe()
    await flush()

    wrapper.unmount()
    getControllerStatus.mockClear()

    await vi.advanceTimersByTimeAsync(180_000)
    await flush()

    expect(getControllerStatus).not.toHaveBeenCalled()
  })
})
