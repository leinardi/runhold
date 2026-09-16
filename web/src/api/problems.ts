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

export type Problem = components['schemas']['Problem']
export type ProblemKind = Problem['kind']

// Every kind the API declares, in the projection's rank order. Tests iterate this rather than a
// hand-copied list, because a hand-copied list is how a kind was once removed with no test failing.
// The satisfies clause rejects a kind the API does not declare; KIND_COVERAGE rejects a missing one.
export const PROBLEM_KINDS = [
  'replica_deficit',
  'rollback_active',
  'task_failed',
  'container_unhealthy',
  'container_restarting',
  'node_disk_pressure',
  'agent_offline',
  'agent_degraded',
  'image_refresh_failed',
  'registry_auth_failed',
  'registry_check_failed',
  'prune_failed',
] as const satisfies readonly ProblemKind[]

const KIND_COVERAGE: Record<ProblemKind, true> = Object.fromEntries(
  PROBLEM_KINDS.map((kind) => [kind, true]),
) as Record<(typeof PROBLEM_KINDS)[number], true>
void KIND_COVERAGE

export interface ListProblemsResponse {
  items: Problem[]
  total: number
}

export const problemKeys = {
  all: ['problems'] as const,
  list: () => [...problemKeys.all, 'list'] as const,
}

export function listProblems(signal?: AbortSignal): Promise<ListProblemsResponse> {
  return apiFetch<ListProblemsResponse>('/api/problems', { signal })
}
