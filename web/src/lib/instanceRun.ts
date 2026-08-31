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

/**
 * Running one action across every instance of a workload.
 *
 * This orchestration is deliberately client-side and transient: there is no server-side batch
 * action, and inventing one would make a multi-instance run a durable operation Runhold would then
 * owe an operator a lifecycle for. The consequence is stated rather than hidden — closing the tab
 * halts the sequence where it is, and the confirmation says so.
 *
 * Everything here is about reporting honestly what happened to each target. A run that touched
 * three of five containers must never read as a run that touched five, or as one that touched none.
 */

import { ApiError } from '@/api/errors'

/** One thing the run will act on, in the order it will be acted on. */
export interface InstanceTarget {
  id: string
  name: string
  /**
   * Why this target cannot be acted on, decided before the run starts. A target with a reason is
   * never dispatched: an offline agent, a protect label or a container that is already gone is
   * knowable up front, and starting a run that is guaranteed to fail partway is worse than
   * refusing it.
   */
  ineligibleReason?: string | undefined
}

/**
 * What happened to one target.
 *
 * `vanished` is neither success nor failure: the container the run was told to act on is not there
 * any more. Calling that a success claims an action ran; calling it a failure claims something went
 * wrong. Both are guesses about a target nobody can inspect.
 *
 * `pending` is never produced by a finished run — it is what a target reads as before its turn
 * comes. It exists because `skipped` already means "ineligible, never dispatched", and showing that
 * for a target still waiting would report a decision nobody has made.
 */
export type InstanceOutcome =
  | 'pending'
  | 'succeeded'
  | 'failed'
  | 'vanished'
  | 'skipped'
  | 'aborted'

export interface InstanceResult {
  id: string
  name: string
  outcome: InstanceOutcome
  /** Operator-facing detail: the server's message, or why the target was skipped. */
  detail?: string | undefined
}

/**
 * The run as a whole.
 *
 * `aborted` outranks the others: a run stopped by a systemic failure did not evaluate its remaining
 * targets at all, and reporting it as `partial` would imply it did.
 */
export type RunAggregate = 'all-succeeded' | 'partial' | 'all-failed' | 'aborted'

export interface InstanceRunReport {
  results: InstanceResult[]
  aggregate: RunAggregate
  /** Set when the run stopped early, naming the systemic failure that stopped it. */
  abortReason?: string | undefined
}

export interface RunOptions {
  /** The frozen target set, in the order the UI displayed them. */
  targets: InstanceTarget[]
  /** Dispatches the action against one target. Rejects with ApiError for a server refusal. */
  execute: (target: InstanceTarget) => Promise<unknown>
  /** Called after each target settles, so the UI can show the run advancing. */
  onProgress?: (result: InstanceResult, index: number) => void
}

/**
 * blockingReasons lists why an "all instances" run cannot start.
 *
 * The rule is up-front refusal, not best-effort: a run that starts knowing one of its targets is
 * ineligible either abandons that target silently or fails on it halfway, and both leave the
 * operator to work out which half of the workload was touched.
 */
export function blockingReasons(targets: InstanceTarget[]): string[] {
  const reasons: string[] = []

  for (const target of targets) {
    if (target.ineligibleReason) reasons.push(`${target.name}: ${target.ineligibleReason}`)
  }

  return reasons
}

/**
 * isSystemic reports whether a failure means the rest of the run is pointless.
 *
 * An expired session or a revoked role fails every remaining target for the same reason, so
 * continuing would produce a table of identical failures and a lot of pointless requests. Anything
 * else is target-local: one container refusing to stop says nothing about the next one.
 */
export function isSystemic(err: unknown): boolean {
  return err instanceof ApiError && (err.status === 401 || err.status === 403)
}

