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

export function listTerminalSessionsData(): { items: TerminalSession[]; total: number } {
  const hosts = ALL_CONTAINERS.slice(0, 2)
  if (hosts.length < 2) return { items: [], total: 0 }

  const items: TerminalSession[] = [
    {
      sessionId: '4f1c0a2e-9d3b-4c77-8f21-0a1b2c3d4e5f',
      containerId: hosts[0].containerId,
      containerName: hosts[0].name,
      nodeId: hosts[0].nodeId ?? '',
      agentId: hosts[0].agentId ?? '',
      owner: { source: 'demo', actor: 'roberto' },
      shell: '/bin/bash',
      state: 'attached',
      startedAt: relativeToISO('-18m'),
      lastInputAt: relativeToISO('-40s'),
      attachedAt: relativeToISO('-18m'),
      attachCount: 1,
    },
    {
      sessionId: '7b2d5e14-3c86-4a90-9e55-6f7a8b9c0d1e',
      containerId: hosts[1].containerId,
      containerName: hosts[1].name,
      nodeId: hosts[1].nodeId ?? '',
      agentId: hosts[1].agentId ?? '',
      owner: { source: 'demo', actor: 'roberto' },
      shell: '/bin/sh',
      state: 'detached',
      startedAt: relativeToISO('-2h'),
      lastInputAt: relativeToISO('-26m'),
      attachedAt: relativeToISO('-52m'),
      detachedAt: relativeToISO('-26m'),
      attachCount: 3,
    },
  ]

  return { items, total: items.length }
}
