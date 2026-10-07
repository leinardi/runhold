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

import { relativeToISO } from '../time'
import type { TerminalSession } from './mappers'
import { ALL_CONTAINERS } from './indexes'

// The prototype's two sessions (Settings.jsx TERMINAL_SESSIONS), on the same containers, so both
// sides list the same rows.
const SESSION_CONTAINERS = ['media-jellyfin-1', 'open-speed-test']

export function listTerminalSessionsData(): { items: TerminalSession[]; total: number } {
  const [attached, detached] = SESSION_CONTAINERS.map(name => ALL_CONTAINERS.find(c => c.name === name))
  if (!attached || !detached) return { items: [], total: 0 }

  const items: TerminalSession[] = [
    {
      sessionId: '4f1c0a2e-9d3b-4c77-8f21-0a1b2c3d4e5f',
      containerId: attached.containerId,
      containerName: attached.name,
      nodeId: attached.nodeId ?? '',
      agentId: attached.agentId ?? '',
      owner: { source: 'demo', actor: 'roberto' },
      shell: '/bin/bash',
      state: 'attached',
      startedAt: relativeToISO('18m ago'),
      lastInputAt: relativeToISO('40s ago'),
      attachedAt: relativeToISO('18m ago'),
      attachCount: 1,
    },
    {
      sessionId: '7b2d5e14-3c86-4a90-9e55-6f7a8b9c0d1e',
      containerId: detached.containerId,
      containerName: detached.name,
      nodeId: detached.nodeId ?? '',
      agentId: detached.agentId ?? '',
      owner: { source: 'demo', actor: 'roberto' },
      shell: '/bin/sh',
      state: 'detached',
      startedAt: relativeToISO('2h ago'),
      lastInputAt: relativeToISO('26m ago'),
      attachedAt: relativeToISO('52m ago'),
      detachedAt: relativeToISO('26m ago'),
      attachCount: 3,
    },
  ]

  return { items, total: items.length }
}
