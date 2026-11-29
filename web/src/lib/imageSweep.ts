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


import type { ImageCheckSummary } from '@/api/images'

type UpdateState = ImageCheckSummary['results'][number]['updateState']

const UPDATE_STATES: readonly UpdateState[] = ['update-available', 'major-available']

// Every state in which the registry was not read to an answer: refused, unreachable, mismatched,
// no credential, or a running digest that could not be read, so nothing was compared.
const FAILED_STATES: readonly UpdateState[] = [
  'auth-failed', 'forbidden', 'registry-error', 'manifest-mismatch', 'no-credential', 'unknown',
]

/**
 * What a full image check found, counted in images (Q-3). The sweep's own counters are not: they
 * count one result per service or container, and its authFailed is only the credential refusals,
 * so an unreachable registry would read as nothing failed. An image is counted once however many
 * workloads run it, with an update or failed if any of its results is.
 */
export function sweepCounts(summary: ImageCheckSummary): { images: number; updates: number; failed: number } {
  const refsIn = (states?: readonly UpdateState[]) => new Set(
    summary.results.filter((result) => !states || states.includes(result.updateState)).map((result) => result.imageRef),
  ).size

  return { images: refsIn(), updates: refsIn(UPDATE_STATES), failed: refsIn(FAILED_STATES) }
}
