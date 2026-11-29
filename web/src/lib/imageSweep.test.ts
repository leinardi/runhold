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


import { describe, expect, it } from 'vitest'
import type { ImageCheckSummary } from '@/api/images'
import { sweepCounts } from './imageSweep'

type Result = ImageCheckSummary['results'][number]

const result = (imageRef: string, updateState: Result['updateState'], serviceId = imageRef): Result => ({
  serviceId, serviceName: serviceId, imageRef, updateState, policySource: 'default',
})

function summary(results: Result[]): ImageCheckSummary {
  // The controller's own counters: authFailed is only the credential refusals.
  return { checked: results.length, current: 0, updateAvailable: 0, authFailed: 0, pinned: 0, monitor: 0, results }
}

describe('sweepCounts, Q-3', () => {
  it('counts an unreachable registry as failed, not only a refused credential', () => {
    const counts = sweepCounts(summary([
      result('registry/a:1', 'registry-error'),
      result('registry/b:1', 'auth-failed'),
      result('registry/c:1', 'forbidden'),
      result('registry/d:1', 'current'),
    ]))

    expect(counts).toEqual({ images: 4, updates: 0, failed: 3 })
  })

  it('counts an image once however many workloads run it', () => {
    const counts = sweepCounts(summary([
      result('nginx:latest', 'update-available', 'svc-1'),
      result('nginx:latest', 'update-available', 'svc-2'),
      result('redis:7', 'major-available'),
      result('postgres:16', 'pinned'),
    ]))

    expect(counts).toEqual({ images: 3, updates: 2, failed: 0 })
  })
})
