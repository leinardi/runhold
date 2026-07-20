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

import { useQueryClient } from '@tanstack/vue-query'
import { useI18n } from 'vue-i18n'
import { maintenanceKeys } from '@/api/maintenance'
import { runJob } from '@/api/mutations'
import { errorMessage } from '@/api/client'
import { useToast } from './useToast'

// Shared "trigger a real (non-dry) job run" flow — used by MaintJobRow, MaintenanceJobDetailPage,
// and DryRunSheet's "Run now…" so the toast/invalidation behavior stays in one place.
export function useJobRun() {
  const queryClient = useQueryClient()
  const toast = useToast()
  const { t } = useI18n()

  async function runJobNow(jobName: string, opts: { override?: boolean } = {}): Promise<void> {
    try {
      const result = await runJob(jobName, false, opts.override ?? false)
      toast.success(t('maintenance.toast.runStarted', { name: jobName }), {
        actionLabel: t('common.action.viewInActivity'),
        actionTo: `/activity?runId=${encodeURIComponent(result.runId)}`,
      })
      void queryClient.invalidateQueries({ queryKey: maintenanceKeys.jobs() })
      void queryClient.invalidateQueries({ queryKey: maintenanceKeys.runs() })
    } catch (err) {
      toast.error(errorMessage(err, t('maintenance.toast.runFailed', { name: jobName })))
      throw err
    }
  }

  return { runJobNow }
}
