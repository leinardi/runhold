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
import { taskKeys, listTasks } from '@/api/tasks'

export function useServiceNodes() {
  const { data } = useQuery({
    queryKey: taskKeys.list({ limit: 500 }),
    queryFn: ({ signal }) => listTasks({ limit: 500 }, signal),
    staleTime: 15_000,
  })

  // fallow-ignore-next-line complexity
  const byService = computed(() => {
    const map = new Map<string, string[]>()
    for (const t of data.value?.items ?? []) {
      if (!t.serviceId || !t.nodeId) continue
      const arr = map.get(t.serviceId) ?? []
      if (!arr.includes(t.nodeId)) arr.push(t.nodeId)
      map.set(t.serviceId, arr)
    }
    return map
  })

  // Node IDs of each service's current allocation only (desiredState === 'running'). Retention
  // keeps shutdown/replaced tasks in byService above for 7 days, which is right for display (the
  // "Nodes" chip list) but wrong for reachability: a service rescheduled off a since-offline node
  // must not keep tripping a staleness check on that old task's node forever. Mirrors
  // WorkloadDetailPage.vue's reachableTaskNodeIds.
  // fallow-ignore-next-line complexity
  const reachableByService = computed(() => {
    const map = new Map<string, string[]>()
    for (const t of data.value?.items ?? []) {
      if (!t.serviceId || !t.nodeId || t.desiredState !== 'running') continue
      const arr = map.get(t.serviceId) ?? []
      if (!arr.includes(t.nodeId)) arr.push(t.nodeId)
      map.set(t.serviceId, arr)
    }
    return map
  })

  return { byService, reachableByService }
}
