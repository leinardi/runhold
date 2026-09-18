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

/**
 * Returns true when the agent associated with a node cannot serve Docker
 * operations — either because it is offline (WS disconnected) or degraded
 * (WS connected but Docker daemon unreachable on the agent host).
 */
export function isAgentUnreachable(status: string | null | undefined): boolean {
  return status === 'offline' || status === 'degraded'
}

/**
 * Returns true when the agent can stream its own logs. That needs only its WebSocket session, so a
 * degraded agent (Docker unreachable) still can; an offline one — or one whose status is not known —
 * cannot. The one predicate Node Detail's button and the node runtime drawer both answer with.
 */
export function agentServesOwnLogs(status: string | null | undefined): boolean {
  return status === 'online' || status === 'degraded'
}
