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

import type { Service } from '@/api/services'

// TODO: extend openapi.yaml enum when backend ships update-paused (v0.4)
export type ServiceStatus = 'running' | 'pending' | 'failed' | 'paused' | 'update-paused'

export function isActiveRollback(service: Pick<Service, 'flags' | 'forensics'>): boolean {
  const phase = service.forensics?.rollbackPhase
  return Boolean(service.flags?.includes('rollback-detected') && (phase === 'started' || phase === 'paused'))
}

// fallow-ignore-next-line complexity
export function serviceStatus(service: Pick<Service, 'replicasRunning' | 'replicasDesired'>): ServiceStatus {
  const r = service.replicasRunning ?? 0
  const d = service.replicasDesired ?? 0
  if (d === 0) return 'paused'
  if (r === d) return 'running'
  if (r === 0) return 'failed'
  return 'pending'
}
