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

  return { byService }
}
