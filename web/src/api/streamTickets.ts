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

export type StreamTicketRequest = components['schemas']['StreamTicketRequest']
export type StreamTicket = components['schemas']['StreamTicket']

// A WebSocket handshake cannot carry an Authorization header, and a long-lived credential must
// never travel in a URL. So every socket is opened with a single-use ticket fetched over an
// ordinary authenticated request just before it, and a reconnect always fetches a new one: a
// ticket works once and lives about 30 seconds.
export function createStreamTicket(request: StreamTicketRequest): Promise<StreamTicket> {
  return apiFetch<StreamTicket>('/api/stream/tickets', {
    method: 'POST',
    body: JSON.stringify(request),
  })
}

// The ws:// or wss:// URL of path on this origin, with the ticket appended to query.
export function streamUrl(path: string, ticket: string, query: URLSearchParams = new URLSearchParams()): string {
  const protocol = window.location.protocol === 'https:' ? 'wss' : 'ws'
  const params = new URLSearchParams(query)
  params.set('ticket', ticket)
  return `${protocol}://${window.location.host}${path}?${params.toString()}`
}
