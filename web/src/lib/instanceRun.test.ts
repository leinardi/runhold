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

import { describe, it, expect, vi } from 'vitest'
import { ApiError } from '@/api/errors'
import {
  blockingReasons,
  isSystemic,
  membershipDrift,
  runInstanceAction,
  type InstanceTarget,
} from './instanceRun'

function target(id: string, ineligibleReason?: string): InstanceTarget {
  return { id, name: id, ineligibleReason }
}

describe('instance run ordering and outcomes', () => {
  // Sequential in the displayed order: restarting every replica at once is the outage a rolling
  // action exists to avoid, and an order the operator did not see is one they cannot predict.
  it('acts on targets one at a time, in order', async () => {
    const seen: string[] = []
    let inFlight = 0

    await runInstanceAction({
      targets: [target('a'), target('b'), target('c')],
      execute: async (t) => {
        inFlight += 1
        expect(inFlight, 'two targets were dispatched at once').toBe(1)
        await Promise.resolve()
        seen.push(t.id)
        inFlight -= 1
      },
    })

    expect(seen).toEqual(['a', 'b', 'c'])
  })

  // One container refusing to stop says nothing about the next one, so the run continues and
  // records what happened to each.
  it('continues past a target-local failure and records it', async () => {
    const report = await runInstanceAction({
      targets: [target('a'), target('b'), target('c')],
      execute: (t) => (t.id === 'b'
        ? Promise.reject(new ApiError(500, 'internal', 'engine refused'))
        : Promise.resolve()),
    })

    expect(report.results.map((r) => r.outcome)).toEqual(['succeeded', 'failed', 'succeeded'])
    expect(report.results[1].detail).toBe('engine refused')
    expect(report.aggregate).toBe('partial')
  })

  // A target that is not there any more is neither: calling it a success claims an action ran,
  // calling it a failure claims something went wrong.
  it('classifies a missing target as vanished, not failed', async () => {
    const report = await runInstanceAction({
      targets: [target('a'), target('gone')],
      execute: (t) => (t.id === 'gone'
        ? Promise.reject(new ApiError(404, 'not_found', 'no such container'))
        : Promise.resolve()),
    })

    expect(report.results[1].outcome).toBe('vanished')
    expect(report.aggregate).toBe('partial')
  })

  // An expired session fails every remaining target for the same reason. Continuing would produce
  // a table of identical failures and a burst of pointless requests.
  it.each([401, 403])('aborts immediately on a systemic %d', async (status) => {
    const execute = vi.fn().mockImplementation((t: InstanceTarget) =>
      t.id === 'b'
        ? Promise.reject(new ApiError(status, 'forbidden', 'session expired'))
        : Promise.resolve(),
    )

    const report = await runInstanceAction({
      targets: [target('a'), target('b'), target('c'), target('d')],
      execute,
    })

    expect(execute).toHaveBeenCalledTimes(2)
    expect(report.aggregate).toBe('aborted')
    expect(report.abortReason).toBe('session expired')
    // The untouched targets are reported as untouched, not as failures they never became.
    expect(report.results.map((r) => r.outcome)).toEqual(['succeeded', 'failed', 'aborted', 'aborted'])
  })

  it('never re-dispatches after an abort, even for later eligible targets', async () => {
    const seen: string[] = []

    await runInstanceAction({
      targets: [target('a'), target('b'), target('c')],
      execute: (t) => {
        seen.push(t.id)

        return t.id === 'a'
          ? Promise.reject(new ApiError(401, 'unauthenticated', 'token expired'))
          : Promise.resolve()
      },
    })

    expect(seen).toEqual(['a'])
  })

  it('reports every outcome kind in the aggregate', async () => {
    const cases: [string[], string][] = [
      [['ok', 'ok'], 'all-succeeded'],
      [['fail', 'fail'], 'all-failed'],
      [['ok', 'fail'], 'partial'],
      [['ok', 'gone'], 'partial'],
    ]

    for (const [plan, expected] of cases) {
      const report = await runInstanceAction({
        targets: plan.map((_, i) => target(String(i))),
        execute: (t) => {
          const kind = plan[Number(t.id)]
          if (kind === 'ok') return Promise.resolve()
          if (kind === 'gone') return Promise.reject(new ApiError(404, 'not_found', 'gone'))

          return Promise.reject(new ApiError(500, 'internal', 'boom'))
        },
      })

      expect(report.aggregate, plan.join('+')).toBe(expected)
    }
  })

  // No rollback, and no compensation: whatever ends the run — a target-local failure, a systemic
  // abort, or nothing at all — each target is dispatched exactly once and its recorded outcome is
  // never rewritten afterwards. A compensating action would be a second action wearing the wrong
  // name, and a rewritten result would be a run reporting something it did not do.
  it.each([
    ['a mid-run failure', 'b', 500],
    ['a systemic abort', 'b', 403],
    ['nothing going wrong', '', 500],
  ])('dispatches each target once and never rewrites a settled result (%s)', async (
    _label,
    failing,
    status,
  ) => {
    const dispatches = new Map<string, number>()
    const settled: string[] = []

    const report = await runInstanceAction({
      targets: [target('a'), target('b'), target('c')],
      execute: (t) => {
        dispatches.set(t.id, (dispatches.get(t.id) ?? 0) + 1)

        return t.id === failing
          ? Promise.reject(new ApiError(status, 'refused', 'refused'))
          : Promise.resolve()
      },
      onProgress: (result) => {
        expect(settled, `${result.id} settled twice`).not.toContain(result.id)
        settled.push(result.id)
      },
    })

    for (const [id, count] of dispatches) {
      expect(count, `${id} was dispatched ${count} times`).toBe(1)
    }

    // 'a' ran before anything went wrong, and stays reported as what it did.
    expect(report.results[0]).toMatchObject({ id: 'a', outcome: 'succeeded' })
    expect(settled).toEqual(['a', 'b', 'c'])
  })

  it('reports progress as each target settles', async () => {
    const progress: string[] = []

    await runInstanceAction({
      targets: [target('a'), target('b')],
      execute: () => Promise.resolve(),
      onProgress: (result) => progress.push(`${result.id}:${result.outcome}`),
    })

    expect(progress).toEqual(['a:succeeded', 'b:succeeded'])
  })
})

