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
import { listWorkloads, workloadKeys } from '@/api/workloads'

// The API's page ceiling, as the node page's workloads card reads it.
const WORKLOAD_LIMIT = 500

/**
 * The nodes each Swarm service runs on, by service ID. A maintenance target line for a Swarm service
 * names no node, because its tasks run wherever Swarm placed them; the workload projection knows
 * which nodes those are. Fetched only while enabled, since only a surface listing such lines needs
 * it.
 */
export function useSwarmServiceNodes(enabled: MaybeRefOrGetter<boolean>) {
  const params = { limit: WORKLOAD_LIMIT }
  const { data } = useQuery({
    queryKey: workloadKeys.list(params),
    queryFn: ({ signal }) => listWorkloads(params, signal),
    enabled: computed(() => toValue(enabled)),
  })

  const nodesById = computed(() => new Map(
    (data.value?.items ?? []).filter((workload) => workload.type === 'swarm').map((workload) => [workload.id, workload.nodes]),
  ))

  return { nodesOf: (serviceId: string): string[] => nodesById.value.get(serviceId) ?? [] }
}
