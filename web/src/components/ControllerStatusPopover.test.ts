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

import { beforeEach, describe, expect, it, vi } from 'vitest'
import { ref } from 'vue'
import { mount } from '@vue/test-utils'

import ControllerStatusPopover from './ControllerStatusPopover.vue'
import { makeTestI18n } from '@/test/i18n'

const statusData = vi.hoisted(() => ({ value: null as unknown }))
const connection = vi.hoisted(() => ({
  connectionState: 'connected' as 'connected' | 'degraded' | 'unreachable',
  streamConnected: true,
  isReconnecting: false,
  lastHeartbeatAt: null as number | null,
  retryAt: null as number | null,
  retryAttempt: 0,
}))

// The popover renders the probe's last answer rather than polling itself, so the probe's shared
// state is what a test drives.
vi.mock('@/composables/useControllerProbe', () => ({
  get controllerStatus() {
    return ref(statusData.value)
  },
}))

vi.mock('@/composables/useConnectionState', () => ({
  useConnectionState: () => ({
    connectionState: ref(connection.connectionState),
    streamConnected: ref(connection.streamConnected),
    isReconnecting: ref(connection.isReconnecting),
    lastHeartbeatAt: ref(connection.lastHeartbeatAt),
    retryAt: ref(connection.retryAt),
    retryAttempt: ref(connection.retryAttempt),
  }),
}))

vi.mock('@/composables/useTimeFormat', () => ({
  useRelativeTime: (source: () => number | null) => ref(source() === null ? null : '2m ago'),
}))

function healthyStatus() {
  return {
    version: 'v0.7.0',
    startedAt: '2026-09-03T09:00:00Z',
    uptimeSeconds: 7_200,
    db: { ok: true, latencyMs: 1.25 },
    agents: { total: 4, online: 2, degraded: 1, offline: 1, revoked: 0 },
    lastScan: { runId: 'run-1', status: 'ok', finishedAt: '2026-09-03T10:58:00Z' },
    auditSinks: [{ type: 'webhook', target: 'https://example', healthy: true }],
    stream: { heartbeatIntervalSeconds: 15 },
  }
}

function mountPopover() {
  return mount(ControllerStatusPopover, {
    props: { freshness: '3m ago' },
    global: { plugins: [makeTestI18n()], stubs: { RetryCountdown: true } },
  })
}

describe('ControllerStatusPopover', () => {
  beforeEach(() => {
    statusData.value = healthyStatus()
    connection.connectionState = 'connected'
    connection.streamConnected = true
    connection.isReconnecting = false
    connection.lastHeartbeatAt = 1_000
    connection.retryAt = null
    connection.retryAttempt = 0
  })

  it('states the five things the health dot is derived from', () => {
    const text = mountPopover().text()

    expect(text).toContain('Controller readiness')
    expect(text).toContain('Event stream')
    expect(text).toContain('Cached data')
    expect(text).toContain('Agents')
    expect(text).toContain('Last image scan')
  })

  // "none configured" read as an alarm: the audit log itself is always written, to the database.
  it('reads an empty sink list as the database alone, not as a missing audit log', () => {
    statusData.value = { ...healthyStatus(), auditSinks: [] }

    expect(mountPopover().text()).toContain('database only (no external sinks)')
  })

  // The scan run's status in the console's own words, and as sent when it is one it does not know.
  it.each([
    ['partial', 'partial ·'],
    ['completed', 'completed ·'],
    ['something-new', 'something-new ·'],
  ])('states a %s scan in the console\'s words', (scanStatus, expected) => {
    statusData.value = { ...healthyStatus(), lastScan: { runId: 'run-1', status: scanStatus, finishedAt: '2026-09-03T10:58:00Z' } }

    expect(mountPopover().text()).toContain(expected)
  })

  it('reports the database, version and uptime', () => {
    const text = mountPopover().text()

    // One decimal: a millisecond figure this precise is a latency reading, not a benchmark.
    expect(text).toContain('1.3 ms')
    expect(text).toContain('v0.7.0')
    expect(text).toContain('2h')
  })

  it('names a failing audit sink instead of a count', () => {
    statusData.value = {
      ...healthyStatus(),
      auditSinks: [
        { type: 'webhook', target: 'https://example', healthy: false },
        { type: 'file', target: '/var/log/runhold', healthy: true },
      ],
    }

    expect(mountPopover().text()).toContain('failing: webhook')
  })

  it('says the database is not answering, with the class the controller reported', () => {
    statusData.value = { ...healthyStatus(), db: { ok: false, error: 'timeout' } }

    expect(mountPopover().text()).toContain('not answering (timeout)')
  })

  // The popover exists to separate a paused stream from a controller that is gone, so it states
  // the stream's own state rather than the console's verdict.
  it('reports the stream separately from the controller', () => {
    connection.streamConnected = false
    connection.connectionState = 'degraded'

    expect(mountPopover().text()).toContain('paused')
  })

  it('shows the retry countdown while the stream is backing off', () => {
    connection.retryAt = Date.now() + 4_000
    connection.retryAttempt = 3

    expect(mountPopover().findComponent({ name: 'RetryCountdown' }).exists()).toBe(true)
  })

  it('shows the freshness it was handed rather than computing its own', () => {
    expect(mountPopover().text()).toContain('Updated 3m ago')
  })

  // navigation.md: the popover reports counts and never restates which agent is offline. That is
  // the Nodes page's answer, and a second list here would go stale on its own.
  it('counts agents without naming any', () => {
    const text = mountPopover().text()

    expect(text).toContain('2 online')
    expect(text).toContain('1 offline')
    expect(text).not.toContain('castor')
    // The counts and the "unavailable" fallback are two branches of one condition: a popover that
    // printed both would be answering its own question twice, in opposite directions.
    expect(text).not.toContain('Counts unavailable')
  })

  // A revoked agent has left the fleet the counts above describe, so the total drops by one. The
  // line says where it went; without it the number would simply shrink with no explanation.
  it('reports revoked agents on their own line, and only when there are any', () => {
    expect(mountPopover().text()).not.toContain('revoked')

    statusData.value = {
      ...healthyStatus(),
      agents: { total: 3, online: 2, degraded: 1, offline: 0, revoked: 1 },
    }

    const lines = mountPopover().findAll('.ctrl-pop__line').map((line) => line.text())

    expect(lines).toContain('1 revoked, outside the counts above')
    expect(lines).not.toContain('Counts unavailable')
  })

  it('says the counts are unavailable rather than showing zeros', () => {
    statusData.value = { ...healthyStatus(), agents: null }

    const text = mountPopover().text()

    expect(text).toContain('Counts unavailable')
    expect(text).not.toContain('0 online')
  })

  it('says no scan has run rather than leaving the section blank', () => {
    statusData.value = { ...healthyStatus(), lastScan: null }

    expect(mountPopover().text()).toContain('No scan has run yet')
  })

  // With no answer from the controller, absence is unknown rather than "none" or "never".
  it('does not claim no sinks or no scan when there is no status at all', () => {
    statusData.value = null

    const text = mountPopover().text()

    expect(text).not.toContain('no external sinks')
    expect(text).not.toContain('No scan has run yet')
  })
})
