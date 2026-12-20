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

import { computed, type ComputedRef, type Ref } from 'vue'
import { useQuery } from '@tanstack/vue-query'
import { Box, RefreshCw } from '@lucide/vue'
import type { Service } from '@/api/services'
import { listWorkloads, workloadKeys, type Workload } from '@/api/workloads'
import { swarmWorkloadId } from '@/lib/workloadId'
import type { Translate } from '@/lib/translate'
import type { CommandCandidate } from './useCommandRegistry'

// The palette's Workloads group (command-search.md): every kind, not only Swarm services. A Swarm
// service comes from the services list, as its actions do; Compose and standalone workloads from the
// workloads projection, with the same parameters useContainerWorkloads reads, so the two share a
// cache entry.

function truthy(value: string | null | undefined): value is string {
  return !!value
}

export function swarmWorkloadCandidate(svc: Service): CommandCandidate {
  return {
    id: `workload-${svc.serviceId}`,
    group: 'workloads',
    label: svc.name,
    hint: svc.imageRef,
    keywords: [svc.imageDigest, svc.stackName].filter(truthy),
    icon: Box,
    route: `/workloads/${swarmWorkloadId(svc.serviceId)}`,
  }
}

// A Compose service's name is only unique inside its project, so the project leads the hint and is
// a keyword: "media web" finds media's web and not another project's.
function workloadCandidate(w: Workload): CommandCandidate {
  return {
    id: `workload-${w.id}`,
    group: 'workloads',
    label: w.name,
    hint: [w.project, w.imageRef].filter(truthy).join(' · '),
    keywords: [w.project, w.imageDigest, w.type].filter(truthy),
    icon: Box,
    // The id is opaque and path-safe as the server mints it (lib/workloadId.ts).
    route: `/workloads/${w.id}`,
  }
}

// A Compose refresh opportunity, beside the Swarm ones in the Maintenance group. Like them it opens
// the workload's own refresh confirmation, and never runs from the palette.
function composeRefreshCandidate(w: Workload, blockedReason: string | undefined, t: Translate): CommandCandidate {
  const base = {
    id: `refresh-opportunity-${w.id}`,
    group: 'maintenance' as const,
    label: t('shell.commandPalette.maintenanceJob.refreshOpportunity', { name: w.project ? `${w.project}/${w.name}` : w.name }),
    hint: w.imageRef,
    icon: RefreshCw,
  }

  return blockedReason
    ? { ...base, blockedReason }
    : { ...base, danger: true, route: `/workloads/${w.id}?confirm=refresh-digest` }
}

/**
 * Compose and standalone workloads for the palette, fetched only while it is open. Returns their
 * Workloads-group candidates and, for an admin, the Compose refresh opportunities.
 */
export function useCommandWorkloads(active: Ref<boolean>, t: Translate): {
  workloadCandidates: ComputedRef<CommandCandidate[]>
  composeRefreshCandidates: (offlineReason: string | undefined) => CommandCandidate[]
} {
  const composeParams = { type: 'compose', limit: 500 } as const
  const { data: composeData } = useQuery({
    queryKey: workloadKeys.list(composeParams),
    queryFn: ({ signal }) => listWorkloads(composeParams, signal),
    enabled: active,
  })
  const standaloneParams = { type: 'standalone', limit: 500 } as const
  const { data: standaloneData } = useQuery({
    queryKey: workloadKeys.list(standaloneParams),
    queryFn: ({ signal }) => listWorkloads(standaloneParams, signal),
    enabled: active,
  })

  const composeWorkloads = computed(() => composeData.value?.items ?? [])

  const workloadCandidates = computed(() => [
    ...composeWorkloads.value,
    ...(standaloneData.value?.items ?? []),
  ].map(workloadCandidate))

  // The server's own reason first: a Compose refresh can be unavailable for that workload alone.
  function composeRefreshCandidates(offlineReason: string | undefined): CommandCandidate[] {
    return composeWorkloads.value
      .filter((w) => w.updateState === 'update-available')
      .map((w) => composeRefreshCandidate(w, w.refreshBlockedReason ?? offlineReason, t))
  }

  return { workloadCandidates, composeRefreshCandidates }
}
