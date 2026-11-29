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


import type { Workload } from '@/api/workloads'

type Translate = (key: string, values: Record<string, unknown>) => string
type Counts = Pick<Workload, 'replicasRunning' | 'replicasDesired' | 'jobProgress'>

function values(workload: Counts): Record<string, number> {
  return {
    running: workload.replicasRunning ?? 0,
    desired: workload.replicasDesired ?? 0,
    ...workload.jobProgress,
  }
}

/**
 * A workload's replica line on its card. A Swarm job also reads its completions, as
 * `docker service ls` does (`0/1 (1/1 completed)`): its replica counts alone read a finished job
 * as 0/1, or 0/0 for a global one (QA-160).
 */
export function cardReplicasLabel(workload: Counts, t: Translate): string {
  return workload.jobProgress
    ? t('workloads.card.jobReplicas', values(workload))
    : t('workloads.card.replicas', values(workload))
}

/** The same counts in the detail page's Placement row. */
export function placementReplicasLabel(workload: Counts, t: Translate): string {
  return workload.jobProgress
    ? t('workloads.detail.jobReplicas', values(workload))
    : `${workload.replicasRunning ?? 0} / ${workload.replicasDesired ?? 0}`
}
