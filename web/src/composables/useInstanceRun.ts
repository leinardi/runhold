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

import { computed, ref, shallowRef } from 'vue'
import {
  membershipDrift,
  runInstanceAction,
  type InstanceResult,
  type InstanceRunReport,
  type InstanceTarget,
} from '@/lib/instanceRun'

/**
 * Reactive state for one multi-instance run.
 *
 * The run lives here and nowhere else — there is no server-side record of it. Reloading the page
 * or closing the tab ends it where it stands, which is why the target set is frozen when the run
 * starts and the results stay on screen until the operator starts another one: they are the only
 * account of what happened.
 */
export function useInstanceRun() {
  const running = ref(false)
  const action = ref('')
  const targets = shallowRef<InstanceTarget[]>([])
  const results = ref<InstanceResult[]>([])
  const report = shallowRef<InstanceRunReport | null>(null)
  const drift = ref<{ added: string[]; removed: string[] }>({ added: [], removed: [] })
  /** True when the post-run re-read failed, so whether membership changed is simply not known. */
  const driftUnknown = ref(false)

  const done = computed(() => !!report.value)

  function reset() {
    report.value = null
    results.value = []
    drift.value = { added: [], removed: [] }
    driftUnknown.value = false
  }

  /**
   * start freezes the target set and works through it.
   *
   * `currentTargets` is read once the run finishes, so an instance that appeared or disappeared
   * while it was in flight is reported rather than silently absorbed — this run acted on the set
   * the operator confirmed, not on whatever the workload looks like now.
   */
  async function start(options: {
    action: string
    targets: InstanceTarget[]
    execute: (target: InstanceTarget) => Promise<unknown>
    currentTargets?: () => Promise<{ id: string; name: string }[]>
    /** True when the action is expected to make its targets disappear, i.e. a removal. */
    expectRemoval?: boolean
  }): Promise<InstanceRunReport> {
    reset()

    running.value = true
    action.value = options.action
    // Copied, so a later inventory refresh cannot rewrite the set this run is working through.
    const frozen = [...options.targets]
    targets.value = frozen
    // Everything starts as pending, not skipped: `skipped` means "ineligible, never dispatched",
    // and a target still waiting its turn has had no such decision made about it.
    results.value = frozen.map((target) => ({
      id: target.id,
      name: target.name,
      outcome: 'pending',
    }))

    try {
      const finished = await runInstanceAction({
        targets: frozen,
        execute: options.execute,
        onProgress: (result, index) => {
          const next = [...results.value]
          next[index] = result
          results.value = next
        },
      })

      report.value = finished

      if (options.currentTargets) {
        // The re-read is how drift is detected, not how the run is judged. A failure here says
        // nothing about the targets that were already acted on, so it leaves drift unknown rather
        // than turning a finished run into a failed one.
        try {
          drift.value = membershipDrift(
            frozen,
            await options.currentTargets(),
            // A removal accounts for its own targets' absence; anything else must not.
            options.expectRemoval ? finished.results : [],
          )
        } catch {
          driftUnknown.value = true
        }
      }

      return finished
    } finally {
      running.value = false
    }
  }

  return { running, action, targets, results, report, drift, driftUnknown, done, start, reset }
}
