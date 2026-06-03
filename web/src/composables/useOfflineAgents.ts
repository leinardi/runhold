import { computed } from 'vue'
import { useQuery } from '@tanstack/vue-query'
import { listAgents } from '@/api/agents'
import { queryKeys } from '@/composables/useQueryKeys'

export function useOfflineAgents() {
  const { data } = useQuery({
    queryKey: queryKeys.agents(),
    queryFn: () => listAgents(),
  })

  const offlineAgents = computed(() =>
    (data.value ?? []).filter((agent) => agent.status === 'offline'),
  )

  return {
    offlineAgents,
    offlineAgentCount: computed(() => offlineAgents.value.length),
  }
}