function classify(err: unknown): { outcome: InstanceOutcome; detail: string } {
  if (err instanceof ApiError) {
    // 404: the target is gone. Not a failure of the action — there is nothing to act on.
    if (err.status === 404) return { outcome: 'vanished', detail: err.message }

    return { outcome: 'failed', detail: err.message }
  }

  return { outcome: 'failed', detail: err instanceof Error ? err.message : String(err) }
}

function aggregateOf(results: InstanceResult[], aborted: boolean): RunAggregate {
  if (aborted) return 'aborted'

  const attempted = results.filter((r) => r.outcome !== 'skipped' && r.outcome !== 'pending')
  if (attempted.length === 0) return 'all-failed'

  const succeeded = attempted.filter((r) => r.outcome === 'succeeded').length

  if (succeeded === attempted.length) return 'all-succeeded'
  if (succeeded === 0) return 'all-failed'

  return 'partial'
}

/**
 * runInstanceAction dispatches the action against each target in turn.
 *
 * Sequential on purpose: the order is the one the operator saw, and restarting every replica of a
 * service at once is exactly the outage a rolling action exists to avoid. Nothing is rolled back —
 * a completed restart cannot be un-restarted, and pretending otherwise would be a second action
 * dressed as an undo.
 */
export async function runInstanceAction(options: RunOptions): Promise<InstanceRunReport> {
  const results: InstanceResult[] = []
  let abortReason: string | undefined

  for (const [index, target] of options.targets.entries()) {
    if (abortReason) {
      // Everything after a systemic failure is reported as untouched, not as failed: these were
      // never dispatched.
      const result: InstanceResult = { id: target.id, name: target.name, outcome: 'aborted' }
      results.push(result)
      options.onProgress?.(result, index)

      continue
    }

    if (target.ineligibleReason) {
      const result: InstanceResult = {
        id: target.id,
        name: target.name,
        outcome: 'skipped',
        detail: target.ineligibleReason,
      }
      results.push(result)
      options.onProgress?.(result, index)

      continue
    }

    try {
      await options.execute(target)

      const result: InstanceResult = { id: target.id, name: target.name, outcome: 'succeeded' }
      results.push(result)
      options.onProgress?.(result, index)
    } catch (err) {
      if (isSystemic(err)) {
        abortReason = err instanceof Error ? err.message : String(err)

        const result: InstanceResult = {
          id: target.id,
          name: target.name,
          outcome: 'failed',
          detail: abortReason,
        }
        results.push(result)
        options.onProgress?.(result, index)

        continue
      }

      const { outcome, detail } = classify(err)
      const result: InstanceResult = { id: target.id, name: target.name, outcome, detail }
      results.push(result)
      options.onProgress?.(result, index)
    }
  }

  return { results, aggregate: aggregateOf(results, !!abortReason), abortReason }
}

/**
 * membershipDrift names the targets that appeared or disappeared while the run was in flight.
 *
 * The target set is frozen at preflight, so a container started midway through is not acted on. It
 * is reported instead of absorbed: silently acting on it would mean the run did something the
 * operator never confirmed, and silently ignoring it would leave them believing the workload is
 * uniform when it is not.
 */
export function membershipDrift(
  frozen: InstanceTarget[],
  current: { id: string; name: string }[],
  /**
   * Outcomes from the run that just finished. A target the run removed is absent afterwards
   * *because the run worked*: reporting it as drift would tell the operator their removal did not
   * happen and something else took the container away.
   */
  results: InstanceResult[] = [],
): { added: string[]; removed: string[] } {
  const frozenIds = new Set(frozen.map((t) => t.id))
  const currentIds = new Set(current.map((c) => c.id))
  const accountedFor = new Set(
    results
      .filter((r) => r.outcome === 'succeeded' || r.outcome === 'vanished')
      .map((r) => r.id),
  )

  return {
    added: current.filter((c) => !frozenIds.has(c.id)).map((c) => c.name),
    removed: frozen
      .filter((t) => !currentIds.has(t.id) && !accountedFor.has(t.id))
      .map((t) => t.name),
  }
}
