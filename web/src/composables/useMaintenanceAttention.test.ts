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
import { jobNeedsAttention } from './useMaintenanceAttention'
import type { Job, MaintenanceRun } from '@/api/maintenance'

function job(lastRun?: Partial<MaintenanceRun>): Job {
  return {
    name: 'prune',
    type: 'prune',
    source: 'file',
    enabled: true,
    schedule: '0 4 * * *',
    targetNodes: [],
    lastRun: lastRun
      ? ({
          runId: 'run-1',
          jobName: 'prune',
          jobType: 'prune',
          trigger: 'schedule',
          actor: 'scheduler',
          status: 'completed',
          dryRun: false,
          startedAt: '2026-01-01T00:00:00Z',
          ...lastRun,
        } as MaintenanceRun)
      : null,
  } as Job
}

// navigation.md, Attention-count badges: the Maintenance badge counts "scheduled jobs whose last run
// failed or was skipped due to an error condition". It is exception-first, so anything that is the
// scheduler working as designed is not counted.
describe('jobNeedsAttention', () => {
  it('counts a failed run', () => {
    expect(jobNeedsAttention(job({ status: 'failed' }))).toBe(true)
  })

  // Some targets did fail. Nothing else in the console says so from the sidebar.
  it('counts a partial run', () => {
    expect(jobNeedsAttention(job({ status: 'partial' }))).toBe(true)
  })

  // The only run-level skip the controller writes is a lock conflict — the scheduler declining to
  // run a job that is already running — which is not a problem to put in front of the operator, and
  // is the reason no skip is counted at all.
  it('ignores a skipped run', () => {
    expect(jobNeedsAttention(job({ status: 'skipped' }))).toBe(false)
    expect(jobNeedsAttention(
      job({ status: 'skipped', summary: { scanned: 0, updated: 0, skipped: 1, failed: 0 } }),
    )).toBe(false)
  })

  it('ignores a completed run and a job that has never run', () => {
    expect(jobNeedsAttention(job({ status: 'completed' }))).toBe(false)
    expect(jobNeedsAttention(job())).toBe(false)
  })

  // A run still in flight has no outcome yet, and a badge that counted it would clear itself the
  // moment the run succeeded.
  it('ignores a run still in progress', () => {
    expect(jobNeedsAttention(job({ status: 'running' }))).toBe(false)
  })
})
