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

import { apiFetch } from './client'
import type { components } from './types.gen'
export type { LogLine } from './logEvents'

interface LogStreamStarted {
  streamId: string
}

export type LogsStartOptions = components['schemas']['LogsStartOptions']
export type AgentLogsStartOptions = components['schemas']['AgentLogsStartOptions']

export function startServiceLogs(serviceId: string, options?: LogsStartOptions): Promise<LogStreamStarted> {
  return apiFetch<LogStreamStarted>(`/api/services/${serviceId}/logs`, {
    method: 'POST',
    body: options ? JSON.stringify(options) : undefined,
  })
}

export function startContainerLogs(containerId: string, options?: LogsStartOptions): Promise<LogStreamStarted> {
  return apiFetch<LogStreamStarted>(`/api/containers/${containerId}/logs`, {
    method: 'POST',
    body: options ? JSON.stringify(options) : undefined,
  })
}

// The agent's own log output: the lines it retains, then (following) every new one.
export function startAgentLogs(agentId: string, options?: AgentLogsStartOptions): Promise<LogStreamStarted> {
  return apiFetch<LogStreamStarted>(`/api/agents/${agentId}/logs`, {
    method: 'POST',
    body: options ? JSON.stringify(options) : undefined,
  })
}

// keepalive lets the stop outlive the page: it is how a stream is stopped from pagehide, when the
// browser is about to discard everything else in flight.
export function stopLogStream(streamId: string, options: { keepalive?: boolean } = {}): Promise<void> {
  return apiFetch<void>(`/api/streams/${streamId}`, { method: 'DELETE', keepalive: options.keepalive })
}

// Streams of an agent's own logs are leased: the controller reclaims one nobody renews, so a
// browser that vanished without stopping it cannot hold one of the agent's few slots for good.
export function renewLogStream(streamId: string): Promise<void> {
  return apiFetch<void>(`/api/streams/${streamId}/keepalive`, { method: 'POST' })
}
