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

import type { Container } from '@/api/containers'

export type ContainerStatus = 'running' | 'failed' | 'pending' | 'paused' | 'shutdown' | 'starting' | 'restarting' | 'complete'

// The badge a container card shows for the Engine's raw state. Shared with the Containers page's
// attention sort so a card's position always agrees with the badge it renders.
//
// An exited container reads complete only when its exit code says it finished cleanly; a non-zero
// code, or one no agent has reported, stays failed, because unknown is not success. A created
// container that carries an error or a non-zero code is one whose start failed, not one waiting to
// be started.
// fallow-ignore-next-line complexity
export function containerStatus(container: Pick<Container, 'status' | 'exitCode' | 'error'>): ContainerStatus {
  const s = container.status.toLowerCase()
  if (s === 'running') return 'running'
  if (s === 'exited') return container.exitCode === 0 ? 'complete' : 'failed'
  if (s === 'dead') return 'failed'
  if (s === 'created' && startFailed(container)) return 'failed'
  if (s === 'paused') return 'paused'
  if (s === 'restarting') return 'restarting'

  return 'pending'
}

function startFailed(container: Pick<Container, 'exitCode' | 'error'>): boolean {
  return !!container.error || (container.exitCode != null && container.exitCode !== 0)
}
