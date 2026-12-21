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

import { overlayRelease, toService } from '@/demo/adapter/mappers'
import { DL } from '@/demo/dataset'
import type { DLRelease } from '@/demo/dataset'

const newerMajor = { status: 'major-available', runningTag: '16.2', latestMajor: '17.0', candidates: [], policySource: 'default' } as DLRelease

// The D1 rule as the controller applies it (internal/imagestate MajorAvailableOverlay). No fixture
// relies on it any longer — data.js now states major-available outright, as the spec says the state
// reads — so the rule is pinned here rather than through one.
describe('overlayRelease', () => {
  it('raises a workload settled on its own reference', () => {
    expect(overlayRelease('current', newerMajor, 'current')).toBe('major-available')
    expect(overlayRelease('semver-pinned', newerMajor, 'semver-pinned')).toBe('major-available')
    expect(overlayRelease(null, newerMajor, '')).toBe('major-available')
  })

  it('leaves a state with something more actionable to say', () => {
    expect(overlayRelease('update-available', newerMajor, 'available')).toBe('update-available')
    expect(overlayRelease('auth-failed', newerMajor, 'registry-auth')).toBe('auth-failed')
  })

  it('leaves a transient Docker state the fixture names, and anything without a newer major', () => {
    expect(overlayRelease(null, newerMajor, 'updating')).toBeNull()
    expect(overlayRelease('current', { ...newerMajor, status: 'minor-available' }, 'current')).toBe('current')
    expect(overlayRelease('current', undefined, 'current')).toBe('current')
  })
})

// The fixtures write a rollout that has not ended as "—"; the API sends null, which the console
// renders as the dash, and the dash itself would read as "Invalid Date".
describe('toService', () => {
  it('hands on an unfinished rollout window the way the API does', () => {
    const open = DL.workloads.filter((w) => w.forensics?.lastEnd === '—')
    expect(open.length).toBeGreaterThan(0)
    for (const w of open) expect(toService(w).forensics?.lastEnd).toBeNull()
  })
})
