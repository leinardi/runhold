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

import { mkdtempSync, readdirSync, rmSync } from 'node:fs'
import { tmpdir } from 'node:os'
import path from 'node:path'

import { afterEach, beforeEach, describe, expect, it } from 'vitest'

import { readCompletion, writeCompletion, type Completion } from './records.ts'

describe('completion record file', () => {
  let dir = ''
  beforeEach(() => {
    dir = mkdtempSync(path.join(tmpdir(), 'parity-run-'))
  })
  afterEach(() => {
    rmSync(dir, { recursive: true, force: true })
  })

  const completion: Completion = {
    runId: 'run',
    finishedAt: '2026-10-04T10:00:00.000Z',
    matrix: 'full',
    scenarioFilter: null,
    mode: 'update',
    runStatus: 'passed',
    projects: ['p'],
    scenarios: ['one'],
    covered: [{ project: 'p', scenario: 'one' }],
    refusals: [],
    complete: true,
  }

  it('reads back what was written, leaving no temporary file behind', () => {
    writeCompletion(completion, dir)
    expect(readCompletion(dir)).toEqual(completion)
    expect(readdirSync(dir)).toEqual(['completion.json'])
  })

  it('reads no completion from a run that never wrote one', () => {
    expect(readCompletion(dir)).toBeNull()
  })
})
