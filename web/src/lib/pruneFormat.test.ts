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

import { describe, it, expect } from 'vitest'
import { formatBytes, aggregatePruneResult, pruneBlastHeadline, prunePolicyNote, formatPruneResultDetail } from './pruneFormat'
import type { MaintenanceRun, TargetResult } from '@/api/maintenance'

describe('formatBytes', () => {
  it('renders sub-1000 counts as bytes', () => {
    expect(formatBytes(999)).toBe('999 B')
  })

  it('renders KB/MB/GB with one decimal, matching internal/maintenance/prune.go formatBytes', () => {
    expect(formatBytes(1500)).toBe('1.5 KB')
    expect(formatBytes(4_700_000_000)).toBe('4.7 GB')
    expect(formatBytes(5_000_000_000_000)).toBe('5.0 TB')
  })
})

describe('aggregatePruneResult', () => {
  it('sums per-category counts, bytes, and protected-skips across targets', () => {
    const targets = [
      { prune: { containers: { count: 3, spaceReclaimed: 100, protectedSkipped: 1 } } },
      { prune: { containers: { count: 2, spaceReclaimed: 50 }, images: { count: 5, spaceReclaimed: 200 } } },
      { prune: undefined },
    ] as unknown as TargetResult[]

    expect(aggregatePruneResult(targets)).toEqual({
      containers: { count: 5, spaceReclaimed: 150, protectedSkipped: 1 },
      images: { count: 5, spaceReclaimed: 200, protectedSkipped: 0 },
    })
  })
})

describe('pruneBlastHeadline', () => {
  function run(targets: unknown[]): MaintenanceRun {
    return { targets } as unknown as MaintenanceRun
  }

  it('names categories, nodes, total reclaimable, and offline skips', () => {
    const headline = pruneBlastHeadline(run([
      { service: 'castor', result: 'would_prune', prune: { containers: { count: 3, spaceReclaimed: 400_000_000 } } },
      { service: 'helios', result: 'failed', detail: 'agent offline' },
    ]))
    expect(headline).toBe('Would delete 3 stopped containers across castor · ~400.0 MB reclaimable · helios skipped: agent offline')
  })

  it('reports nothing to prune when no target has anything to remove', () => {
    const headline = pruneBlastHeadline(run([{ service: 'castor', result: 'would_prune' }]))
    expect(headline).toBe('Nothing to prune on any targeted node.')
  })
})

describe('prunePolicyNote', () => {
  it('formats age filter, volumes, and image scope', () => {
    expect(prunePolicyNote({ until: '168h', containers: true, networks: true, images: true, buildCache: true, allImages: false, volumes: false }))
      .toBe('Policy: only objects unused ≥ 168h · named volumes excluded · dangling images only')
  })

  it('falls back to no-age-filter and inclusive wording', () => {
    expect(prunePolicyNote({ containers: true, networks: true, images: true, buildCache: true, allImages: true, volumes: true }))
      .toBe('Policy: only objects no age filter · named volumes included · all unused images')
  })
})

describe('formatPruneResultDetail', () => {
  it('joins per-category counts and sizes, short-labeled like the backend', () => {
    expect(formatPruneResultDetail({
      containers: { count: 3, spaceReclaimed: 400_000_000 },
      images: { count: 5, spaceReclaimed: 4_700_000_000, protectedSkipped: 2 },
    })).toBe('containers: 3 (400.0 MB); images: 5 (4.7 GB), 2 protected skipped')
  })

  it('reports nothing to prune when the result is empty', () => {
    expect(formatPruneResultDetail(undefined)).toBe('nothing to prune')
  })
})
