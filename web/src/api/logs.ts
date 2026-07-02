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

export function stopLogStream(streamId: string): Promise<void> {
  return apiFetch<void>(`/api/streams/${streamId}`, { method: 'DELETE' })
}
