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

import { computed } from 'vue'
import { useQuery } from '@tanstack/vue-query'
import { listJobs, maintenanceKeys, type Job } from '@/api/maintenance'

// What the Maintenance sidebar badge counts (docs/features/ui/navigation.md, Attention-count
// badges): "scheduled jobs whose last run failed or was skipped due to an error condition".
//
// The badge is exception-first, so a job that has never run, or whose last run completed, is not
// counted. A partial run is: some targets did fail, and nothing else in the console would say so
// from here.
//
// A skipped run is not counted, and there is currently no such thing as one to count. The only
// run-level skip the controller writes is the lock conflict — a run refused because another was
// already holding the job's lock, which is the scheduler working as designed — and it is recorded
// with an all-zero summary and its reason in a target line that the jobs list never carries. So no
// field on this response can distinguish an error-condition skip from that one; saying so here is
// more honest than a condition that can never be true.
export function jobNeedsAttention(job: Job): boolean {
  const status = job.lastRun?.status

  return status === 'failed' || status === 'partial' || status === 'interrupted'
}

// Whether a counted job is at error severity rather than warning. navigation.md: the badge is warn
// by default and promotes to error when a counted item is itself an error — a failed run is, a
// partial one is a warning about part of a run.
function jobIsError(job: Job): boolean {
  return job.lastRun?.status === 'failed'
}

export function useMaintenanceAttention() {
  const { data } = useQuery({
    queryKey: maintenanceKeys.jobs(),
    queryFn: ({ signal }) => listJobs(signal),
  })

  const jobs = computed(() => (data.value?.items ?? []).filter(jobNeedsAttention))

  return {
    count: computed(() => jobs.value.length),
    hasError: computed(() => jobs.value.some(jobIsError)),
  }
}
