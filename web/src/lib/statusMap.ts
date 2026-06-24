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

export type Status =
  | 'running'
  | 'restarting'
  | 'pending'
  | 'paused'
  | 'update-paused'
  | 'failed'
  | 'complete'
  | 'shutdown'
  | 'starting'
  | 'healthy'
  | 'exited'
  | 'rejected'
  | 'updating'

const KNOWN: Status[] = [
  'running',
  'restarting',
  'pending',
  'paused',
  'update-paused',
  'failed',
  'complete',
  'shutdown',
  'starting',
  'healthy',
  'exited',
  'rejected',
  'updating',
]

// fallow-ignore-next-line unused-export complexity
export function toStatus(raw: string | null | undefined): Status {
  if (!raw) return 'pending'
  const s = raw.toLowerCase()
  if ((KNOWN as string[]).includes(s)) return s as Status
  if (s === 'created') return 'starting'
  if (s === 'dead' || s === 'removing') return 'shutdown'
  if (s === 'allocated' || s === 'assigned' || s === 'accepted' || s === 'preparing' || s === 'ready') return 'pending'
  return 'pending'
}
