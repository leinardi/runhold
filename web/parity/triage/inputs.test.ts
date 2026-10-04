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

import { mkdirSync, mkdtempSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import path from 'node:path'

import { afterEach, beforeEach, describe, expect, it } from 'vitest'

import type { BaselineEntry } from '../baseline.ts'
import type { Finding } from '../findings.ts'
import type { Completion, Expected, RunRecord } from '../records.ts'
import { availableSet, judgeCompletion, loadInputs, pendingEntries } from './inputs.ts'

const PROJECT = 'light-comfortable-desktop'
const known: Finding = { layer: 'style', path: 'main > button', kind: 'color', detail: 'red → blue' }
const fresh: Finding = { layer: 'content', path: 'main', kind: 'missing', detail: 'button "Restart"' }

const baseline: BaselineEntry[] = [{ project: PROJECT, scenario: 'dashboard', ...known, reason: 'adopted' }]

const expected: Expected = {
  runId: 'run',
  matrix: 'default',
  scenarioFilter: null,
  mode: 'check',
  pairs: [
    { project: PROJECT, scenario: 'dashboard' },
    { project: PROJECT, scenario: 'workloads' },
  ],
}

const record = (scenario: string, findings: Finding[], overrides: Partial<RunRecord> = {}): RunRecord => ({
  project: PROJECT,
  scenario,
  runId: 'run',
  status: 'compared',
  findings,
  error: null,
  ...overrides,
})

const completion = (overrides: Partial<Completion> = {}): Completion => ({
  runId: 'run',
  finishedAt: '2026-10-04T10:00:00.000Z',
  matrix: 'default',
  scenarioFilter: null,
  mode: 'check',
  runStatus: 'failed',
  projects: [PROJECT],
  scenarios: ['dashboard', 'workloads'],
  covered: [{ project: PROJECT, scenario: 'dashboard' }],
  refusals: ['1 test did not finish'],
  complete: false,
  ...overrides,
})

describe('judgeCompletion', () => {
  const records = [record('dashboard', [known, fresh]), record('workloads', [fresh])]

  it('accepts a completion of the manifest beside it whose covered pairs all have compared records', () => {
    expect(judgeCompletion(completion(), expected, records).invalid).toBeNull()
  })

  it('refuses a completion whose runId does not match the manifest', () => {
    expect(judgeCompletion(completion({ runId: 'old' }), expected, records).invalid).toContain('from run old')
  })

  it('refuses no completion, or no manifest', () => {
    expect(judgeCompletion(null, expected, records).invalid).toBe('no completion record')
    expect(judgeCompletion(completion(), null, records).invalid).toContain('no run manifest')
  })

  it('refuses a covered pair without a compared record from this run', () => {
    const covered = [{ project: PROJECT, scenario: 'workloads' }]
    expect(judgeCompletion(completion({ covered }), expected, [record('workloads', [], { status: 'harness-error' })]).invalid).toContain('1 covered pair')
    expect(judgeCompletion(completion({ covered }), expected, [record('workloads', [], { runId: 'old' })]).invalid).toContain('1 covered pair')
  })
})

describe('pendingEntries', () => {
  const records = [record('dashboard', [known, fresh]), record('workloads', [fresh])]

  it('comes only from covered pairs of a valid completion, and only what the baseline lacks', () => {
    const pending = pendingEntries(judgeCompletion(completion(), expected, records), records, baseline)
    expect(pending).toEqual([{ project: PROJECT, scenario: 'dashboard', ...fresh, source: 'pending', reason: null }])
  })

  it('is empty when the completion is not valid', () => {
    const state = judgeCompletion(completion({ runId: 'old' }), expected, records)
    expect(pendingEntries(state, records, baseline)).toEqual([])
    expect(pendingEntries(judgeCompletion(null, expected, records), records, baseline)).toEqual([])
  })

  it('ignores records left by another run', () => {
    const stale = [record('dashboard', [fresh], { runId: 'old' })]
    const covered = [{ project: PROJECT, scenario: 'dashboard' }]
    const state = { completion: completion({ covered }), invalid: null }
    expect(pendingEntries(state, stale, baseline)).toEqual([])
  })
})

describe('availableSet', () => {
  it('tags every entry with where it came from', () => {
    const pending = pendingEntries(judgeCompletion(completion(), expected, [record('dashboard', [fresh])]), [record('dashboard', [fresh])], baseline)
    expect(availableSet(baseline, pending).map((e) => [e.kind, e.source, e.reason])).toEqual([
      ['color', 'baselined', 'adopted'],
      ['missing', 'pending', null],
    ])
  })
})

describe('loadInputs', () => {
  let dir = ''
  beforeEach(() => {
    dir = mkdtempSync(path.join(tmpdir(), 'parity-inputs-'))
  })
  afterEach(() => {
    rmSync(dir, { recursive: true, force: true })
  })

  it('reads the baseline and the run from the paths it is given', () => {
    const runDir = path.join(dir, '.run')
    mkdirSync(path.join(runDir, 'records'), { recursive: true })
    writeFileSync(path.join(runDir, 'expected.json'), JSON.stringify(expected))
    writeFileSync(path.join(runDir, 'completion.json'), JSON.stringify(completion()))
    writeFileSync(path.join(runDir, 'records', 'dashboard.json'), JSON.stringify(record('dashboard', [known, fresh])))
    const baselineFile = path.join(dir, 'baseline')
    writeFileSync(baselineFile, `${PROJECT}\tdashboard\tstyle\tmain > button\tcolor\tred → blue\tadopted\n`)

    const inputs = loadInputs({ baselineFile, runDir })
    expect(inputs.completion.invalid).toBeNull()
    expect(inputs.available.map((e) => e.source)).toEqual(['baselined', 'pending'])
  })

  it('has no pending entries without a run', () => {
    const inputs = loadInputs({ baselineFile: path.join(dir, 'none'), runDir: path.join(dir, 'none') })
    expect(inputs.completion.invalid).toBe('no completion record')
    expect(inputs.available).toEqual([])
  })
})
