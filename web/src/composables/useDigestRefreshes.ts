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

/**
 * One same-reference digest refresh on offer, and the endpoint its kind is refreshed through. The
 * project is the Swarm stack or Compose project the name belongs to: two projects' "web" are two
 * different workloads, and the row has to say which. shortName is the name within that project: a
 * stack deploy prefixes a service's name with its stack ("edge_traefik"), which would otherwise read
 * "edge / edge_traefik".
 */
export type DigestRefresh = { id: string; name: string; project: string | null; shortName: string } & (
  | { kind: 'swarm'; service: Service }
  | { kind: 'compose'; workload: Workload }
)

function withinProject(name: string, project: string | null): string {
  return project && name.startsWith(`${project}_`) ? name.slice(project.length + 1) : name
}

// The order the rows read in, "project / name" with a project and the bare name without one.
function sortKey(row: DigestRefresh): string {
  return row.project ? `${row.project} / ${row.shortName}` : row.shortName
}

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
    ...toValue(services).map((service): DigestRefresh => {
      const project = service.stackName ?? null
      return { kind: 'swarm', id: service.serviceId, name: service.name, project, shortName: withinProject(service.name, project), service }
    }),
    ...composeRefreshes.value.map((workload): DigestRefresh => {
      const project = workload.project ?? null
      return { kind: 'compose', id: workload.id, name: workload.name, project, shortName: withinProject(workload.name, project), workload }
    }),
  ].sort((left, right) => sortKey(left).localeCompare(sortKey(right))))

  return { refreshes, isPending, isError }
}
