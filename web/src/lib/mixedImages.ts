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

type Translate = (key: string, named: Record<string, unknown>) => string

/**
 * How many different images a mixed workload runs: its distinct digests, or its distinct references
 * when those are more. One reference pulled at two digests mid-refresh is two images, not one
 * (QA-190).
 */
function mixedImageCount(workload: Pick<Workload, 'imageRefs' | 'imageDigests'>): number {
  return Math.max(workload.imageRefs?.length ?? 0, workload.imageDigests?.length ?? 0)
}

/**
 * The image a workload runs, as the card, the detail header and a node's workloads table name it.
 * Mixed images have no single reference to show: reporting one of them would be a confident answer
 * to a question with no answer, so the label says how many there are instead.
 */
export function workloadImageLabel(
  workload: Pick<Workload, 'imageState' | 'imageRef' | 'imageRefs' | 'imageDigests'>,
  t: Translate,
): string {
  return workload.imageState === 'mixed'
    ? t('workloads.card.mixedImages', { count: mixedImageCount(workload) })
    : workload.imageRef
}
