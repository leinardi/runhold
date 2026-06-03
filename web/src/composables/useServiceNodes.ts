import { computed } from 'vue'
import { useQuery } from '@tanstack/vue-query'
import { listTasks } from '@/api/tasks'
import { queryKeys } from './useQueryKeys'

export function useServiceNodes() {
  const { data } = useQuery({
    queryKey: queryKeys.tasks({ limit: 500 }),
    queryFn: () => listTasks({ limit: 500 }),
    staleTime: 15_000,
  })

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

  return { byService }
}