describe('instance run eligibility', () => {
  // A run that starts knowing a target is ineligible either abandons it silently or fails on it
  // halfway; both leave the operator working out which half of the workload was touched.
  it('names every ineligible target as a reason not to start', () => {
    const reasons = blockingReasons([
      target('a'),
      target('b', 'agent offline'),
      target('c', 'protected by runhold.prune.protect'),
    ])

    expect(reasons).toEqual([
      'b: agent offline',
      'c: protected by runhold.prune.protect',
    ])
  })

  it('skips an ineligible target without dispatching it', async () => {
    const execute = vi.fn().mockResolvedValue(undefined)

    const report = await runInstanceAction({
      targets: [target('a'), target('b', 'agent offline')],
      execute,
    })

    expect(execute).toHaveBeenCalledTimes(1)
    expect(report.results[1]).toMatchObject({ outcome: 'skipped', detail: 'agent offline' })
  })

  it('treats only auth failures as systemic', () => {
    expect(isSystemic(new ApiError(401, 'unauthenticated', ''))).toBe(true)
    expect(isSystemic(new ApiError(403, 'forbidden', ''))).toBe(true)
    expect(isSystemic(new ApiError(409, 'conflict', ''))).toBe(false)
    expect(isSystemic(new ApiError(500, 'internal', ''))).toBe(false)
    expect(isSystemic(new Error('network'))).toBe(false)
  })
})

describe('instance run membership', () => {
  // The set is frozen at preflight, so a container started midway is not acted on — and saying so
  // is the difference between "this workload is now uniform" and "it is not".
  it('reports targets that appeared or disappeared during the run', () => {
    const drift = membershipDrift(
      [target('a'), target('b')],
      [{ id: 'b', name: 'b' }, { id: 'c', name: 'c' }],
    )

    expect(drift).toEqual({ added: ['c'], removed: ['a'] })
  })

  it('reports no drift when the set is unchanged', () => {
    const drift = membershipDrift([target('a')], [{ id: 'a', name: 'a' }])

    expect(drift).toEqual({ added: [], removed: [] })
  })
})
