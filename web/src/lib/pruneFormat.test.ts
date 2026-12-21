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
import { formatBytes, aggregatePruneResult, formatPruneResultDetail } from './pruneFormat'
import type { TargetResult } from '@/api/maintenance'
import { appT } from '@/test/i18n'
import { inLocale } from '@/test/inLocale'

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

describe('formatPruneResultDetail', () => {
  it('joins per-category counts and sizes, short-labeled', () => {
    expect(formatPruneResultDetail(appT, {
      containers: { count: 3, spaceReclaimed: 400_000_000 },
      images: { count: 5, spaceReclaimed: 4_700_000_000, protectedSkipped: 2 },
    })).toBe('containers: 3 (400.0 MB); images: 5 (4.7 GB), 2 protected skipped')
  })

  it('reports nothing to prune when the result is empty', () => {
    expect(formatPruneResultDetail(appT, undefined)).toBe('nothing to prune')
  })

  it('is worded in the language of the console', () => {
    inLocale('it', () => {
      expect(formatPruneResultDetail(appT, {
        networks: { count: 2, spaceReclaimed: 0, protectedSkipped: 1 },
        volumes: { count: 1, spaceReclaimed: 400 },
      })).toBe('reti: 2 (0 B), 1 protetto saltato; volumi: 1 (400 B)')
      expect(formatPruneResultDetail(appT, undefined)).toBe('niente da eliminare')
    })
  })
})
