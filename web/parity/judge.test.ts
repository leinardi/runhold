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
// @vitest-environment node

import { describe, expect, it } from 'vitest'

import { computeCoverage, writeRefusals } from './judge.ts'
import type { RunRecord } from './records.ts'
import { pairKey, type Pair } from './selection.ts'

const pairs: Pair[] = [
  { project: 'p', scenario: 'one' },
  { project: 'p', scenario: 'two' },
]

const record = (pair: Pair, status: RunRecord['status'] = 'compared', runId = 'run'): RunRecord => ({
  ...pair,
  runId,
  status,
  findings: [],
  error: status === 'harness-error' ? 'harness: vue one step 1: timeout' : null,
})

const outcomes = (...statuses: string[]) => new Map(pairs.map((pair, i) => [pairKey(pair), statuses[i] ?? 'passed']))

describe('computeCoverage', () => {
  it('covers a pair only when this run compared it and the test finished', () => {
    const coverage = computeCoverage('run', pairs, pairs.map((p) => record(p)), outcomes('passed', 'failed'))
    expect(coverage.covered.size).toBe(2)
    expect(writeRefusals('failed', coverage)).toEqual([])
  })

  it('does not count a record left by another run', () => {
    const coverage = computeCoverage('run', pairs, [record(pairs[0] as Pair), record(pairs[1] as Pair, 'compared', 'old')], outcomes())
    expect(coverage.covered.size).toBe(1)
    expect(coverage.missing).toEqual([pairs[1]])
  })

  it('does not count a skipped, interrupted or unreported test even with a record', () => {
    const coverage = computeCoverage('run', pairs, pairs.map((p) => record(p)), new Map([[pairKey(pairs[0] as Pair), 'skipped']]))
    expect(coverage.covered.size).toBe(0)
    expect(coverage.unfinished.map((u) => u.status)).toEqual(['skipped', 'not run'])
  })
})

describe('writeRefusals', () => {
  it('refuses a run with a harness error, a missing record, or an interruption', () => {
    const harness = computeCoverage('run', pairs, [record(pairs[0] as Pair, 'harness-error'), record(pairs[1] as Pair)], outcomes('failed'))
    expect(writeRefusals('failed', harness)).toEqual(['1 harness error'])

    const missing = computeCoverage('run', pairs, [record(pairs[0] as Pair)], outcomes('passed', 'timedOut'))
    expect(writeRefusals('passed', missing)).toEqual(['1 pair has no record', '1 test did not finish'])

    const complete = computeCoverage('run', pairs, pairs.map((p) => record(p)), outcomes())
    expect(writeRefusals('interrupted', complete)).toEqual(['the run was interrupted'])
  })
})
