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

import { computed, toValue, type MaybeRefOrGetter } from 'vue'
import { useQuery } from '@tanstack/vue-query'
import type { Service } from '@/api/services'
import { listWorkloads, workloadKeys, type Workload } from '@/api/workloads'
import { refreshGate } from '@/lib/refreshGate'

/** One same-reference digest refresh on offer, and the endpoint its kind is refreshed through. */
export type DigestRefresh =
  | { kind: 'swarm'; id: string; name: string; service: Service }
  | { kind: 'compose'; id: string; name: string; workload: Workload }

// The params useContainerWorkloads asks with, so the two share one fetch.
const COMPOSE_PARAMS = { type: 'compose', limit: 500 } as const

/**
 * The Dashboard's digest refreshes: the Swarm services the page already reads, and every Compose
 * workload with an update that Runhold may refresh. A same-reference refresh is an opportunity
 * whatever the workload's kind (ui/dashboard.md). Ordered by name, as the services API orders its
 * own, so a Compose row does not trail the Swarm ones.
 */
export function useDigestRefreshes(services: MaybeRefOrGetter<Service[]>) {
  const { data, isPending, isError } = useQuery({
    queryKey: workloadKeys.list(COMPOSE_PARAMS),
    queryFn: ({ signal }) => listWorkloads(COMPOSE_PARAMS, signal),
  })

  // Offered when the server has no objection. The gate's role and in-flight answers are not
  // reasons to hide the row: a viewer still sees it, with a link instead of the action.
  const composeRefreshes = computed(() => (data.value?.items ?? []).filter((workload) =>
    workload.updateState === 'update-available'
    && !refreshGate({ workload, isAdmin: true, rolloutState: null }).blocked))

  const refreshes = computed<DigestRefresh[]>(() => [
    ...toValue(services).map((service) => ({ kind: 'swarm' as const, id: service.serviceId, name: service.name, service })),
    ...composeRefreshes.value.map((workload) => ({ kind: 'compose' as const, id: workload.id, name: workload.name, workload })),
  ].sort((left, right) => left.name.localeCompare(right.name)))

  return { refreshes, isPending, isError }
}
