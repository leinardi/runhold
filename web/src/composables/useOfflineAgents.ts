import { computed } from 'vue'
import { useQuery } from '@tanstack/vue-query'
import { agentKeys, listAgents } from '@/api/agents'

export function useOfflineAgents() {
  const { data } = useQuery({
    queryKey: agentKeys.list(),
    queryFn: ({ signal }) => listAgents(signal),
  })

  const offlineAgents = computed(() =>
    (data.value ?? []).filter((agent) => agent.status === 'offline'),
  )

  return {
    offlineAgents,
    offlineAgentCount: computed(() => offlineAgents.value.length),
  }
}
