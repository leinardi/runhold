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

import { computed, nextTick, ref, type Ref } from 'vue'
import { useI18n } from 'vue-i18n'
import type { Job } from '@/api/maintenance'
import { allTargetNodesUnreachable, jobNeedsConfirm } from '@/lib/maintenanceOutcome'
import { useDeepLinkActions } from './useDeepLinkActions'
import { useJobRun } from './useJobRun'
import { useSession } from './useSession'

/** The Run now button a `?focus=run` link lands on, marked in the job page's action bar. */
export const RUN_NOW_ATTR = 'data-run-now'

/**
 * A job page's Run now and Dry run: their gates, the confirmations they open, and the deep links that
 * reach them (`?confirm=run|dryrun`, `?focus=run`).
 *
 * A scan reads registries and changes nothing on a node, so its Run now starts it with no confirm
 * (QA-95). A deep link must still never start one: Palette Safety (command-search.md) says a palette
 * command navigates and never executes. So a scan's link, and an old `?confirm=run` bookmark of one,
 * focuses Run now and leaves the click to the operator. The gates apply to the links as to the bar:
 * a viewer's link is never consumed, and an all-offline job's focuses nothing.
 */
export function useJobDetailRun(job: Ref<Job | undefined>) {
  const { t } = useI18n()
  const { isAdmin } = useSession()
  const { runJobNow } = useJobRun()
  const { watchQueryAction } = useDeepLinkActions()

  const runReason = computed(() => (isAdmin.value ? undefined : t('maintenance.row.adminOnly')))
  const offlineBlockedReason = computed(() =>
    allTargetNodesUnreachable(job.value) ? t('maintenance.row.allTargetsOfflineReason') : undefined,
  )
  const runBlockedReason = computed(() => runReason.value ?? offlineBlockedReason.value)

  const runPhase = ref<'idle' | 'running' | 'done'>('idle')
  const showRunConfirm = ref(false)
  const showDryRun = ref(false)

  const ready = () => !!job.value && isAdmin.value

  function focusRunNow() {
    void nextTick(() => document.querySelector<HTMLElement>(`[${RUN_NOW_ATTR}]`)?.focus())
  }

  function parseConfirmAction(raw: string): 'run' | 'dryrun' | null {
    if (raw === 'run') return 'run'
    if (raw === 'dryrun' && job.value?.type !== 'scan') return 'dryrun'
    return null
  }

  // Mirrors the action bar's own gating (runBlockedReason) — a deep link must never open a
  // confirmation the bar itself would show as BlockedBtn (admin-only or all-targets-offline).
  watchQueryAction('confirm', parseConfirmAction, ready, (action) => {
    if (runBlockedReason.value) return
    if (action === 'dryrun') showDryRun.value = true
    else if (job.value && jobNeedsConfirm(job.value)) showRunConfirm.value = true
    else focusRunNow()
  })

  watchQueryAction('focus', (raw) => (raw === 'run' ? 'run' : null), ready, () => {
    if (!runBlockedReason.value) focusRunNow()
  })

  async function performRun(target: Job, override: boolean) {
    runPhase.value = 'running'
    try {
      await runJobNow(target.name, { override })
      runPhase.value = 'done'
      setTimeout(() => { runPhase.value = 'idle' }, 3000)
    } catch {
      runPhase.value = 'idle'
    }
  }

  function requestRun() {
    if (job.value && !jobNeedsConfirm(job.value)) void performRun(job.value, false)
    else showRunConfirm.value = true
  }

  async function confirmRun(optIn: boolean) {
    showRunConfirm.value = false
    if (job.value) await performRun(job.value, optIn)
  }

  // DryRunSheet's "Run now…" must land on the same confirmation as the action bar's Run now
  // button, not execute directly — a preview is not a substitute for confirming a real run (and
  // this is what makes the override toggle reachable from the sheet too).
  function runNowFromSheet() {
    showDryRun.value = false
    showRunConfirm.value = true
  }

  return { runBlockedReason, runPhase, showRunConfirm, showDryRun, requestRun, confirmRun, runNowFromSheet }
}
